package server

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/xml"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/crewjam/saml"
)

const samlApp = "https://wiki.example.com/saml/acs"

// samlRig is a signed-in admin, an app that uses SAML, and an independent library standing in for that app.
func samlRig(t *testing.T, name string) (*Server, *client, func() *client, *saml.ServiceProvider) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	s.cfg.URL = c.base
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.do("POST", "/api/apps", m{"name": "Wiki", "url": "https://wiki.example.com", "icon": "glyph:book", "color": "#2563eb", "groups": []int{2}}, 200)
	c.do("POST", "/api/apps/1/sso", m{"type": "saml", "entityId": "https://wiki.example.com/saml", "addresses": []string{samlApp}, "nameId": name}, 200)
	res, err := c.Get(c.base + "/saml/metadata")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var idp saml.EntityDescriptor
	if err := xml.NewDecoder(res.Body).Decode(&idp); err != nil {
		t.Fatal(err)
	}
	parse := func(x string) url.URL { u, _ := url.Parse(x); return *u }
	return s, c, open, &saml.ServiceProvider{EntityID: "https://wiki.example.com/saml", AcsURL: parse(samlApp), MetadataURL: parse("https://wiki.example.com/saml/metadata"), IDPMetadata: &idp}
}

var samlField = regexp.MustCompile(`name="(\w+)" value="([^"]*)"`)

// answered reads the page that sends someone back to the app.
func answered(t *testing.T, c *client, u string) (map[string]string, *http.Response) {
	t.Helper()
	res, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	out := map[string]string{}
	for _, f := range samlField.FindAllStringSubmatch(string(b), -1) {
		out[f[1]] = html.UnescapeString(f[2])
	}
	if len(out) > 0 && !strings.Contains(string(b), `action="`+samlApp+`"`) {
		t.Fatalf("sent somewhere else: %s", b)
	}
	return out, res
}

func samlAsk(t *testing.T, sp *saml.ServiceProvider, change func(*saml.AuthnRequest)) (string, string) {
	t.Helper()
	q, err := sp.MakeAuthenticationRequest(sp.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(q)
	}
	u, err := q.Redirect(`a&b="c"`, sp)
	if err != nil {
		t.Fatal(err)
	}
	return u.String(), q.ID
}

func TestSAML(t *testing.T) {
	_, c, open, sp := samlRig(t, "username")
	c.do("PUT", "/api/people/1", m{"first": "Ada <&>", "last": "L", "email": "ada@example.com", "role": "admin"}, 200)
	u, id := samlAsk(t, sp, nil)
	f, _ := answered(t, c, u)
	if f["RelayState"] != `a&b="c"` {
		t.Fatalf("relay state: %q", f["RelayState"])
	}
	doc, _ := base64.StdEncoding.DecodeString(f["SAMLResponse"])
	a, err := sp.ParseXMLResponse(doc, []string{id}, sp.AcsURL)
	if err != nil {
		t.Fatal(err.(*saml.InvalidResponseError).PrivateErr)
	}
	got := map[string]string{}
	for _, x := range a.AttributeStatements[0].Attributes {
		got[x.Name] = x.Values[0].Value
	}
	if a.Subject.NameID.Value != "ada" || got["username"] != "ada" || got["given_name"] != "Ada <&>" || got["groups"] != "admins" || got["email"] != "ada@example.com" {
		t.Fatalf("%q %v", a.Subject.NameID.Value, got)
	}
	// Each signature has to hold by itself: without the outer one, the assertion's is what's left.
	outer := regexp.MustCompile(`(?s)^(.*?</saml:Issuer>)<ds:Signature.*?</ds:Signature>(<samlp:Status>)`)
	inner := outer.ReplaceAll(doc, []byte("$1$2"))
	if len(inner) == len(doc) {
		t.Fatal("the response isn't signed")
	}
	if _, err := sp.ParseXMLResponse(inner, []string{id}, sp.AcsURL); err != nil {
		t.Fatal(err.(*saml.InvalidResponseError).PrivateErr)
	}
	if _, err := sp.ParseXMLResponse(bytes.Replace(inner, []byte(">ada<"), []byte(">bob<"), 1), []string{id}, sp.AcsURL); err == nil {
		t.Fatal("a changed answer was accepted")
	}

	// Someone who isn't signed in signs in first, from a form on another site.
	other := open()
	other.CheckRedirect = c.CheckRedirect
	ask, _ := url.Parse(u)
	raw, _ := base64.StdEncoding.DecodeString(ask.Query().Get("SAMLRequest"))
	plain, _ := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
	r, _ := http.NewRequest("POST", c.base+"/saml/sso", strings.NewReader(url.Values{"SAMLRequest": {base64.StdEncoding.EncodeToString(plain)}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "https://wiki.example.com")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := other.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	l, _ := res.Location()
	if l == nil || l.Path != "/signin" {
		t.Fatalf("got %d %v", res.StatusCode, l)
	}
	if n := other.do("GET", "/api/waiting/"+l.Query().Get("for"), nil, 200)["name"]; n != "Wiki" {
		t.Fatal(n)
	}
	if _, res := answered(t, other, c.base+"/signin/resume?for="+l.Query().Get("for")); res.Header.Get("Location") == "" {
		t.Fatal("answered without signing in")
	}
	if f, _ := answered(t, c, c.base+"/signin/resume?for="+l.Query().Get("for")); f["SAMLResponse"] == "" {
		t.Fatal("no answer after signing in")
	}
}

func TestSAMLRefusals(t *testing.T) {
	s, c, open, sp := samlRig(t, "email")
	to := func(c *client, change func(*saml.AuthnRequest)) string {
		u, _ := samlAsk(t, sp, change)
		_, query, _ := strings.Cut(u, "?")
		f, res := answered(t, c, c.base+"/saml/sso?"+query)
		if f["SAMLResponse"] != "" {
			b, _ := base64.StdEncoding.DecodeString(f["SAMLResponse"])
			if bytes.Contains(b, []byte("saml:Assertion")) {
				return "assertion"
			}
			return string(regexp.MustCompile(`status:(\w+)"/></`).FindSubmatch(b)[1])
		}
		return strings.TrimPrefix(res.Header.Get("Location"), s.cfg.URL)
	}
	for want, change := range map[string]func(*saml.AuthnRequest){
		"/problem#email":    nil, // Ada has no email address
		"/problem#client":   func(q *saml.AuthnRequest) { q.Issuer.Value = "https://other.example.com" },
		"/problem#redirect": func(q *saml.AuthnRequest) { q.AssertionConsumerServiceURL = "https://evil.example.com/acs" },
		"/problem#request":  func(q *saml.AuthnRequest) { q.Destination = "https://other.example.com/saml/sso" },
	} {
		if got := to(c, change); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	yes := true
	stranger := open()
	stranger.CheckRedirect = c.CheckRedirect
	if got := to(stranger, func(q *saml.AuthnRequest) { q.IsPassive = &yes }); got != "NoPassive" {
		t.Errorf("passive: %s", got)
	}
	c.do("PUT", "/api/apps/1/sso", m{"entityId": sp.EntityID, "addresses": []string{samlApp}, "nameId": "id"}, 200)
	if got := to(c, nil); got != "assertion" {
		t.Errorf("by ID: %s", got)
	}
	if got := to(c, func(q *saml.AuthnRequest) { q.ForceAuthn = &yes }); !strings.HasPrefix(got, "/signin?for=") {
		t.Errorf("fresh sign-in: %s", got)
	}
	c.do("PUT", "/api/apps/1/access", m{"groups": []int{}, "people": []int{}}, 200)
	if got := to(c, nil); got != "/problem#access" {
		t.Errorf("no access: %s", got)
	}
	for _, bad := range []string{"", "x", "AAAA"} {
		if _, res := answered(t, c, c.base+"/saml/sso?SAMLRequest="+bad); !strings.HasSuffix(res.Header.Get("Location"), "#request") {
			t.Errorf("%q: %s", bad, res.Header.Get("Location"))
		}
	}
	c.do("POST", "/api/apps/1/sso", m{"type": "proxy", "address": "https://wiki.example.com"}, 409)
	c.do("DELETE", "/api/apps/1/sso", nil, 200)
	if got := to(c, nil); got != "/problem#client" {
		t.Errorf("turned off: %s", got)
	}
}

func TestSAMLCertificateStays(t *testing.T) {
	s, db, _ := start(t)
	again, err := newSAML(db)
	if err != nil || !bytes.Equal(again.cert, s.saml.cert) {
		t.Fatal("a restart changed the certificate", err)
	}
}
