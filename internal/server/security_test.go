package server

// Attacks found in the security review before the first release. Each of these once worked.

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shakerauth/internal/store"
)

func tokenIn(link any) string {
	_, t, _ := strings.Cut(link.(string), "#")
	return t
}

// A people manager who set up a member's account has no way in once that member is an admin.
func TestPromotionLocksOutManager(t *testing.T) {
	_, db, open, ada, f := social(t)
	mal, bob, evil := open(), open(), open()
	joined(ada, mal, "mal", m{"role": "people"})
	evil.do("POST", "/api/recover", m{"token": tokenIn(mal.do("POST", "/api/people", m{"first": "bob", "username": "bob", "role": "member"}, 200)["link"])}, 200)
	evil.do("PUT", "/api/account/password", m{"password": "temporary password"}, 200)
	f.connect(evil, "github", 200)
	bob.do("POST", "/api/recover", m{"token": tokenIn(mal.do("POST", "/api/people/3/link", nil, 200)["link"])}, 200)
	bob.do("PUT", "/api/account/password", m{"password": pw}, 200)

	out := ada.do("PUT", "/api/people/3", m{"first": "bob", "role": "admin"}, 200)
	bob.do("GET", "/api/account", nil, 401)
	password(open(), "bob", 401)
	f.with(evil, "github", 403)
	bob.do("POST", "/api/recover", m{"token": tokenIn(out["link"])}, 200)
	bob.do("PUT", "/api/account/password", m{"password": pw}, 200)
	bob.do("GET", "/api/settings", nil, 200)
	if out := ada.do("PUT", "/api/people/3", m{"first": "bob", "role": "apps"}, 200); out["link"] != nil {
		t.Fatal("reset again")
	}

	// Someone only an admin ever set up keeps their password, but signs in again.
	cat := open()
	joined(ada, cat, "cat", nil)
	if out := ada.do("PUT", "/api/people/4", m{"first": "cat", "role": "admin"}, 200); out["link"] != nil {
		t.Fatal("reset without a reason")
	}
	cat.do("GET", "/api/account", nil, 401)
	password(cat, "cat", 200)
	if was, err := db.WasHandled(4); err != nil || was {
		t.Fatal(was, err)
	}
}

// A link asked for at the very moment of a promotion doesn't outlive it.
func TestLinkDuringPromotion(t *testing.T) {
	for range 6 {
		_, _, open, ada, _ := social(t)
		mal, bob := open(), open()
		joined(ada, mal, "mal", m{"role": "people"})
		joined(ada, bob, "bob", nil)
		mal.Transport = &http.Transport{MaxIdleConnsPerHost: 20}
		var stop atomic.Bool
		var wg sync.WaitGroup
		var mu sync.Mutex
		var links []string
		for range 8 {
			wg.Go(func() {
				for !stop.Load() {
					res, err := mal.Post(mal.base+"/api/people/3/link", "application/json", nil)
					if err != nil {
						return
					}
					var o map[string]any
					json.NewDecoder(res.Body).Decode(&o)
					res.Body.Close()
					if o["link"] != nil {
						mu.Lock()
						links = append(links, tokenIn(o["link"]))
						mu.Unlock()
					}
				}
			})
		}
		time.Sleep(80 * time.Millisecond)
		own := ada.do("PUT", "/api/people/3", m{"first": "bob", "role": "admin"}, 200)["link"]
		time.Sleep(30 * time.Millisecond)
		stop.Store(true)
		wg.Wait()
		for _, l := range links[max(0, len(links)-30):] {
			open().do("POST", "/api/recover", m{"token": l}, 400)
		}
		open().do("POST", "/api/recover", m{"token": tokenIn(own)}, 200)
	}
}

func from(s *Server, h http.Handler, method, path, ip string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader("{}"))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("X-Forwarded-For", ip)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Strangers can't fill up what others need to sign in, from one place or from many.
func TestFloods(t *testing.T) {
	s, _, _ := gateRig(t)
	s.cfg.Proxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	h := s.Handler()
	page, wait := "/api/login/passkey/begin?waiting", "/proxy/signin?app=1&to=/&try="+strings.Repeat("a", 64)
	if w := from(s, h, "GET", wait, "192.0.2.1"); !strings.HasPrefix(w.Header().Get("Location"), "/signin?for=") {
		t.Fatal(w.Code, w.Header())
	}
	ok := 0
	for i := range 300 { // one network
		if from(s, h, "GET", wait, fmt.Sprintf("2001:db8:1:2::%x", i)).Header().Get("Location") != "/problem#busy" {
			ok++
		}
	}
	if ok != 120 {
		t.Errorf("one network had %d sign-ins waiting", ok)
	}
	for i := range 6000 { // many
		ip := fmt.Sprintf("2001:db8:%x::1", i)
		from(s, h, "GET", wait, ip)
		from(s, h, "POST", page, ip)
	}
	if len(s.waits.m) > 5000 || s.flows.open > 5000 {
		t.Errorf("%d waiting, %d open", len(s.waits.m), s.flows.open)
	}
	if w := from(s, h, "GET", wait, "192.0.2.9"); !strings.HasPrefix(w.Header().Get("Location"), "/signin?for=") {
		t.Error("a flood stopped someone else", w.Header())
	}
	if w := from(s, h, "POST", page, "192.0.2.9"); w.Code != 200 {
		t.Error("a flood stopped passkeys", w.Code)
	}
	n := 0
	for _, f := range s.flows.m {
		if f.anyone() {
			n++
		}
	}
	if n != s.flows.open {
		t.Errorf("counted %d, there are %d", s.flows.open, n)
	}
}

// Guessing at someone's password from one address doesn't lock them out at another.
func TestStrangersCantLockOut(t *testing.T) {
	s, _, open := start(t)
	enrolled(t, s, open())
	s.cfg.Proxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	h := s.Handler()
	try := func(ip, password string) int {
		r := httptest.NewRequest("POST", "/api/login/password", strings.NewReader(`{"username":"ada","password":"`+password+`"}`))
		r.RemoteAddr = "127.0.0.1:1"
		r.Header.Set("X-Forwarded-For", ip)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for range 11 {
		try("192.0.2.1", "wrong")
	}
	if a, b := try("192.0.2.1", pw), try("192.0.2.2", pw); a != 429 || b != 200 {
		t.Fatal(a, b)
	}
}

// Knowing the password isn't enough to go through every code.
func TestCodesPerDay(t *testing.T) {
	s, _, open := start(t)
	enrolled(t, s, open())
	c := open()
	for i := range 20 {
		if i%9 == 0 { // as if five minutes passed
			s.perName, s.perIP = newLimiter(10, time.Hour), newLimiter(30, time.Hour)
			password(c, "ada", 200)
		}
		c.do("POST", "/api/login/code", m{"code": "000000"}, 401)
	}
	s.perName, s.perIP = newLimiter(10, time.Hour), newLimiter(30, time.Hour)
	password(c, "ada", 200)
	c.do("POST", "/api/login/code", m{"code": "000000"}, 429)
}

func TestSiteIconStaysOutside(t *testing.T) {
	var hits atomic.Int32
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`<svg>secret</svg>`))
	}))
	defer in.Close()
	s, _, open := start(t)
	ada, bea := open(), open()
	enrolled(t, s, ada)
	joined(ada, bea, "bea", nil)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(in.URL, "http://"))
	for _, h := range []string{"", "localhost", "127.0.0.1", "[::1]", "[::ffff:127.0.0.1]", "0.0.0.0", "[64:ff9b::7f00:1]"} {
		bea.do("POST", "/api/site-icon", m{"url": "http://" + h + ":" + port + "/x"}, 400)
	}
	if hits.Load() != 0 {
		t.Fatal("a member reached this machine")
	}
	ada.do("POST", "/api/site-icon", m{"url": "http://:" + port}, 400)
	ada.do("POST", "/api/site-icon", m{"url": in.URL}, 200)
}

func TestWallpaperIsntInherited(t *testing.T) {
	s, db, open := start(t)
	ada, bea := open(), open()
	enrolled(t, s, ada)
	joined(ada, bea, "bea", nil)
	if err := os.MkdirAll(s.cfg.DataDir+"/wallpapers", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.wallpaperPath(2), []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := db.RemovePerson(2); err != nil { // as older versions of the command line did
		t.Fatal(err)
	}
	joined(ada, open(), "cal", nil)
	if _, err := os.Stat(s.wallpaperPath(2)); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
}

// Run with -race. Reading an app used to be able to stop the whole server.
func TestReadAppAtOnce(t *testing.T) {
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"a":1}`)) }))
	defer f.Close()
	s, _, _ := start(t)
	c := &store.Connection{Kind: "custom", Address: f.URL}
	for i := range 40 {
		c.Fields = append(c.Fields, store.Field{ID: fmt.Sprint(i), Name: "x", Path: fmt.Sprintf("/%d", i/2), Pick: "a"})
	}
	for range 50 {
		if l, err := s.readApp(t.Context(), c); err != nil || len(l) != 40 {
			t.Fatal(len(l), err)
		}
	}
}

func TestHugeAnswer(t *testing.T) {
	big := []byte("[" + strings.Repeat("{},", 5<<20) + "{}]")
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(big) }))
	defer f.Close()
	s, _, _ := start(t)
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	if _, err := s.readApp(t.Context(), &store.Connection{Kind: "sonarr", Address: f.URL, Secret: "k"}); err == nil {
		t.Fatal("accepted")
	}
	if runtime.ReadMemStats(&b); int64(b.HeapSys)-int64(a.HeapSys) > 300<<20 {
		t.Fatalf("grew by %d MB", (b.HeapSys-a.HeapSys)>>20)
	}
}

func samlRaw(extra string) string {
	x := `<p:AuthnRequest xmlns:p="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:a="urn:oasis:names:tc:SAML:2.0:assertion" ID="_1" Version="2.0" ` + extra + `><a:Issuer>https://wiki.example.com/saml</a:Issuer></p:AuthnRequest>`
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, 9)
	io.WriteString(w, x)
	w.Close()
	return "/saml/sso?SAMLRequest=" + url.QueryEscape(base64.StdEncoding.EncodeToString(b.Bytes()))
}

// Two people opening the same waiting sign-in at once each get an answer about themselves. Run with -race.
func TestSAMLAnswersApart(t *testing.T) {
	s, c, open, _ := samlRig(t, "username")
	joined(c, open(), "eve", nil)
	c.do("PUT", "/api/apps/1/access", m{"groups": []int{1}, "people": []int{}}, 200)
	h := s.Handler()
	names, tokens := []string{"ada", "eve"}, []string{}
	for id := range names {
		k, err := s.db.NewSession(int64(id+1), "", "")
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, k)
	}
	for range 40 {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", samlRaw(""), nil))
		u := strings.Replace(w.Header().Get("Location"), "/signin?", "/signin/resume?", 1)
		if u == "" {
			break // its own limit
		}
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Go(func() {
				w, r := httptest.NewRecorder(), httptest.NewRequest("GET", u, nil)
				r.AddCookie(&http.Cookie{Name: s.cookie(), Value: tokens[i%2]})
				h.ServeHTTP(w, r)
				for _, f := range samlField.FindAllStringSubmatch(w.Body.String(), -1) {
					if d, _ := base64.StdEncoding.DecodeString(html.UnescapeString(f[2])); f[1] == "SAMLResponse" && !strings.Contains(string(d), ">"+names[i%2]+"</saml:NameID>") {
						t.Error("got someone else's")
					}
				}
			})
		}
		wg.Wait()
	}
}

func TestSAMLRequests(t *testing.T) {
	s, c, _, _ := samlRig(t, "username")
	h := s.Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", samlRaw(`ForceAuthn="`+strings.Repeat("a", 250<<10)+`"`), nil))
	if l := w.Header().Get("Location"); l != "/problem#request" {
		t.Errorf("a huge request went to %s", l)
	}
	// Posted from the app's own address, so without our cookie. An older session still isn't enough.
	time.Sleep(1100 * time.Millisecond)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", samlRaw(`ForceAuthn="true"`), nil))
	again := strings.Replace(w.Header().Get("Location"), "/signin?", "/signin/resume?", 1)
	if f, _ := answered(t, c, c.base+again); f["SAMLResponse"] != "" {
		t.Error("didn't ask them to sign in again")
	}
	c.do("POST", "/api/logout", nil, 200)
	c.do("POST", "/api/login/link", m{"token": "x"}, 400)
	k, err := s.db.NewSession(1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(c.base)
	c.Jar.SetCookies(u, []*http.Cookie{{Name: s.cookie(), Value: k, Path: "/"}})
	if f, _ := answered(t, c, c.base+again); f["SAMLResponse"] == "" {
		t.Error("a new sign-in wasn't enough")
	}
}

// Cookies ignore ports, so another port of the same name isn't separate.
func TestGateNeedsItsOwnName(t *testing.T) {
	s, c, _ := gateRig(t)
	s.cfg.URL = "https://home.example.com:8443"
	c.do("PUT", "/api/apps/2/sso", m{"address": "https://home.example.com:9443"}, 400)
	c.do("PUT", "/api/apps/2/sso", m{"address": "http://10.0.0.7:9999"}, 409)
	c.do("PUT", "/api/apps/1/sso", m{"address": "http://10.0.0.7:9999"}, 200)
}

func TestHiddenCharacters(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	for _, n := range []string{"a\x1b[2J", "a\nb", "a\u202eb"} {
		ada.do("PUT", "/api/people/1", m{"first": n, "role": "admin"}, 400)
		ada.do("POST", "/api/groups", m{"name": n}, 400)
	}
}

func TestSameMailbox(t *testing.T) {
	for _, x := range []struct {
		a, b string
		same bool
	}{{"john.doe+x@gmail.com", "JohnDoe@googlemail.com", true}, {"a.b@example.com", "ab@example.com", false}, {"A@example.com", "a@example.com", true}} {
		if sameMailbox(x.a, x.b) != x.same {
			t.Error(x)
		}
	}
}
