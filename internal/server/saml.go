package server

// SAML 2.0, kept to what apps use: they send someone here, and get a signed answer back through the browser.
// Answers only go to addresses an admin entered, so it doesn't matter who wrote the request and its signature
// isn't checked. No encrypted assertions, single logout or sign-ins the app didn't ask for.

import (
	"bytes"
	"compress/flate"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"shakerauth/internal/store"
)

const (
	samlProtocol  = "urn:oasis:names:tc:SAML:2.0:protocol"
	samlAssertion = "urn:oasis:names:tc:SAML:2.0:assertion"
	samlPost      = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST"
	samlRedirect  = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect"
	samlStatus    = "urn:oasis:names:tc:SAML:2.0:status:"
	samlTTL       = 5 * time.Minute
	samlSkew      = time.Minute // for clocks that don't quite agree
)

var samlNames = map[string]string{
	"username": "urn:oasis:names:tc:SAML:1.1:nameid-format:unspecified",
	"email":    "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
	"id":       "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent",
}

type samlKey struct {
	key  *rsa.PrivateKey
	cert []byte
}

// newSAML makes the certificate once and keeps it: apps are told to trust exactly this one.
func newSAML(db *store.Store) (*samlKey, error) {
	key, err := db.SigningKey()
	if err != nil {
		return nil, err
	}
	der, err := db.SAMLCertificate()
	if err != nil {
		return nil, err
	}
	if der != nil {
		if c, err := x509.ParseCertificate(der); err != nil {
			return nil, fmt.Errorf("read the SAML certificate: %w", err)
		} else if key.PublicKey.Equal(c.PublicKey) {
			return &samlKey{key, der}, nil
		}
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "ShakerAuth"}, KeyUsage: x509.KeyUsageDigitalSignature,
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(20, 0, 0)}
	der, err = x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &samlKey{key, der}, db.SetSAMLCertificate(der)
}

func (s *Server) samlEntity() string { return s.cfg.URL + "/saml/metadata" }

func (s *Server) samlMetadata(w http.ResponseWriter, r *http.Request) {
	d := etree.NewDocument()
	d.CreateProcInst("xml", `version="1.0" encoding="UTF-8"`)
	e := d.CreateElement("md:EntityDescriptor")
	e.CreateAttr("xmlns:md", "urn:oasis:names:tc:SAML:2.0:metadata")
	e.CreateAttr("xmlns:ds", "http://www.w3.org/2000/09/xmldsig#")
	e.CreateAttr("entityID", s.samlEntity())
	idp := e.CreateElement("md:IDPSSODescriptor")
	idp.CreateAttr("WantAuthnRequestsSigned", "false")
	idp.CreateAttr("protocolSupportEnumeration", samlProtocol)
	k := idp.CreateElement("md:KeyDescriptor")
	k.CreateAttr("use", "signing")
	k.CreateElement("ds:KeyInfo").CreateElement("ds:X509Data").CreateElement("ds:X509Certificate").SetText(base64.StdEncoding.EncodeToString(s.saml.cert))
	for _, n := range []string{"username", "email", "id"} {
		idp.CreateElement("md:NameIDFormat").SetText(samlNames[n])
	}
	for _, b := range []string{samlRedirect, samlPost} {
		x := idp.CreateElement("md:SingleSignOnService")
		x.CreateAttr("Binding", b)
		x.CreateAttr("Location", s.cfg.URL+"/saml/sso")
	}
	d.Indent(2)
	b, err := d.WriteToBytes()
	if err != nil {
		http.Error(w, "could not write metadata", 500)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="shakerauth-metadata.xml"`)
	w.Write(b)
}

func (s *Server) samlCertificate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", `attachment; filename="shakerauth.crt"`)
	pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: s.saml.cert})
}

type samlRequest struct {
	XMLName      xml.Name `xml:"urn:oasis:names:tc:SAML:2.0:protocol AuthnRequest"`
	ID           string   `xml:"ID,attr"`
	Version      string   `xml:"Version,attr"`
	Destination  string   `xml:"Destination,attr"`
	Address      string   `xml:"AssertionConsumerServiceURL,attr"`
	Binding      string   `xml:"ProtocolBinding,attr"`
	ForceAuthn   string   `xml:"ForceAuthn,attr"`
	IsPassive    string   `xml:"IsPassive,attr"`
	Issuer       string   `xml:"urn:oasis:names:tc:SAML:2.0:assertion Issuer"`
	NameIDPolicy struct {
		Format string `xml:"Format,attr"`
	} `xml:"urn:oasis:names:tc:SAML:2.0:protocol NameIDPolicy"`
}

func readSAML(w http.ResponseWriter, r *http.Request) (q samlRequest, relay string, err error) {
	const most = 32 << 10 // they're a few hundred bytes, or a few thousand when signed
	var in io.Reader
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 4*most)
		if err = r.ParseForm(); err != nil {
			return
		}
		relay = r.PostForm.Get("RelayState")
		in = base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.Join(strings.Fields(r.PostForm.Get("SAMLRequest")), "")))
	} else {
		v := r.URL.Query()
		relay = v.Get("RelayState")
		in = flate.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(v.Get("SAMLRequest"))))
	}
	b, err := io.ReadAll(io.LimitReader(in, most+1))
	if err == nil && len(b) > most {
		err = errors.New("request too long")
	}
	if err != nil {
		return
	}
	err = xml.Unmarshal(b, &q)
	q.Issuer = strings.TrimSpace(q.Issuer)
	if err == nil && (q.ID == "" || q.Version != "2.0" || q.Issuer == "" || len(q.ID) > 1024 || len(relay) > 8<<10) {
		err = errors.New("incomplete request")
	}
	return
}

func (s *Server) samlSignIn(w http.ResponseWriter, r *http.Request) {
	q, relay, err := readSAML(w, r)
	if err != nil || (q.Destination != "" && q.Destination != s.cfg.URL+"/saml/sso") || (q.Binding != "" && q.Binding != samlPost) {
		slog.Warn("SAML request refused", "err", err, "destination", q.Destination, "binding", q.Binding)
		refuse(w, r, "request")
		return
	}
	a, err := s.db.SAMLBy(q.Issuer)
	if errors.Is(err, store.ErrNotFound) {
		slog.Warn("SAML request from an unknown app", "entity_id", q.Issuer)
		refuse(w, r, "client")
		return
	} else if err != nil {
		slog.Error("sign-in request failed", "err", err)
		refuse(w, r, "server")
		return
	}
	to := q.Address
	if to == "" {
		to = a.Addresses[0]
	}
	if !samlAllowed(a, to) {
		slog.Warn("sign-in refused: address not registered", "entity_id", q.Issuer, "address", to)
		refuse(w, r, "redirect")
		return
	}
	yes := func(v string) bool { return v == "true" || v == "1" }
	// Browsers leave our cookie out when the app posts from its own address, so go by when they signed in.
	wait := waiting{appID: a.AppID, quiet: yes(q.IsPassive), fresh: yes(q.ForceAuthn)}
	if x, _, err := s.who(r); wait.fresh && err == nil {
		wait.notSession = x.Hash
	}
	// Only what's needed is kept while they sign in. The same sign-in can be answered twice at once, so each answer has its own copy.
	entity, first := a.EntityID, samlReply{to: strings.Clone(to), request: strings.Clone(q.ID), audience: a.EntityID, relay: strings.Clone(relay)}
	to = first.to
	wait.still = func() string {
		if a, err := s.db.SAMLBy(entity); err != nil {
			return "client"
		} else if !samlAllowed(a, to) {
			return "redirect"
		}
		return ""
	}
	wait.deny = func(w http.ResponseWriter, r *http.Request, why string) {
		reply := first
		reply.status = map[string]string{"access": "RequestDenied", "signin": "NoPassive", "busy": "RequestDenied"}[why]
		s.sendSAML(w, r, reply)
	}
	wait.answer = func(w http.ResponseWriter, r *http.Request, x *store.Session, u *store.User) bool {
		reply := first
		a, err := s.db.SAMLBy(entity) // it may have been changed while they were signing in
		if err != nil {
			refuse(w, r, "client")
			return false
		}
		reply.session, reply.nameFormat = x, samlNames[a.NameID]
		claims, err := s.claimsFor(u, []string{"profile", "email", "groups"})
		if err != nil {
			slog.Error("could not read groups", "err", err)
			refuse(w, r, "server")
			return false
		}
		switch a.NameID {
		case "id":
			reply.name = subject(u)
		case "email":
			if reply.name, _ = claims["email"].(string); reply.name == "" {
				refuse(w, r, "email")
				return false
			}
		default:
			reply.name = u.Username
		}
		reply.claims = claims
		return s.sendSAML(w, r, reply)
	}
	s.enter(w, r, wait)
}

func samlAllowed(a *store.SAMLApp, to string) bool {
	return slices.ContainsFunc(a.Addresses, func(ok string) bool { return sameRedirect(ok, to) })
}

type samlReply struct {
	to, request, audience, relay string
	status                       string // why not, when it's a no
	name, nameFormat             string
	claims                       map[string]any
	session                      *store.Session
}

func samlTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05Z") }
func samlID() string {
	b := make([]byte, 20)
	rand.Read(b)
	return "_" + hex.EncodeToString(b)
}

func (s *Server) samlDocument(a samlReply) ([]byte, error) {
	now := time.Now()
	start := func(tag string) *etree.Element {
		e := etree.NewElement(tag)
		e.CreateAttr("xmlns:saml", samlAssertion)
		e.CreateAttr("ID", samlID())
		e.CreateAttr("Version", "2.0")
		e.CreateAttr("IssueInstant", samlTime(now))
		e.CreateElement("saml:Issuer").SetText(s.samlEntity())
		return e
	}
	res := start("samlp:Response")
	res.CreateAttr("xmlns:samlp", samlProtocol)
	res.CreateAttr("Destination", a.to)
	res.CreateAttr("InResponseTo", a.request)
	code := res.CreateElement("samlp:Status").CreateElement("samlp:StatusCode")
	if a.status != "" {
		code.CreateAttr("Value", samlStatus+"Responder")
		code.CreateElement("samlp:StatusCode").CreateAttr("Value", samlStatus+a.status)
		return s.signed(res)
	}
	code.CreateAttr("Value", samlStatus+"Success")

	e := start("saml:Assertion")
	sub := e.CreateElement("saml:Subject")
	n := sub.CreateElement("saml:NameID")
	n.CreateAttr("Format", a.nameFormat)
	n.SetText(a.name)
	c := sub.CreateElement("saml:SubjectConfirmation")
	c.CreateAttr("Method", "urn:oasis:names:tc:SAML:2.0:cm:bearer")
	d := c.CreateElement("saml:SubjectConfirmationData")
	d.CreateAttr("InResponseTo", a.request)
	d.CreateAttr("NotOnOrAfter", samlTime(now.Add(samlTTL)))
	d.CreateAttr("Recipient", a.to)
	c = e.CreateElement("saml:Conditions")
	c.CreateAttr("NotBefore", samlTime(now.Add(-samlSkew)))
	c.CreateAttr("NotOnOrAfter", samlTime(now.Add(samlTTL)))
	c.CreateElement("saml:AudienceRestriction").CreateElement("saml:Audience").SetText(a.audience)
	auth := e.CreateElement("saml:AuthnStatement")
	auth.CreateAttr("AuthnInstant", samlTime(time.Unix(a.session.Created, 0)))
	// The session's own hash finds it in the database, so apps get a hash of that.
	h := sha256.Sum256([]byte(a.audience + "\n" + a.session.Hash))
	auth.CreateAttr("SessionIndex", "_"+hex.EncodeToString(h[:16]))
	auth.CreateElement("saml:AuthnContext").CreateElement("saml:AuthnContextClassRef").SetText("urn:oasis:names:tc:SAML:2.0:ac:classes:PasswordProtectedTransport")
	attrs := e.CreateElement("saml:AttributeStatement")
	for _, k := range []string{"username", "email", "name", "given_name", "family_name", "nickname", "groups"} {
		var list []string
		switch v := a.claims[k].(type) {
		case string:
			list = []string{v}
		case []string:
			list = v
		}
		if len(list) == 0 {
			continue
		}
		x := attrs.CreateElement("saml:Attribute")
		x.CreateAttr("Name", k)
		x.CreateAttr("NameFormat", "urn:oasis:names:tc:SAML:2.0:attrname-format:basic")
		for _, v := range list {
			x.CreateElement("saml:AttributeValue").SetText(v)
		}
	}
	// Some apps check the assertion's signature and others the whole answer's, so both have one.
	if err := s.signXML(e); err != nil {
		return nil, err
	}
	res.AddChild(e)
	return s.signed(res)
}

// signXML adds a signature where the standard wants it, right after the issuer.
func (s *Server) signXML(e *etree.Element) error {
	c, err := dsig.NewSigningContext(s.saml.key, [][]byte{s.saml.cert})
	if err != nil {
		return err
	}
	c.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	sig, err := c.ConstructSignature(e, true)
	if err != nil {
		return err
	}
	e.InsertChildAt(1, sig)
	return nil
}

func (s *Server) signed(e *etree.Element) ([]byte, error) {
	if err := s.signXML(e); err != nil {
		return nil, err
	}
	d := etree.NewDocument()
	d.SetRoot(e)
	return d.WriteToBytes()
}

const samlScript = `document.forms[0].submit()`

var samlPage = template.Must(template.New("").Parse(`<!DOCTYPE html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="color-scheme" content="light dark"><title>Signing in</title>
<form method="post" action="{{.To}}"><input type="hidden" name="SAMLResponse" value="{{.Response}}">{{if .Relay}}<input type="hidden" name="RelayState" value="{{.Relay}}">{{end}}<noscript><button>Continue</button></noscript></form><script>` + samlScript + `</script></html>`))

func (s *Server) sendSAML(w http.ResponseWriter, r *http.Request, a samlReply) bool {
	doc, err := s.samlDocument(a)
	var page bytes.Buffer
	if err == nil {
		err = samlPage.Execute(&page, map[string]string{"To": a.to, "Response": base64.StdEncoding.EncodeToString(doc), "Relay": a.relay})
	}
	if err != nil {
		slog.Error("could not sign the SAML answer", "err", err)
		refuse(w, r, "server")
		return false
	}
	h, sum := w.Header(), sha256.Sum256([]byte(samlScript))
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	// Browsers apply form-action to wherever the app redirects next too, so it can't be named here.
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'; frame-ancestors 'none'; base-uri 'none'")
	w.Write(page.Bytes())
	return true
}
