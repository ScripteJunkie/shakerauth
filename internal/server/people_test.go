package server

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"shakerauth/internal/store"
)

// joined adds someone and has them follow the link and set a password.
func joined(admin, c *client, name string, extra m) {
	c.t.Helper()
	body := m{"first": name, "username": name, "role": "member"}
	for k, v := range extra {
		body[k] = v
	}
	link := admin.do("POST", "/api/people", body, 200)["link"].(string)
	c.do("POST", "/api/recover", m{"token": link[strings.Index(link, "#")+1:]}, 200)
	c.do("PUT", "/api/account/password", m{"password": pw}, 200)
}

func TestPeople(t *testing.T) {
	s, db, open := start(t)
	ada, bob := open(), open()
	enrolled(t, s, ada)
	joined(ada, bob, "bob", nil)
	bob.do("GET", "/api/apps", nil, 200)
	for _, x := range []struct{ how, path string }{{"GET", "/api/people"}, {"POST", "/api/people"}, {"PUT", "/api/people/1"}, {"DELETE", "/api/people/1"}, {"POST", "/api/people/1/link"}, {"PUT", "/api/settings"}, {"POST", "/api/apps"}} {
		bob.do(x.how, x.path, m{}, 403)
	}
	ada.do("POST", "/api/people", m{"first": "Other", "username": "BOB", "role": "member"}, 409)
	ada.do("PUT", "/api/people/1", m{"first": "Ada", "role": "member"}, 400)
	ada.do("PUT", "/api/people/1", m{"first": "Ada", "role": "admin", "disabled": true}, 400)
	ada.do("DELETE", "/api/people/1", nil, 400)

	// Turning an account off works at once, everywhere, and cancels links.
	link := ada.do("POST", "/api/people/2/link", nil, 200)["link"].(string)
	ada.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member", "disabled": true}, 200)
	bob.do("GET", "/api/apps", nil, 401)
	password(bob, "bob", 403)
	bob.do("POST", "/api/recover", m{"token": link[strings.Index(link, "#")+1:]}, 400)
	ada.do("POST", "/api/people/2/link", nil, 409)
	ada.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member"}, 200)
	password(bob, "bob", 200)
	ada.do("POST", "/api/people/2/signout", nil, 200)
	bob.do("GET", "/api/apps", nil, 401)

	// The store itself refuses to lose the last admin.
	if _, err := db.SavePerson(1, store.FullName{First: "Ada"}, store.Member, false, false, true); err != store.ErrLastAdmin {
		t.Fatalf("lost the last admin: %v", err)
	}
	if err := db.RemovePerson(1); err != store.ErrLastAdmin {
		t.Fatalf("deleted the last admin: %v", err)
	}
	ada.do("DELETE", "/api/people/2", nil, 200)
	password(bob, "bob", 401)
}

func TestCodesAreOptionalUntilRequired(t *testing.T) {
	s, _, open := start(t)
	ada, bob := open(), open()
	enrolled(t, s, ada)
	joined(ada, bob, "bob", nil)
	if out := password(bob, "bob", 200); out["code"] == true {
		t.Fatal("asked for a code that was never set up")
	}
	for _, on := range []func(bool){
		func(b bool) {
			ada.do("PUT", "/api/people/2", m{"first": "Bob", "role": "member", "requireCode": b}, 200)
		},
		func(b bool) { ada.do("PUT", "/api/settings", m{"requireCode": b}, 200) },
	} {
		on(true)
		bob.do("GET", "/api/apps", nil, 403) // even in a session that was already open
		secret := addCode(t, bob)
		bob.do("GET", "/api/apps", nil, 200)
		bob.do("DELETE", "/api/account/code", nil, 400)
		if password(open(), "bob", 200)["code"] != true || secret == "" {
			t.Fatal("no second step")
		}
		on(false)
		bob.do("DELETE", "/api/account/code", nil, 200)
	}
	// A new password keeps the code and signs out other devices.
	addCode(t, bob)
	ada.do("PUT", "/api/account/password", m{"password": pw + "!"}, 200)
	if got := ada.do("GET", "/api/account", nil, 200); got["code"] != true {
		t.Fatalf("changing the password lost the code: %v", got)
	}
}

func TestPasswordChangeEndsHalfFinishedSignIn(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	secret := enrolled(t, s, ada)
	thief := open()
	password(thief, "ada", 200)
	ada.do("PUT", "/api/account/password", m{"password": pw + "!"}, 200)
	thief.do("POST", "/api/login/code", m{"code": code(t, secret, time.Now())}, 400)
}

func TestRequiredCodeBlocksApps(t *testing.T) {
	r, open := newRig(t)
	r.do("PUT", "/api/apps/1/access", m{"groups": []int{1}, "people": []int{}}, 200)
	bob := open()
	joined(r.client, bob, "bob", m{"requireCode": true})
	bob.CheckRedirect = r.CheckRedirect
	if l := r.visit(bob, r.conf.AuthCodeURL("s")); l.Path != "/signin" {
		t.Fatalf("reached the app without the required code: %s", l)
	}
	addCode(t, bob)
	if l := r.visit(bob, r.conf.AuthCodeURL("s")); l.Query().Get("code") == "" {
		t.Fatalf("still blocked: %s", l)
	}
}

func TestAppImages(t *testing.T) {
	s, db, open := start(t)
	c := open()
	enrolled(t, s, c)
	send := func(b []byte) (int, string) {
		res, err := c.Post(c.base+"/api/images", "image/png", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(res.Body)
		return res.StatusCode, buf.String()
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 100<<10)...)
	if n, _ := send([]byte("<svg xmlns='http://www.w3.org/2000/svg'><script>1</script></svg>")); n != 400 {
		t.Fatalf("SVG accepted: %d", n)
	}
	if n, _ := send(append(png, make([]byte, 2<<20)...)); n != 400 {
		t.Fatalf("huge image accepted: %d", n)
	}
	n, body := send(png)
	if n != 200 {
		t.Fatalf("image refused: %d %s", n, body)
	}
	icon := strings.Split(body, `"`)[3]
	c.do("POST", "/api/apps", m{"name": "x", "url": "https://x.example", "icon": "image:" + strings.Repeat("0", 32)}, 400)
	c.do("POST", "/api/apps", m{"name": "x", "url": "https://x.example", "icon": icon}, 200)
	if err := db.Tidy(); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(c.base + "/api/images/" + strings.TrimPrefix(icon, "image:"))
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("image not served: %v %v", res, err)
	}
	res.Body.Close()
}
