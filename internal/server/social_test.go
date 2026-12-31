package server

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"shakerauth/internal/store"
)

// fake stands in for both Google and GitHub.
type fake struct {
	*httptest.Server
	mu     sync.Mutex
	claims m   // changes to what's in the ID token
	github int // the account's id there
	forms  []url.Values
	nonce  string
}

func newFake(t *testing.T, s *Server) *fake {
	f := &fake{claims: m{}, github: 77}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /google", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		f.forms = append(f.forms, r.Form)
		if r.Form.Get("client_secret") != "s3cret" || r.Form.Get("code") != "good" {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		c := m{"iss": "https://accounts.google.com", "aud": "gid", "azp": "gid", "sub": "g-1", "email": "ada@gmail.example", "nonce": f.nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix()}
		for k, v := range f.claims {
			c[k] = v
		}
		b, _ := json.Marshal(c)
		json.NewEncoder(w).Encode(m{"id_token": "e30." + base64.RawURLEncoding.EncodeToString(b) + ".sig", "access_token": "x"})
	})
	mux.HandleFunc("POST /github", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("code") != "good" {
			fmt.Fprint(w, `{"error":"bad_verification_code"}`) // with a 200, as GitHub does
			return
		}
		fmt.Fprint(w, `{"access_token":"tok","token_type":"bearer"}`)
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		json.NewEncoder(w).Encode(m{"id": f.github, "login": "ada-hub"})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	g, h := s.providers[store.Google], s.providers[store.GitHub]
	g.token, h.token, h.user = f.URL+"/google", f.URL+"/github", f.URL+"/user"
	s.providers = map[string]provider{store.Google: g, store.GitHub: h}
	return f
}

// leave starts at `path` and gives what the provider was asked.
func (f *fake) leave(c *client, path string) url.Values {
	c.t.Helper()
	u, err := url.Parse(c.do("POST", path, nil, 200)["url"].(string))
	if err != nil {
		c.t.Fatal(err)
	}
	f.mu.Lock()
	f.nonce = u.Query().Get("nonce")
	f.mu.Unlock()
	return u.Query()
}
func (f *fake) with(c *client, id string, want int) map[string]any {
	c.t.Helper()
	q := f.leave(c, "/api/login/"+id+"/begin")
	return c.do("POST", "/api/login/"+id+"/finish", m{"code": "good", "state": q.Get("state")}, want)
}
func (f *fake) connect(c *client, id string, want int) map[string]any {
	c.t.Helper()
	q := f.leave(c, "/api/account/links/"+id)
	return c.do("POST", "/api/login/"+id+"/finish", m{"code": "good", "state": q.Get("state")}, want)
}

// social has both providers set up. Ada is an admin with a password, and no second step.
func social(t *testing.T) (*Server, *store.Store, func() *client, *client, *fake) {
	s, db, open := start(t)
	s.perIP = newLimiter(10000, time.Minute)
	f := newFake(t, s)
	ada := open()
	ada.do("POST", "/api/setup", m{"code": s.SetupCode(), "username": "ada", "first": "Ada"}, 200)
	ada.do("PUT", "/api/account/password", m{"password": pw}, 200)
	ada.do("PUT", "/api/settings/providers/google", m{"clientId": "gid", "secret": "s3cret"}, 200)
	ada.do("PUT", "/api/settings/providers/github", m{"clientId": "hid", "secret": "s3cret"}, 200)
	return s, db, open, ada, f
}

func TestProviderSettings(t *testing.T) {
	s, db, open := start(t)
	ada, bob := open(), open()
	enrolled(t, s, ada)
	joined(ada, bob, "bob", nil)
	ada.do("POST", "/api/login/google/begin", nil, 400) // off until it's set up
	ada.do("POST", "/api/account/links/google", nil, 400)
	ada.do("POST", "/api/login/myspace/begin", nil, 404)
	bob.do("PUT", "/api/settings/providers/google", m{"clientId": "x", "secret": "y"}, 403)
	ada.do("PUT", "/api/settings/providers/myspace", m{"clientId": "x", "secret": "y"}, 404)
	ada.do("PUT", "/api/settings/providers/google", m{"clientId": "gid"}, 400)
	ada.do("PUT", "/api/settings/providers/google", m{"clientId": "gid", "secret": "s3cret"}, 200)
	ada.do("PUT", "/api/settings/providers/google", m{"clientId": "gid"}, 200)   // keeps the secret
	ada.do("PUT", "/api/settings/providers/google", m{"clientId": "other"}, 400) // but not for another client
	if got := jsonOf(ada.do("GET", "/api/settings", nil, 200)); strings.Contains(got, "s3cret") || !strings.Contains(got, `"clientId":"gid"`) {
		t.Fatalf("settings: %s", got)
	}
	if got := fmt.Sprint(open().do("GET", "/api/state", nil, 200)["providers"]); got != "[google]" {
		t.Fatalf("offered %s", got)
	}
	ada.do("DELETE", "/api/settings/providers/google", nil, 200)
	if l, _ := db.Providers(); len(l) != 0 {
		t.Fatalf("still there: %v", l)
	}
}

func TestSocialSignIn(t *testing.T) {
	_, db, open, ada, f := social(t)
	for _, id := range []string{store.Google, store.GitHub} {
		c := open()
		f.with(c, id, 403) // nobody connected it, and nobody gets an account
		c.do("GET", "/api/apps", nil, 401)
		if n, _ := db.People(); len(n) != 1 {
			t.Fatal("made an account")
		}
		f.connect(ada, id, 200)
		f.with(c, id, 200)
		if got := c.do("GET", "/api/state", nil, 200)["user"].(m)["username"]; got != "ada" {
			t.Fatalf("signed in as %v", got)
		}
	}
	q := f.leave(open(), "/api/login/google/begin")
	for k, want := range map[string]string{"redirect_uri": "http://localhost:8080/signin/google", "client_id": "gid", "scope": "openid email", "code_challenge_method": "S256", "response_type": "code"} {
		if q.Get(k) != want {
			t.Errorf("%s: %q", k, q.Get(k))
		}
	}
	if len(q.Get("nonce")) < 40 || len(q.Get("state")) < 40 || len(q.Get("code_challenge")) != 43 || len(f.forms[0].Get("code_verifier")) < 43 {
		t.Errorf("weak request: %v", q)
	}
	// The name changing there doesn't matter, and the id does.
	f.claims = m{"email": "renamed@gmail.example"}
	f.with(open(), "google", 200)
	f.claims = m{"sub": "g-2"}
	f.with(open(), "google", 403)
	f.github = 78
	f.with(open(), "github", 403)

	ada.do("DELETE", "/api/account/links/google", nil, 200)
	ada.do("DELETE", "/api/account/links/google", nil, 404)
	f.claims = m{}
	f.with(open(), "google", 403)
	if got := jsonOf(ada.do("GET", "/api/state", nil, 200)); strings.Contains(got, "g-1") {
		t.Error("gave the subject away")
	}
}

// An address that matches someone's is no reason to let anyone in.
func TestSocialNeverMatchesEmail(t *testing.T) {
	_, db, open, _, f := social(t)
	if err := db.SetContact(1, store.Email, "ada@gmail.example", store.Verified); err != nil {
		t.Fatal(err)
	}
	f.with(open(), "google", 403)
}

func TestSocialRefusals(t *testing.T) {
	s, _, open, ada, f := social(t)
	f.connect(ada, "google", 200)
	f.connect(ada, "github", 200)
	finish := func(c *client, id, state, code string, want int) {
		t.Helper()
		c.do("POST", "/api/login/"+id+"/finish", m{"code": code, "state": state}, want)
	}
	c := open()
	state := f.leave(c, "/api/login/google/begin").Get("state")
	finish(c, "google", state+"x", "good", 400)
	finish(c, "google", state, "good", 400) // a wrong try spends it

	state = f.leave(c, "/api/login/google/begin").Get("state")
	finish(open(), "google", state, "good", 400) // another browser
	finish(c, "github", state, "good", 400)      // another provider
	state = f.leave(c, "/api/login/google/begin").Get("state")
	finish(c, "google", state, "", 400)
	state = f.leave(c, "/api/login/google/begin").Get("state")
	finish(c, "google", state, "bad", 502)
	state = f.leave(c, "/api/login/github/begin").Get("state")
	finish(c, "github", state, "bad", 502)

	state = f.leave(c, "/api/login/google/begin").Get("state")
	s.flows.mu.Lock()
	for k, x := range s.flows.m {
		x.expires = time.Now().Add(-time.Second)
		s.flows.m[k] = x
	}
	s.flows.mu.Unlock()
	finish(c, "google", state, "good", 400) // too late

	for name, claims := range map[string]m{
		"nonce": {"nonce": "other"}, "no nonce": {"nonce": ""}, "audience": {"aud": "someone-else"}, "party": {"azp": "someone-else"}, "audiences": {"aud": []string{"gid", "x"}},
		"issuer": {"iss": "https://evil.example"}, "expired": {"exp": time.Now().Add(-time.Hour).Unix()}, "future": {"iat": time.Now().Add(time.Hour).Unix()}, "subject": {"sub": ""},
	} {
		f.claims = claims
		t.Run(name, func(t *testing.T) { f.with(c, "google", 502) })
	}
	c.do("GET", "/api/apps", nil, 401)

	// It works once.
	f.claims = m{}
	state = f.leave(c, "/api/login/google/begin").Get("state")
	finish(c, "google", state, "good", 200)
	finish(c, "google", state, "good", 400)

	// Guessing and hammering are slowed like everything else.
	s.perIP = newLimiter(1, time.Minute)
	d := open()
	d.do("POST", "/api/login/google/begin", nil, 200)
	d.do("POST", "/api/login/google/begin", nil, 429)
}

func TestLinkHijack(t *testing.T) {
	s, _, open, ada, f := social(t)
	bob := open()
	joined(ada, bob, "bob", nil)
	f.connect(ada, "google", 200)
	f.connect(bob, "google", 409) // it's Ada's

	// Someone else's half-finished connection does nothing in this browser, signed in or not.
	state := f.leave(bob, "/api/account/links/github").Get("state")
	ada.do("POST", "/api/login/github/finish", m{"code": "good", "state": state}, 400)

	// Nor does it carry over to the next person or session in the same browser.
	state = f.leave(bob, "/api/account/links/github").Get("state")
	bob.do("POST", "/api/logout", nil, 200)
	bob.do("POST", "/api/login/github/finish", m{"code": "good", "state": state}, 401)
	password(bob, "bob", 200)
	state = f.leave(bob, "/api/account/links/github").Get("state")
	step := bob.step(s)
	password(bob, "ada", 200)
	bob.setStep(s, step)
	bob.do("POST", "/api/login/github/finish", m{"code": "good", "state": state}, 401)
	if got := jsonOf(ada.do("GET", "/api/account", nil, 200)); strings.Contains(got, "ada-hub") {
		t.Fatal("connected to the wrong account")
	}
	// A connection isn't a sign-in: it never signs in whoever owns the account there.
	open().do("POST", "/api/account/links/google", nil, 401)
}

func (c *client) step(s *Server) string {
	u, _ := url.Parse(c.base)
	for _, x := range c.Jar.Cookies(u) {
		if x.Name == s.cookie()+"-step" {
			return x.Value
		}
	}
	c.t.Fatal("no step")
	return ""
}
func (c *client) setStep(s *Server, v string) {
	u, _ := url.Parse(c.base)
	c.Jar.SetCookies(u, []*http.Cookie{{Name: s.cookie() + "-step", Value: v, Path: "/"}})
}

func TestLinkNeedsRecentSignIn(t *testing.T) {
	s, _, _, ada, f := social(t)
	f.connect(ada, "google", 200)
	raw, err := sql.Open("sqlite", filepath.Join(s.cfg.DataDir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE sessions SET created=created-3600`); err != nil {
		t.Fatal(err)
	}
	ada.do("POST", "/api/account/links/github", nil, 403)
	ada.do("DELETE", "/api/account/links/google", nil, 403)
	ada.do("POST", "/api/account/code/backup", nil, 403)
}

func TestSocialKeepsTheRules(t *testing.T) {
	_, db, open, ada, f := social(t)
	addCode(t, ada) // so she can require one
	bob := open()
	joined(ada, bob, "bob", nil)
	f.connect(bob, "google", 200)

	// A second step is still asked for.
	secret := addCode(t, bob)
	c := open()
	if out := f.with(c, "google", 200); out["code"] != true {
		t.Fatalf("no second step: %v", out)
	}
	c.do("GET", "/api/apps", nil, 401)
	c.do("POST", "/api/login/code", m{"code": code(t, secret, time.Now())}, 200)
	c.do("GET", "/api/apps", nil, 200)
	bob.do("DELETE", "/api/account/code", nil, 200)

	// Required but not set up: they have to do that before anything else.
	ada.do("PUT", "/api/settings", m{"requireCode": true}, 200)
	c = open()
	f.with(c, "google", 200)
	c.do("GET", "/api/apps", nil, 403)

	// Removing the password would leave only Google, which could be turned off at any time.
	ada.do("PUT", "/api/settings", m{"requireCode": false}, 200)
	bob.do("DELETE", "/api/account/password", nil, 409)
	if err := db.AddPasskey(2, "Key", &webauthn.Credential{ID: []byte("k")}); err != nil {
		t.Fatal(err)
	}
	bob.do("DELETE", "/api/account/password", nil, 200)
	f.with(open(), "google", 200)
	// With only a passkey and a second step required, Google alone is less than they need.
	ada.do("PUT", "/api/settings", m{"requireCode": true}, 200)
	f.with(open(), "google", 403)
	ada.do("PUT", "/api/settings", m{"requireCode": false}, 200)
	bob.do("DELETE", "/api/account/links/google", nil, 200) // the passkey is still there
	f.connect(bob, "google", 200)

	ada.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member", "disabled": true}, 200)
	f.with(open(), "google", 403)
	ada.do("DELETE", "/api/people/2", nil, 200)
	f.connect(ada, "google", 200) // free again
}

// Codes by email to the mailbox of the same Google account prove nothing more.
func TestSameMailboxIsNoSecondStep(t *testing.T) {
	_, db, _, ada, _ := posting(t)
	if err := db.SetContact(1, store.Email, "ada@gmail.example", store.Verified); err != nil {
		t.Fatal(err)
	}
	ada.do("PUT", "/api/settings", m{"messageCodes": true}, 200)
	ada.do("DELETE", "/api/account/code", nil, 200) // and the backup codes with it
	if err := db.SetCodes(1, store.Email, true); err != nil {
		t.Fatal(err)
	}
	u, err := db.UserByID(1)
	if err != nil {
		t.Fatal(err)
	}
	if linkWorks(u, store.Email) || !linkWorks(u, "") {
		t.Fatal("the mailbox counted twice")
	}
	codes := ada.do("POST", "/api/account/code/backup", nil, 200)["backup"].([]any)
	if u, _ = db.UserByID(1); len(codes) != 10 || !linkWorks(u, store.Email) {
		t.Fatal("a backup code is something else, so it should count")
	}
}

func TestBackupCodes(t *testing.T) {
	s, db, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	left := func() int { return int(ada.do("GET", "/api/account", nil, 200)["backupCodes"].(float64)) }
	if left() != 10 {
		t.Fatalf("%d codes after setup", left())
	}
	codes := func() (out []string) {
		for _, c := range ada.do("POST", "/api/account/code/backup", nil, 200)["backup"].([]any) {
			out = append(out, c.(string))
		}
		return
	}
	old, list := codes(), codes()
	if len(list) != 10 || len(list[0]) != 11 || list[0] == list[1] {
		t.Fatalf("got %v", list)
	}
	try := func(c *client, code string, want int) {
		t.Helper()
		c.do("POST", "/api/login/code", m{"method": "backup", "code": code}, want)
	}
	c := open()
	if got := fmt.Sprint(password(c, "ada", 200)["methods"]); !strings.Contains(got, "backup") {
		t.Fatalf("not offered: %s", got)
	}
	c.do("POST", "/api/login/code/send", m{"method": "backup"}, 400)
	try(c, old[0], 401)
	try(c, "", 401)
	try(c, strings.ToLower(strings.ReplaceAll(list[0], "-", " ")), 200) // however it's typed
	if left() != 9 {
		t.Fatalf("%d left", left())
	}
	d := open()
	password(d, "ada", 200)
	try(d, list[0], 401)

	// Two at once: only one gets it.
	var wg sync.WaitGroup
	hits := make(chan bool, 8)
	for range 8 {
		wg.Go(func() {
			ok, err := db.UseBackupCode(1, list[1])
			if err != nil {
				t.Error(err)
			}
			hits <- ok
		})
	}
	wg.Wait()
	close(hits)
	n := 0
	for ok := range hits {
		if ok {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("one code worked %d times", n)
	}
	if ok, _ := db.UseBackupCode(2, list[2]); ok {
		t.Fatal("worked for someone else")
	}
	events, _ := db.Events(50)
	var log string
	for _, e := range events {
		log += e.Method + ": " + e.Detail + "\n"
	}
	if !strings.Contains(log, "Backup code: Signed in") || !strings.Contains(log, "Created backup codes") || strings.Contains(log, list[0]) {
		t.Fatalf("log: %s", log)
	}

	// They go with the second step, whoever turns it off.
	ada.do("DELETE", "/api/account/code", nil, 200)
	if left() != 0 {
		t.Fatal("kept without a second step")
	}
	ada.do("POST", "/api/account/code/backup", nil, 400)
	addCode(t, ada)
	if left() != 10 {
		t.Fatal("no new ones")
	}
	if _, err := db.NewRecovery("ada"); err != nil || left() != 10 {
		t.Fatal("a recovery link shouldn't change them")
	}
	if err := db.ClearCodes(1); err != nil || left() != 0 {
		t.Fatal("code-off should remove them")
	}
}

func TestBackupCodesAreSlowed(t *testing.T) {
	s, _, open := start(t)
	enrolled(t, s, open())
	c := open()
	password(c, "ada", 200)
	for range 10 {
		c.do("POST", "/api/login/code", m{"method": "backup", "code": "AAAAA-AAAAA"}, 401)
	}
	c.do("POST", "/api/login/code", m{"method": "backup", "code": "AAAAA-AAAAA"}, 429)
}

func TestRememberUsername(t *testing.T) {
	s, _, open := start(t)
	ada, bob := open(), open()
	enrolled(t, s, ada)
	joined(ada, bob, "bob", nil)
	last := func(c *client) any { return c.do("GET", "/api/state", nil, 200)["last"] }
	c := open()
	password(c, "bob", 200)
	c.do("POST", "/api/logout", nil, 200)
	if last(c) != nil {
		t.Fatal("kept a username while it's off")
	}
	password(c, "bob", 200)
	ada.do("PUT", "/api/settings", m{"rememberUsername": true}, 200)
	c.do("POST", "/api/logout", nil, 200)
	if last(c) != "bob" {
		t.Fatal("signed in before it was turned on, so not kept")
	}
	password(c, "BOB", 200)
	if last(c) != nil {
		t.Fatal("no need for it while signed in")
	}
	c.do("POST", "/api/logout", nil, 200)
	got := c.do("GET", "/api/state", nil, 200)
	if got["last"] != "bob" || got["renew"] != nil || got["user"] != nil {
		t.Fatalf("got %v", got)
	}
	if last(open()) != nil {
		t.Fatal("told another browser")
	}
	joined(ada, open(), "cat", nil)
	password(c, "cat", 200)
	c.do("POST", "/api/logout", nil, 200)
	if last(c) != "cat" {
		t.Fatal("still the one before")
	}
	password(c, "cat", 200)
	c.do("POST", "/api/logout?forget", nil, 200)
	if last(c) != nil {
		t.Fatal("kept for someone else")
	}
	password(c, "bob", 200)
	c.do("POST", "/api/logout", nil, 200)
	ada.do("PUT", "/api/settings", m{"rememberUsername": false}, 200)
	if last(c) != nil {
		t.Fatal("turning it off should clear it")
	}
	ada.do("PUT", "/api/settings", m{"rememberUsername": true}, 200)
	if last(c) != nil {
		t.Fatal("only hidden, not cleared")
	}
}

// Asked once. A tab that was open before doesn't undo that when it saves its settings.
func TestPasskeyOfferedOnce(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	asked := func() any {
		return ada.do("GET", "/api/state", nil, 200)["user"].(m)["prefs"].(m)["asked"]
	}
	look := m{"wallpaper": "yosemite", "dim": 0.2, "blur": 0, "size": 80, "view": "cards", "theme": "", "asked": false}
	ada.do("PUT", "/api/prefs", look, 200)
	if asked() != false {
		t.Fatalf("got %v", asked())
	}
	ada.do("POST", "/api/account/passkeys/offered", nil, 200)
	ada.do("PUT", "/api/prefs", look, 200)
	if asked() != true {
		t.Fatal("would be asked again")
	}
}

func TestWaitingPasskeyStep(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	// Pages that are only open don't use up anyone's attempts.
	for range 40 {
		ada.do("POST", "/api/login/passkey/begin?waiting", nil, 200)
	}
	ada.do("POST", "/api/login/passkey/begin", nil, 200)
	// Nor do they take the place of a step someone is in the middle of.
	if s.stepCookie("login") == s.stepCookie("passkey") {
		t.Fatal("they share a cookie")
	}
	if ada.do("GET", "/api/state", nil, 200)["passkeyHere"] != false {
		t.Fatal("no passkey was made here")
	}
}
