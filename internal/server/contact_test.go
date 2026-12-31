package server

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"shakerauth/internal/store"
)

type sent struct{ to, subject, text, html, raw string }

// post is a mail server that keeps what it's given.
type post struct {
	t    *testing.T
	port int
	got  chan sent
	mu   sync.Mutex
	cert *tls.Config // offers STARTTLS when set
	auth string      // AUTH mechanisms to offer
	seen []string    // every line a client sent, with "tls " before those that were encrypted
	fail bool
}

func newPost(t *testing.T, cert *tls.Config, auth string) *post {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	p := &post{t: t, port: l.Addr().(*net.TCPAddr).Port, got: make(chan sent, 50), cert: cert, auth: auth}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go p.serve(c)
		}
	}()
	return p
}

func (p *post) serve(c net.Conn) {
	defer c.Close()
	r, how := bufio.NewReader(c), ""
	say := func(l string) { io.WriteString(c, l+"\r\n") }
	say("220 hi")
	to := ""
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			return
		}
		l = strings.TrimSpace(l)
		p.mu.Lock()
		p.seen = append(p.seen, how+l)
		fail := p.fail
		p.mu.Unlock()
		switch verb := strings.ToUpper(strings.SplitN(l, " ", 2)[0]); verb {
		case "EHLO":
			say("250-mail.example.com")
			if p.cert != nil && how == "" {
				say("250-STARTTLS")
			}
			if p.auth != "" {
				say("250-AUTH " + p.auth)
			}
			say("250 ok")
		case "STARTTLS":
			say("220 go")
			x := tls.Server(c, p.cert)
			c, r, how = x, bufio.NewReader(x), "tls "
		case "AUTH":
			if strings.HasPrefix(l, "AUTH LOGIN") {
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				r.ReadString('\n')
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				l, _ = r.ReadString('\n')
				b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(l))
				l = string(b)
			} else {
				b, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(l, "AUTH PLAIN "))
				l = string(b)
			}
			if strings.HasSuffix(l, "s3cret") {
				say("235 ok")
			} else {
				say("535 wrong password")
			}
		case "RCPT":
			if fail {
				say("550 no such person")
				continue
			}
			to = strings.Trim(l[len("RCPT TO:"):], "<>")
			say("250 ok")
		case "DATA":
			say("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			p.got <- open(p.t, to, b.String())
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func open(t *testing.T, to, raw string) sent {
	x := sent{to: to, raw: raw}
	msg, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Errorf("not a message: %v", err)
		return x
	}
	x.subject, _ = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	_, params, _ := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	parts := multipart.NewReader(msg.Body, params["boundary"])
	for _, into := range []*string{&x.text, &x.html} {
		part, err := parts.NextRawPart()
		if err != nil {
			t.Errorf("missing part: %v", err)
			return x
		}
		b, _ := io.ReadAll(quotedprintable.NewReader(part))
		*into = string(b)
	}
	return x
}

func (p *post) next() sent {
	p.t.Helper()
	select {
	case m := <-p.got:
		return m
	case <-time.After(5 * time.Second):
		p.t.Fatal("nothing was sent")
		return sent{}
	}
}

var linkRE2, codeRE2 = regexp.MustCompile(`https?://\S+#(\S+)`), regexp.MustCompile(`\b\d{6}\b`)

func (x sent) token() string { return linkRE2.FindStringSubmatch(x.text)[1] }
func (x sent) code() string  { return codeRE2.FindString(x.text) }

// posting starts a server that can send email. Ada is the admin and her address is verified.
func posting(t *testing.T) (*Server, *store.Store, func() *client, *client, *post) {
	s, db, open := start(t)
	s.perIP, s.perSend, s.perAsk = newLimiter(10000, time.Minute), newLimiter(10000, time.Minute), newLimiter(10000, time.Minute)
	ada, p := open(), newPost(t, nil, "")
	enrolled(t, s, ada)
	ada.do("PUT", "/api/settings/mail", m{"host": "127.0.0.1", "port": p.port, "security": "none", "from": "auth@example.com"}, 200)
	verify(ada, p, "ada@example.com")
	return s, db, open, ada, p
}

func verify(c *client, p *post, a string) {
	c.t.Helper()
	c.do("PUT", "/api/account/contact/email", m{"address": a}, 200)
	x := p.next()
	if x.to != a {
		c.t.Fatalf("sent to %s", x.to)
	}
	c.do("POST", "/api/account/contact/email/verify", m{"code": x.code()}, 200)
}

// quiet checks that nothing was sent, once everything on its way has gone.
func quiet(t *testing.T, s *Server, p *post) {
	t.Helper()
	for s.sending.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
	select {
	case x := <-p.got:
		t.Fatalf("sent %q to %s", x.subject, x.to)
	default:
	}
}

func email(c *client) m { return c.do("GET", "/api/account", nil, 200)["email"].(m) }

func TestAddressHasToBeProven(t *testing.T) {
	s, db, open, ada, p := posting(t)
	bob := open()
	joined(ada, bob, "bob", nil)
	quiet(t, s, p)
	bob.do("PUT", "/api/account/contact/email", m{"address": "ADA@example.com"}, 409)
	for _, a := range []string{"", "x", "a b@example.com", "a@example.com\r\nBcc: x@example.com", "Bob <bob@example.com>", "a@b,c@d", "a@exa_mple.com"} {
		bob.do("PUT", "/api/account/contact/email", m{"address": a}, 400)
	}
	bob.do("PUT", "/api/account/contact/fax", m{"address": "x"}, 404)

	bob.do("PUT", "/api/account/contact/email", m{"address": "bob@example.com"}, 200)
	right := p.next().code()
	wrong := "000000"
	if right == wrong {
		wrong = "111111"
	}
	if email(bob)["address"] != "" {
		t.Fatal("saved before it was verified")
	}
	for range sentCodeTries {
		bob.do("POST", "/api/account/contact/email/verify", m{"code": wrong}, 400)
	}
	bob.do("POST", "/api/account/contact/email/verify", m{"code": right}, 400) // too late
	verify(bob, p, "bob@example.com")
	if e := email(bob); e["address"] != "bob@example.com" || e["verified"] != true {
		t.Fatalf("got %v", e)
	}
	// The code is for this address and this person.
	bob.do("PUT", "/api/account/contact/email", m{"address": "new@example.com"}, 200)
	c := p.next().code()
	bob.do("POST", "/api/account/contact/phone/verify", m{"code": c}, 400)

	// Changing it tells the old one, and links that went there stop working.
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	old := p.next().token()
	verify2 := func(a string) (told sent) {
		bob.do("PUT", "/api/account/contact/email", m{"address": a}, 200)
		bob.do("POST", "/api/account/contact/email/verify", m{"code": p.next().code()}, 200)
		return p.next()
	}
	if told := verify2("new@example.com"); told.to != "bob@example.com" || !strings.Contains(told.subject, "changed") {
		t.Fatalf("told %s %q", told.to, told.subject)
	}
	open().do("POST", "/api/login/link", m{"token": old}, 400)
	bob.do("DELETE", "/api/account/contact/email", nil, 200)
	if x := p.next(); x.to != "new@example.com" {
		t.Fatalf("told %s", x.to)
	}
	quiet(t, s, p)
	if _, err := db.UserByEmail(""); err != store.ErrNotFound {
		t.Fatal("found someone by an empty address")
	}
}

// Someone typing an address in first can't keep it from the person who can prove it's theirs.
func TestProvenAddressWins(t *testing.T) {
	_, db, open, ada, p := posting(t)
	bob, cat := open(), open()
	joined(ada, bob, "bob", nil)
	joined(ada, cat, "cat", nil)
	if err := db.SetContact(2, store.Email, "cat@example.com", store.Typed); err != nil {
		t.Fatal(err)
	}
	verify(cat, p, "Cat@example.com")
	if email(bob)["address"] != "" || email(cat)["verified"] != true {
		t.Fatal("the wrong person has it")
	}
	if err := db.SetContact(2, store.Email, "cat@example.com", store.Verified); err != store.ErrEmailTaken {
		t.Fatalf("got %v", err)
	}
}

func TestOldSessionCannotChangeAddress(t *testing.T) {
	s, _, _ := start(t)
	h := s.contactUser(func(*visit) (any, error) { t.Error("ran"); return nil, nil })
	if _, err := h(httptest.NewRequest("PUT", "/", nil), httptest.NewRecorder()); err.(problem).status != 401 {
		t.Fatal(err)
	}
	if err := fresh(&visit{session: &store.Session{Created: time.Now().Add(-time.Hour).Unix()}}); err == nil {
		t.Fatal("an old session is fine")
	}
}

func TestForgotPassword(t *testing.T) {
	s, db, open, ada, p := posting(t)
	bob := open()
	joined(ada, bob, "bob", nil)
	c := open()
	if x := c.do("GET", "/api/state", nil, 200); x["canReset"] != true || x["emailLinks"] != false {
		t.Fatalf("state: %v", x)
	}
	// The answer never says who exists, or who has an address.
	want := fmt.Sprint(c.do("POST", "/api/login/forgot", m{"username": "ada"}, 200))
	first := p.next()
	for _, n := range []string{"nobody", "bob", "no@example.com", "ada@example.org"} {
		if got := fmt.Sprint(c.do("POST", "/api/login/forgot", m{"username": n}, 200)); got != want {
			t.Fatalf("%s: %s", n, got)
		}
	}
	quiet(t, s, p)
	if first.to != "ada@example.com" || !strings.Contains(first.html, first.token()) || !strings.Contains(first.text, "/reset#") {
		t.Fatalf("got %+v", first)
	}

	// Ada has an authenticator app, and a link doesn't get around it.
	secret := addCode(t, ada)
	if out := c.do("POST", "/api/login/link", m{"token": first.token()}, 200); out["code"] != true {
		t.Fatalf("no second step: %v", out)
	}
	c.do("GET", "/api/account", nil, 401)
	ada.do("GET", "/api/account", nil, 200) // nor does it sign her out before then
	c.do("POST", "/api/login/code", m{"code": "000"}, 401)
	c.do("POST", "/api/login/code/send", m{"method": "email"}, 400)
	c.do("POST", "/api/login/code", m{"code": "123456", "method": "email"}, 400)
	if out := c.do("POST", "/api/login/code", m{"code": code(t, secret, time.Now())}, 200); out["reset"] != true {
		t.Fatalf("got %v", out)
	}
	ada.do("GET", "/api/account", nil, 401)
	c.do("PUT", "/api/account/password", m{"password": pw + "!"}, 200)
	open().do("POST", "/api/login/link", m{"token": first.token()}, 400) // once

	// Without a second step it's enough, and a newer one or a new password cancels the rest.
	verify(bob, p, "bob@example.com")
	open().do("POST", "/api/login/forgot", m{"username": " BOB@example.com "}, 200)
	one := p.next().token()
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	two := p.next().token()
	d := open()
	d.do("POST", "/api/login/link", m{"token": one}, 200)
	d.do("GET", "/api/apps", nil, 200)
	bob.do("GET", "/api/apps", nil, 401)
	open().do("POST", "/api/login/link", m{"token": two}, 400)
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	three := p.next().token()
	d.do("PUT", "/api/account/password", m{"password": pw}, 200)
	open().do("POST", "/api/login/link", m{"token": three}, 400)
	// The two kinds of link can't be used for each other.
	open().do("POST", "/api/recover", m{"token": three}, 400)

	// A disabled account gets nothing, and what it already had stops working.
	open().do("POST", "/api/login/forgot", m{"username": "bob@EXAMPLE.com"}, 200)
	four := p.next().token()
	if _, err := db.SavePerson(2, store.FullName{First: "Bob"}, store.Member, true, false, true); err != nil {
		t.Fatal(err)
	}
	open().do("POST", "/api/login/link", m{"token": four}, 400)
	s.perAsk = newLimiter(1000, time.Minute)
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	quiet(t, s, p)

	// Asking again and again is slowed, the same for names that don't exist.
	s.perAsk = newLimiter(3, time.Minute)
	for _, n := range []string{"ada", "ghost"} {
		for range 3 {
			open().do("POST", "/api/login/forgot", m{"username": n}, 200)
		}
		open().do("POST", "/api/login/forgot", m{"username": n}, 429)
	}
}

func TestCommandLineRecoveryNeedsNoEmail(t *testing.T) {
	s, db, open, ada, _ := posting(t)
	addCode(t, ada)
	ada.do("DELETE", "/api/settings/mail", nil, 200)
	open().do("POST", "/api/login/forgot", m{"username": "ada"}, 400)
	token, err := db.NewRecovery("ada")
	if err != nil {
		t.Fatal(err)
	}
	c := open()
	c.do("POST", "/api/recover", m{"token": token}, 200)
	c.do("GET", "/api/apps", nil, 200)
	_ = s
}

func TestEmailLink(t *testing.T) {
	s, _, open, ada, p := posting(t)
	bob := open()
	joined(ada, bob, "bob", nil)
	verify(bob, p, "bob@example.com")
	open().do("POST", "/api/login/email", m{"username": "bob"}, 400) // off until an admin turns it on
	ada.do("PUT", "/api/settings", m{"emailLinks": true}, 200)
	ask := func() string {
		t.Helper()
		open().do("POST", "/api/login/email", m{"username": "bob"}, 200)
		return p.next().token()
	}
	c, link := open(), ask()
	c.do("POST", "/api/login/link", m{"token": link}, 200)
	c.do("GET", "/api/apps", nil, 200)
	bob.do("GET", "/api/apps", nil, 200) // other devices stay signed in
	open().do("POST", "/api/login/link", m{"token": link}, 400)

	link = ask()
	ada.do("PUT", "/api/settings", m{"emailLinks": false}, 200)
	open().do("POST", "/api/login/link", m{"token": link}, 400)
	ada.do("PUT", "/api/settings", m{"emailLinks": true}, 200)

	// Email codes can't be the second step after an email link, so the link alone isn't offered.
	ada.do("PUT", "/api/settings", m{"messageCodes": true}, 200)
	link = ask()
	bob.do("PUT", "/api/account/contact/email/codes", m{"on": true}, 200)
	open().do("POST", "/api/login/link", m{"token": link}, 400)
	for _, how := range []string{"email", "forgot"} {
		open().do("POST", "/api/login/"+how, m{"username": "bob"}, 200)
		if x := p.next(); strings.Contains(x.text, "#") || !strings.Contains(x.subject, "can't") {
			t.Fatalf("%s: %s", how, x.text)
		}
	}
	bob.do("PUT", "/api/account/contact/email/codes", m{"on": false}, 200)

	// Someone who must have a second step still has to set it up.
	ada.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member", "requireCode": true}, 200)
	c = open()
	c.do("POST", "/api/login/link", m{"token": ask()}, 200)
	c.do("GET", "/api/apps", nil, 403)
	_ = s
}

func TestLinkNeedsMoreForPasskeys(t *testing.T) {
	// Passkeys are two steps in one, so an email link would be a step down when two are required.
	u := &store.User{CodeRequired: true, Passkeys: []store.Passkey{{}}}
	if linkWorks(u, store.Email) {
		t.Fatal("one step was enough")
	}
	if u.CodeRequired = false; !linkWorks(u, store.Email) {
		t.Fatal("refused when nothing more is needed")
	}
	u = &store.User{PasswordHash: "x", Email: store.Contact{Address: "a@b", Codes: true}, Phone: store.Contact{Address: "+15550101234", Codes: true}}
	if l := proofs(u, store.Email); len(l) != 1 || l[0].Method != store.Phone || l[0].To != "•••• 1234" || !linkWorks(u, store.Email) {
		t.Fatalf("got %v", l)
	}
}

func TestCodesByMessage(t *testing.T) {
	s, _, open, ada, p := posting(t)
	bob := open()
	joined(ada, bob, "bob", nil)
	on := func(want int) { t.Helper(); bob.do("PUT", "/api/account/contact/email/codes", m{"on": true}, want) }
	on(400) // off for everyone
	ada.do("PUT", "/api/settings", m{"messageCodes": true, "requireCode": true}, 200)
	bob.do("GET", "/api/apps", nil, 403)
	ada.do("PUT", "/api/settings", m{"requireCode": false}, 200)
	on(400) // no address
	verify(bob, p, "bob@example.com")
	on(200)
	ada.do("PUT", "/api/settings", m{"requireCode": true}, 200)
	bob.do("GET", "/api/apps", nil, 200) // it counts as a second step
	bob.do("PUT", "/api/account/contact/email/codes", m{"on": false}, 400)
	bob.do("DELETE", "/api/account/contact/email", nil, 400)
	if e := email(bob); e["codes"] != true || e["address"] == "" {
		t.Fatalf("lost it: %v", e)
	}

	c := open()
	out := password(c, "bob", 200)
	if fmt.Sprint(out["methods"]) != "[map[method:email to:b•••@example.com]]" {
		t.Fatalf("methods: %v", out)
	}
	c.do("POST", "/api/login/code", m{"code": "", "method": "email"}, 400) // nothing sent yet
	c.do("POST", "/api/login/code", m{"code": "", "method": "app"}, 401)
	c.do("POST", "/api/login/code/send", m{"method": "phone"}, 400)
	c.do("POST", "/api/login/code/send", m{"method": "email"}, 200)
	first := p.next().code()
	c.do("POST", "/api/login/code/send", m{"method": "email"}, 200)
	second := p.next().code()
	if first != second {
		c.do("POST", "/api/login/code", m{"code": first, "method": "email"}, 401) // replaced
	}
	c.do("GET", "/api/apps", nil, 401)
	c.do("POST", "/api/login/code", m{"code": second[:3] + " " + second[3:], "method": "email"}, 200)
	c.do("GET", "/api/apps", nil, 200)

	// Five wrong tries end a code.
	d := open()
	password(d, "bob", 200)
	d.do("POST", "/api/login/code/send", m{"method": "email"}, 200)
	right := p.next().code()
	for i := range sentCodeTries {
		d.do("POST", "/api/login/code", m{"code": fmt.Sprintf("x%d", i), "method": "email"}, 401)
	}
	d.do("POST", "/api/login/code", m{"code": right, "method": "email"}, 401)

	// It's no use to someone who hasn't given the password in the same browser.
	e := open()
	e.do("POST", "/api/login/code", m{"code": right, "method": "email"}, 400)
	e.do("POST", "/api/login/code/send", m{"method": "email"}, 400)

	// If the mail server breaks, the password alone still isn't enough.
	p.mu.Lock()
	p.fail = true
	p.mu.Unlock()
	password(d, "bob", 200)
	d.do("POST", "/api/login/code/send", m{"method": "email"}, 502)
	d.do("GET", "/api/apps", nil, 401)
	p.mu.Lock()
	p.fail = false
	p.mu.Unlock()
	d.do("POST", "/api/login/code/send", m{"method": "email"}, 200)
	d.do("POST", "/api/login/code", m{"code": p.next().code(), "method": "email"}, 200)

	// Turning them off means setting up an app instead.
	ada.do("PUT", "/api/settings", m{"messageCodes": false}, 200)
	d.do("GET", "/api/apps", nil, 403)
	addCode(t, d)
	d.do("GET", "/api/apps", nil, 200)
	_ = s
}

func TestInvitesBySending(t *testing.T) {
	s, _, open, ada, p := posting(t)
	ada.do("POST", "/api/people", m{"first": "x", "username": "x", "role": "member", "send": "email"}, 400)
	ada.do("POST", "/api/people", m{"first": "x", "username": "x", "role": "member", "email": "Ada@Example.com"}, 409)
	ada.do("POST", "/api/people", m{"first": "x", "username": "x", "role": "member", "phone": "+1 555 010 1234", "send": "phone"}, 400) // texts aren't set up
	ada.do("POST", "/api/people", m{"first": "Bob\r\nBcc: evil@example.com", "username": "bob", "role": "member"}, 400)
	out := ada.do("POST", "/api/people", m{"first": "Bob", "username": "bob", "role": "member", "email": "bob@example.com", "send": "email"}, 200)
	if out["link"] != nil || out["sent"] != "bob@example.com" {
		t.Fatalf("the manager can see the link: %v", out)
	}
	x := p.next()
	if x.to != "bob@example.com" || !strings.Contains(x.text, "/join#") {
		t.Fatalf("got %+v", x)
	}
	open().do("POST", "/api/login/link", m{"token": x.token()}, 400)
	bob := open()
	bob.do("POST", "/api/recover", m{"token": x.token()}, 200)
	bob.do("PUT", "/api/account/password", m{"password": pw}, 200)
	if email(bob)["verified"] != true {
		t.Fatal("following the invite didn't verify the address")
	}
	// A link that was only shown proves nothing.
	cat := open()
	joined(ada, cat, "cat", m{"email": "cat@example.com"})
	if email(cat)["verified"] != false {
		t.Fatal("verified without sending anything")
	}
	ada.do("POST", "/api/people/3/send", m{"by": "email"}, 400) // so it can't be sent a recovery link
	ada.do("POST", "/api/people/2/send", m{"by": "email"}, 200)
	x = p.next()
	bob2 := open()
	bob2.do("POST", "/api/recover", m{"token": x.token()}, 200)
	bob.do("GET", "/api/apps", nil, 401)

	// When it can't be sent there's a link to pass on, and the reason.
	p.mu.Lock()
	p.fail = true
	p.mu.Unlock()
	out = ada.do("POST", "/api/people", m{"first": "Dan", "username": "dan", "role": "member", "email": "dan@example.com", "send": "email"}, 200)
	if out["link"] == nil || !strings.Contains(out["problem"].(string), "550") {
		t.Fatalf("got %v", out)
	}
	quiet(t, s, p)
}

// People: 1 ada (admin), 2 pam (people), 3 bob (member), 4 max (apps).
func TestManagerCannotTakeOverThroughAddresses(t *testing.T) {
	s, db, open, ada, p := posting(t)
	pam, bob, max := open(), open(), open()
	joined(ada, pam, "pam", m{"role": "people"})
	joined(ada, bob, "bob", nil)
	joined(ada, max, "max", m{"role": "apps"})
	for _, id := range []string{"1", "2", "4"} {
		pam.do("PUT", "/api/people/"+id, m{"first": "x", "role": "member", "email": "pam2@example.com"}, 403)
		pam.do("POST", "/api/people/"+id+"/send", m{"by": "email"}, 403)
	}
	u, _ := db.UserByID(1)
	if u.Email.Address != "ada@example.com" {
		t.Fatal("changed an admin's address")
	}
	// She can put her own address on a member, but it isn't good for anything.
	pam.do("PUT", "/api/people/3", m{"first": "Bob", "role": "member", "email": "pam2@example.com"}, 200)
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	quiet(t, s, p)

	// Even if she got it verified, it stops being good for signing in once Bob gets a role.
	if err := db.SetContact(3, store.Email, "pam2@example.com", store.Verified); err != nil {
		t.Fatal(err)
	}
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	link := p.next().token()
	ada.do("PUT", "/api/people/3", m{"first": "Bob", "role": "admin"}, 200)
	open().do("POST", "/api/login/link", m{"token": link}, 400)
	open().do("POST", "/api/login/forgot", m{"username": "bob"}, 200)
	quiet(t, s, p)

	// App managers see who there is, and not how to reach them.
	list := func(c *client) string { return jsonOf(c.do("GET", "/api/people", nil, 200)) }
	if strings.Contains(list(max), "example.com") || !strings.Contains(list(pam), "ada@example.com") {
		t.Fatal("the wrong people see addresses")
	}
	max.do("GET", "/api/settings", nil, 403)
	pam.do("GET", "/api/settings", nil, 403)
}

func TestSettingsKeepSecrets(t *testing.T) {
	s, db, _, ada, p := posting(t)
	set := func(change m, want int) {
		t.Helper()
		b := m{"host": "127.0.0.1", "port": p.port, "security": "none", "username": "u", "from": "auth@example.com"}
		for k, v := range change {
			b[k] = v
		}
		ada.do("PUT", "/api/settings/mail", b, want)
	}
	set(nil, 400) // no password yet
	set(m{"password": "s3cret"}, 200)
	if got := jsonOf(ada.do("GET", "/api/settings", nil, 200)); strings.Contains(got, "s3cret") {
		t.Fatalf("gave the password away: %s", got)
	}
	set(m{"from": "new@example.com"}, 200)
	if c, _ := db.Mail(); c.Password != "s3cret" || c.From != "new@example.com" {
		t.Fatalf("got %+v", c)
	}
	// The saved password only goes where it was meant to.
	set(m{"host": "evil.example"}, 400)
	set(m{"username": "other"}, 400)
	for _, x := range []m{{"host": "a b"}, {"port": 0}, {"from": ""}, {"from": "x\r\nBcc: y@example.com"}, {"security": "maybe"}, {"password": "a\r\nb"}} {
		set(x, 400)
	}
	ada.do("DELETE", "/api/settings/mail", nil, 200)
	ada.do("PUT", "/api/settings", m{"emailLinks": true}, 400)
	ada.do("PUT", "/api/settings", m{"messageCodes": true}, 400)
	ada.do("POST", "/api/settings/mail/test", m{"to": "x@example.com"}, 400)
	_ = s
}

func TestMailEncryption(t *testing.T) {
	site := httptest.NewTLSServer(http.NotFoundHandler())
	defer site.Close()
	cert := &tls.Config{Certificates: site.TLS.Certificates}
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	try := func(p *post, change m, want int, says string) {
		t.Helper()
		b := m{"host": "127.0.0.1", "port": p.port, "security": "", "username": "u", "password": "s3cret", "from": "auth@example.com"}
		for k, v := range change {
			b[k] = v
		}
		ada.do("PUT", "/api/settings/mail", b, 200)
		s.perSend = newLimiter(100, time.Minute)
		if out := ada.do("POST", "/api/settings/mail/test", m{"to": "ada@example.com"}, want); want != 200 && !strings.Contains(out["error"].(string), says) {
			t.Fatalf("said %v, want %q", out["error"], says)
		}
		if want == 200 {
			p.next()
		}
	}
	saw := func(p *post, what string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return strings.Contains(strings.Join(p.seen, "\n"), what)
	}
	plain := newPost(t, nil, "PLAIN")
	try(plain, nil, 400, "doesn't offer encryption")
	try(plain, m{"security": "starttls"}, 400, "doesn't offer encryption")
	if saw(plain, "AUTH") || saw(plain, "MAIL") {
		t.Fatal("carried on without encryption")
	}
	try(plain, m{"security": "none"}, 200, "")
	try(plain, m{"security": "none", "password": "wrong"}, 400, "refused the username or password")

	for _, auth := range []string{"PLAIN LOGIN", "LOGIN"} {
		safe := newPost(t, cert, auth)
		try(safe, nil, 400, "isn't trusted")
		if saw(safe, "AUTH") {
			t.Fatal("trusted a certificate nobody vouches for")
		}
		try(safe, m{"insecure": true}, 200, "")
		if !saw(safe, "tls AUTH") || saw(safe, "\nAUTH") {
			t.Fatalf("got %q", safe.seen)
		}
	}
	dead := newPost(t, nil, "")
	dead.port = 1
	try(dead, nil, 400, "Couldn't connect")
}

func TestMessageIsSafe(t *testing.T) {
	s, _, _ := start(t)
	b, err := s.compose("auth@example.com", "bob@example.com", message{subject: "Hi\r\nBcc: evil@example.com", lines: []string{"<script>x</script> é\r\n.\r\nQUIT"}, link: "https://x.example/#a", button: "Go"})
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(b), "\r\n\r\n")
	if strings.Contains(head, "\r\nBcc") {
		t.Fatalf("a name made a header:\n%s", head)
	}
	x := open(t, "", string(b))
	if strings.Contains(x.html, "<script>") || !strings.Contains(x.text, "é") {
		t.Fatalf("got %s", x.html)
	}
	if _, err := s.compose("auth@example.com", "a@b.c>\r\nRCPT TO:<x@y.z", message{}); err == nil {
		t.Fatal("sent to a bad address")
	}
}

func TestTexts(t *testing.T) {
	type call struct{ path, key, body string }
	got, status, answer := make(chan call, 20), 200, "{}"
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u, k, _ := r.BasicAuth()
		got <- call{r.URL.Path, r.Header.Get("X-Key") + u + k, string(b)}
		if status == 302 {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		io.WriteString(w, answer)
	}))
	defer service.Close()
	s, _, open := start(t)
	s.perSend = newLimiter(1000, time.Minute)
	ada := open()
	enrolled(t, s, ada)
	hook := m{"kind": "webhook", "url": service.URL + "/sms", "header": "X-Key", "secret": "k3y"}
	ada.do("PUT", "/api/settings/texts", hook, 200)
	if x := jsonOf(ada.do("GET", "/api/settings", nil, 200)); strings.Contains(x, "k3y") {
		t.Fatalf("gave the key away: %s", x)
	}
	delete(hook, "secret")
	ada.do("PUT", "/api/settings/texts", hook, 200)
	hook["url"] = "https://evil.example"
	ada.do("PUT", "/api/settings/texts", hook, 400)

	ada.do("PUT", "/api/account/contact/phone", m{"address": "555 0101"}, 400)
	ada.do("PUT", "/api/account/contact/phone", m{"address": "+1 (555) 010-1234"}, 200)
	c := <-got
	var body struct{ To, Message string }
	if err := json.Unmarshal([]byte(c.body), &body); err != nil || c.path != "/sms" || c.key != "k3y" || body.To != "+15550101234" {
		t.Fatalf("got %+v %v", c, err)
	}
	ada.do("POST", "/api/account/contact/phone/verify", m{"code": codeRE2.FindString(body.Message)}, 200)

	// A code by text finishes a password sign-in, and the app stays the other choice.
	ada.do("PUT", "/api/settings", m{"messageCodes": true}, 200)
	ada.do("PUT", "/api/account/contact/phone/codes", m{"on": true}, 200)
	d := open()
	if out := password(d, "ada", 200); len(out["methods"].([]any)) != 3 { // and backup codes
		t.Fatalf("got %v", out)
	}
	d.do("POST", "/api/login/code/send", m{"method": "phone"}, 200)
	json.Unmarshal([]byte((<-got).body), &body)
	if !strings.HasSuffix(body.Message, "@localhost #"+codeRE2.FindString(body.Message)) {
		t.Fatalf("got %q", body.Message)
	}
	d.do("POST", "/api/login/code", m{"code": codeRE2.FindString(body.Message), "method": "phone"}, 200)

	status = 302 // the key must not follow it anywhere
	ada.do("POST", "/api/settings/texts/test", m{"to": "+15550101234"}, 400)
	<-got
	if len(got) != 0 {
		t.Fatal("followed a redirect")
	}
	status, answer = 400, `{"message":"bad number"}`
	if out := ada.do("POST", "/api/settings/texts/test", m{"to": "+15550101234"}, 400); !strings.Contains(out["error"].(string), "bad number") {
		t.Fatalf("got %v", out)
	}
	<-got

	status, answer = 201, "{}"
	defer func(was string) { twilio = was }(twilio)
	twilio = service.URL
	tw := m{"kind": "twilio", "sid": "AC0123456789", "from": "+1 555 010 9999", "secret": "t0ken"}
	ada.do("PUT", "/api/settings/texts", tw, 200)
	ada.do("POST", "/api/settings/texts/test", m{"to": "+15550101234"}, 200)
	if c := <-got; c.path != "/2010-04-01/Accounts/AC0123456789/Messages.json" || c.key != "AC0123456789t0ken" || !strings.Contains(c.body, "From=%2B15550109999") {
		t.Fatalf("got %+v", c)
	}
	delete(tw, "secret")
	tw["sid"] = "AC9999999999"
	ada.do("PUT", "/api/settings/texts", tw, 400)
}

func TestContactClaims(t *testing.T) {
	r, open := newRig(t)
	r.conf.Scopes = append(r.conf.Scopes, "email", "phone")
	bob := open()
	joined(r.client, bob, "bob", nil)
	bob.CheckRedirect = r.CheckRedirect
	r.do("PUT", "/api/apps/1/access", m{"groups": []int{1}, "people": []int{}}, 200)
	claims := func() m {
		t.Helper()
		tok, err := r.conf.Exchange(r.ctx, r.visit(bob, r.conf.AuthCodeURL("s")).Query().Get("code"))
		if err != nil {
			t.Fatal(err)
		}
		info, err := r.provider.UserInfo(r.ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			t.Fatal(err)
		}
		got := m{}
		if err := info.Claims(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if c := claims(); c["email"] != nil || c["nickname"] != nil || c["phone_number"] != nil || c["name"] != "bob" {
		t.Fatalf("got %v", c)
	}
	// What someone types about themselves isn't passed on: apps match accounts by it.
	bob.do("PUT", "/api/account", m{"first": "Bob", "last": "Stone", "nickname": "Bobby"}, 200)
	bob.do("PUT", "/api/account/contact/email", m{"address": "boss@example.com"}, 200)
	if c := claims(); c["email"] != nil || c["nickname"] != "Bobby" || c["name"] != "Bob Stone" || c["given_name"] != "Bob" || c["family_name"] != "Stone" {
		t.Fatalf("got %v", c)
	}
	r.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member", "email": "bob@example.com", "phone": "+15550101234"}, 200)
	if c := claims(); c["email"] != "bob@example.com" || c["email_verified"] != false || c["phone_number_verified"] != false {
		t.Fatalf("got %v", c)
	}
	r.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member"}, 200) // leaves them alone
	if err := r.s.db.SetContact(2, store.Email, "bob@example.com", store.Verified); err != nil {
		t.Fatal(err)
	}
	if c := claims(); c["email_verified"] != true {
		t.Fatalf("got %v", c)
	}
}
