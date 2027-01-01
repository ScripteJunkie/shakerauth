package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"golang.org/x/oauth2"
	"shakerauth/internal/store"
)

// list is do for replies that are lists.
func (c *client) list(path string) (out []map[string]any) {
	c.t.Helper()
	res, err := c.Get(c.base + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		c.t.Fatalf("GET %s: %d %v", path, res.StatusCode, err)
	}
	return
}

func (c *client) sees() string {
	c.t.Helper()
	var names []string
	for _, a := range c.list("/api/apps") {
		if a["people"] != nil || a["groups"] != nil {
			c.t.Errorf("the launcher says who has access: %v", a)
		}
		names = append(names, a["name"].(string))
	}
	return strings.Join(names, " ")
}

func addApp(c *client, name string, groups, people []int) string {
	c.t.Helper()
	a := c.do("POST", "/api/apps", m{"name": name, "url": "https://x.example", "icon": "gitea", "groups": groups, "people": people}, 200)
	return fmt.Sprintf("/api/apps/%v", a["id"])
}

// People: 1 ada (admin), 2 bob (member). Groups: 1 everyone, 2 admins, 3 family.
func TestAccess(t *testing.T) {
	r, open := newRig(t)
	ada, bob := r.client, open()
	joined(ada, bob, "bob", nil)
	bob.CheckRedirect = r.CheckRedirect
	g := ada.do("POST", "/api/groups", m{"name": "Family", "description": "Home"}, 200)
	if g["key"] != "family" || g["id"] != 3.0 {
		t.Fatalf("group: %v", g)
	}
	access := func(groups, people []int) {
		t.Helper()
		ada.do("PUT", "/api/apps/1/access", m{"groups": groups, "people": people}, 200)
	}
	none := []int{}
	authorize := func(c *client) string { return r.visit(c, r.conf.AuthCodeURL("s")).String() }

	access(none, none) // nobody by default, not even an admin
	if ada.sees()+bob.sees() != "" || !strings.HasSuffix(authorize(ada), "/problem#access") {
		t.Fatal("an unassigned app could be opened")
	}
	if l := r.visit(bob, r.conf.AuthCodeURL("s", oauth2.SetAuthURLParam("prompt", "none"))); l.Query().Get("error") != "access_denied" {
		t.Fatalf("quiet request got %s", l)
	}
	for _, x := range []struct {
		name           string
		groups, people []int
		ada, bob       bool
	}{
		{"everyone", []int{1}, none, true, true},
		{"admins", []int{2}, none, true, false},
		{"direct", none, []int{2, 2, 99}, false, true}, // repeats and strangers are ignored
		{"empty group", []int{3, 99}, none, false, false},
	} {
		access(x.groups, x.people)
		for c, want := range map[*client]bool{ada: x.ada, bob: x.bob} {
			if got := c.sees() != ""; got != want {
				t.Errorf("%s: listed %v, want %v", x.name, got, want)
			}
			if got := strings.Contains(authorize(c), "code="); got != want {
				t.Errorf("%s: signed in %v, want %v", x.name, got, want)
			}
		}
	}
	ada.do("PUT", "/api/people/2/groups", m{"groups": []int{1, 2, 3}}, 200) // built-in ones are ignored
	if bob.sees() != "Proxmox VE" {
		t.Fatal("joining the group didn't give the app")
	}
	code := r.visit(bob, r.conf.AuthCodeURL("s")).Query().Get("code")
	ada.do("PUT", "/api/groups/3/people", m{"people": none}, 200)
	if _, err := r.conf.Exchange(r.ctx, code); err == nil || bob.sees() != "" {
		t.Fatal("still had access after leaving the group")
	}
	// From the other sides.
	ada.do("PUT", "/api/people/2/apps", m{"apps": []int{1}}, 200)
	if bob.sees() == "" {
		t.Fatal("assigning from the person did nothing")
	}
	ada.do("PUT", "/api/people/2/apps", m{"apps": none}, 200)
	ada.do("PUT", "/api/groups/1/apps", m{"apps": []int{1}}, 200)
	if bob.sees() == "" {
		t.Fatal("assigning from the group did nothing")
	}
	// Changing details leaves assignments alone, and the manager's list shows them.
	ada.do("PUT", "/api/apps/1", m{"name": "PVE", "url": app, "icon": "proxmox"}, 200)
	a := ada.list("/api/admin/apps")[0]
	if fmt.Sprint(a["groups"], a["people"]) != "[1 3] []" {
		t.Fatalf("assignments: %v", a)
	}
	ada.do("PUT", "/api/apps/1/access", m{"groups": none}, 400) // half a request must not clear the other half
	// Deleting a group takes its access with it.
	access([]int{3}, none)
	ada.do("PUT", "/api/groups/3/people", m{"people": []int{2}}, 200)
	ada.do("DELETE", "/api/groups/3", nil, 200)
	if bob.sees() != "" {
		t.Fatal("a deleted group still gave access")
	}
}

func TestGroupNames(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	add := func(name string, want int) any {
		t.Helper()
		return ada.do("POST", "/api/groups", m{"name": name}, want)["key"]
	}
	for _, n := range []string{"Admins", " admins! ", "EVERYONE", "every-one", ""} {
		want := 400
		if n == "every-one" {
			want = 200
		}
		add(n, want)
	}
	if k := add("Home Lab", 200); k != "home-lab" {
		t.Fatalf("key %v", k)
	}
	add("home lab", 409)
	id := ada.list("/api/groups")[3]["id"]
	path := fmt.Sprintf("/api/groups/%v", id)
	ada.do("PUT", path, m{"name": "-Admins-"}, 400)
	ada.do("PUT", path, m{"name": "Servers"}, 200)
	if k := add("Home Lab", 200); k != "home-lab-2" { // the renamed group keeps its key
		t.Fatalf("key %v", k)
	}
	if a, b := add("家族", 200), add("友達", 200); a != "group" || b != "group-2" {
		t.Fatalf("keys %v %v", a, b)
	}
	for _, b := range []string{"1", "2"} {
		ada.do("PUT", "/api/groups/"+b, m{"name": "x"}, 400)
		ada.do("PUT", "/api/groups/"+b+"/people", m{"people": []int{1}}, 400)
		ada.do("DELETE", "/api/groups/"+b, nil, 400)
	}
	l := ada.list("/api/groups")
	if l[0]["key"] != "everyone" || l[1]["key"] != "admins" || fmt.Sprint(l[0]["people"], l[1]["people"]) != "[1] [1]" {
		t.Fatalf("built-in groups: %v", l[:2])
	}
}

func TestGroupClaims(t *testing.T) {
	r, open := newRig(t)
	bob := open()
	r.do("POST", "/api/groups", m{"name": "Media"}, 200)
	r.do("POST", "/api/groups", m{"name": "Lab"}, 200)
	joined(r.client, bob, "bob", m{"groups": []int{3, 4}})
	bob.CheckRedirect = r.CheckRedirect
	r.do("PUT", "/api/groups/3/people", m{"people": []int{1, 2}}, 200)
	r.do("PUT", "/api/apps/1/access", m{"groups": []int{1}, "people": []int{}}, 200)
	for c, want := range map[*client]string{r.client: "[admins media]", bob: "[lab media]"} {
		tok, err := r.conf.Exchange(r.ctx, r.visit(c, r.conf.AuthCodeURL("s")).Query().Get("code"))
		if err != nil {
			t.Fatal(err)
		}
		info, err := r.provider.UserInfo(r.ctx, oauth2.StaticTokenSource(tok))
		if err != nil {
			t.Fatal(err)
		}
		var got struct{ Groups []string }
		if err := info.Claims(&got); err != nil || fmt.Sprint(got.Groups) != want {
			t.Errorf("groups %v, want %s (%v)", got.Groups, want, err)
		}
	}
}

func TestRoles(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	c := map[string]*client{"admin": ada, "signed out": open()}
	for _, role := range []string{"apps", "people", "member"} { // ids 2, 3, 4
		c[role] = open()
		joined(ada, c[role], role+"er", m{"role": role})
	}
	joined(ada, open(), "zed", nil) // 5, only ever acted on
	ada.do("POST", "/api/groups", m{"name": "Family"}, 200)
	appPath := addApp(ada, "X", nil, nil)
	ada.do("POST", appPath+"/sso", m{"type": "oidc", "redirects": []string{app}}, 200)

	const a, p, x, any = "admin apps", "admin people", "admin", "admin apps people"
	for _, e := range []struct{ how, path, who string }{
		{"GET", "/api/admin/apps", any}, {"GET", "/api/people", any}, {"GET", "/api/groups", any},
		{"POST", "/api/apps", a}, {"PUT", appPath, a}, {"PUT", appPath + "/access", a}, {"POST", "/api/images", any + " member"}, {"POST", "/api/site-icon", any + " member"},
		{"POST", "/api/account/apps", any + " member"}, {"PUT", "/api/account/apps/999", any + " member"}, {"DELETE", "/api/account/apps/999", any + " member"},
		{"GET", appPath + "/sso", a}, {"POST", appPath + "/sso", a}, {"PUT", appPath + "/sso", a}, {"POST", appPath + "/sso/secret", a},
		{"PUT", "/api/people/5/apps", a}, {"PUT", "/api/groups/3/apps", a},
		{"POST", "/api/people", p}, {"PUT", "/api/people/5", p}, {"PUT", "/api/people/5/groups", p}, {"POST", "/api/people/5/link", p}, {"POST", "/api/people/5/signout", p}, {"POST", "/api/people/5/send", p},
		{"POST", "/api/groups", p}, {"PUT", "/api/groups/3", p}, {"PUT", "/api/groups/3/people", p},
		{"GET", "/api/settings", x}, {"PUT", "/api/settings", x}, {"GET", "/api/events", x},
		{"PUT", "/api/settings/mail", x}, {"POST", "/api/settings/mail/test", x}, {"DELETE", "/api/settings/mail", x},
		{"PUT", "/api/settings/texts", x}, {"POST", "/api/settings/texts/test", x}, {"DELETE", "/api/settings/texts", x},
		{"PUT", "/api/account/contact/email", any + " member"}, {"POST", "/api/account/contact/email/verify", any + " member"},
		{"PUT", "/api/account/contact/phone/codes", any + " member"}, {"DELETE", "/api/account/contact/phone", any + " member"},
		{"DELETE", appPath + "/sso", a}, {"DELETE", appPath, a}, {"DELETE", "/api/groups/3", p}, {"DELETE", "/api/people/5", p},
	} {
		// Refused roles go first, so the deletions at the end still have something to refuse.
		for _, role := range []string{"signed out", "member", "people", "apps", "admin"} {
			allowed := slices.Contains(strings.Fields(e.who), role)
			res := request(c[role], e.how, e.path)
			switch {
			case role == "signed out" && res != 401, role != "signed out" && !allowed && res != 403, allowed && (res == 401 || res == 403):
				t.Errorf("%s: %s %s got %d", role, e.how, e.path, res)
			}
		}
	}

	can := c["people"].do("GET", "/api/state", nil, 200)
	if got := fmt.Sprint(can["user"].(m)["role"], can["user"].(m)["can"]); got != "peoplemap[apps:false people:true settings:false]" {
		t.Fatalf("state: %s", got)
	}
	// Losing a role works at once, in sessions that are already open.
	ada.do("PUT", "/api/people/2", m{"first": "x", "role": "member"}, 200)
	if n := request(c["apps"], "GET", "/api/admin/apps"); n != 403 {
		t.Fatalf("a former app manager got %d", n)
	}
	ada.do("PUT", "/api/people/3", m{"first": "x", "role": "boss"}, 400)
}

func request(c *client, how, path string) int {
	r, _ := http.NewRequest(how, c.base+path, strings.NewReader("{}"))
	res, err := c.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// People: 1 ada (admin), 2 pam (people), 3 bob (member), 4 max (apps). Group 3 is family, with pam and bob.
func TestPeopleManagerLimits(t *testing.T) {
	s, _, open := start(t)
	ada, pam, bob := open(), open(), open()
	enrolled(t, s, ada)
	joined(ada, pam, "pam", m{"role": "people"})
	joined(ada, bob, "bob", nil)
	joined(ada, open(), "max", m{"role": "apps"})
	ada.do("POST", "/api/groups", m{"name": "Family"}, 200)
	ada.do("PUT", "/api/groups/3/people", m{"people": []int{2, 3}}, 200)

	for _, id := range []string{"1", "2", "4"} { // the admin, herself, and another manager
		p := "/api/people/" + id
		pam.do("PUT", p, m{"first": "x", "role": "member"}, 403)
		pam.do("PUT", p, m{"first": "x", "role": "member", "disabled": true}, 403)
		pam.do("PUT", p+"/groups", m{"groups": []int{3}}, 403)
		pam.do("PUT", p+"/apps", m{"apps": []int{1}}, 403)
		pam.do("POST", p+"/link", nil, 403)
		pam.do("POST", p+"/signout", nil, 403)
		pam.do("DELETE", p, nil, 403)
	}
	for _, role := range []string{"admin", "apps", "people"} {
		pam.do("PUT", "/api/people/3", m{"first": "Bob", "role": role}, 403)
		pam.do("POST", "/api/people", m{"first": "x", "username": "x", "role": role}, 403)
	}
	for _, l := range [][]int{{3}, {2, 3, 4}, {1, 2, 3}, {}} { // removes herself, or adds or removes someone with a role
		pam.do("PUT", "/api/groups/3/people", m{"people": l}, 403)
	}
	pam.do("DELETE", "/api/groups/3", nil, 403) // she is in it
	pam.do("PUT", "/api/groups/3/people", m{"people": []int{2}}, 200)
	pam.do("PUT", "/api/groups/3/people", m{"people": []int{2, 3}}, 200)
	pam.do("PUT", "/api/people/3", m{"first": "Bob", "role": "member"}, 200)
	pam.do("PUT", "/api/people/3/groups", m{"groups": []int{}}, 200)

	// A link she made for a member stops working once that member gets a role.
	link := pam.do("POST", "/api/people/3/link", nil, 200)["link"].(string)
	ada.do("PUT", "/api/people/3", m{"first": "Bob", "role": "admin"}, 200)
	open().do("POST", "/api/recover", m{"token": link[strings.Index(link, "#")+1:]}, 400)
	pam.do("DELETE", "/api/people/3", nil, 403)
}

func TestOldSessionsConfirmBeforeChangingAccess(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Server{db: db}
	id, err := db.CreateFirstAdmin("ada", store.FullName{First: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetPassword(id, "x"); err != nil {
		t.Fatal(err)
	}
	token, err := db.NewSession(id, "", "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", dir+"/shakerauth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err := raw.Exec(`UPDATE sessions SET created=created-3600`); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("PUT", "/", nil)
	r.AddCookie(&http.Cookie{Name: s.cookie(), Value: token})
	ran := false
	h := func(*visit) (any, error) { ran = true; return nil, nil }
	if _, err := s.canNow(manage, h)(r, httptest.NewRecorder()); ran || !err.(problem).reauth {
		t.Fatalf("an old session was accepted: %v", err)
	}
	if _, err := s.can(manage, h)(r, httptest.NewRecorder()); !ran || err != nil {
		t.Fatalf("reading should still work: %v", err)
	}
}

// Someone who can't open an app learns nothing about it from widgets, and one they lose goes from their launcher.
func TestWidgetsFollowAccess(t *testing.T) {
	asked := atomic.Int32{}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Write([]byte(`{"count":3}`))
	}))
	defer fake.Close()
	s, _, open := start(t)
	ada, bob, mel := open(), open(), open()
	enrolled(t, s, ada)
	joined(ada, bob, "bob", nil)
	joined(ada, mel, "mel", m{"role": "apps"})
	ada.do("POST", "/api/apps", m{"name": "Lab", "url": fake.URL, "icon": "gitea", "groups": []int{2}, "people": []int{}}, 200)
	ada.do("PUT", "/api/apps/1/connection", m{"kind": "custom", "address": fake.URL}, 200)
	ada.do("PUT", "/api/apps/1/fields", m{"fields": []m{{"id": "n", "name": "Count", "path": "/x", "pick": "count"}}}, 200)

	place := []m{{"folder": "", "apps": []int{}, "widget": m{"kind": "app", "size": "small", "app": 1}},
		{"folder": "", "apps": []int{}, "widget": m{"kind": "status", "size": "small"}}, {"folder": "", "apps": []int{}, "widget": m{"kind": "calendar", "size": "small"}}}
	shown := func(c *client) (l []string) {
		c.do("PUT", "/api/layout", m{"layout": place}, 200)
		for _, p := range c.do("GET", "/api/state", nil, 200)["user"].(m)["layout"].([]any) {
			l = append(l, p.(m)["widget"].(m)["kind"].(string))
		}
		return
	}
	is := func(who string, c *client, want string) {
		t.Helper()
		if got := strings.Join(shown(c), " "); got != want {
			t.Errorf("%s has %q, want %q", who, got, want)
		}
	}
	bob.do("GET", "/api/apps/1/stats", nil, 404)
	bob.do("GET", "/api/status", nil, 403)
	mel.do("GET", "/api/apps/1/stats", nil, 404)
	if got := mel.do("GET", "/api/status", nil, 200); len(got) != 0 {
		t.Errorf("an app manager sees %v", got)
	}
	is("a member", bob, "calendar")
	is("an app manager", mel, "status calendar")
	is("an admin", ada, "app status calendar")

	ada.do("PUT", "/api/apps/1/access", m{"groups": []int{1}, "people": []int{}}, 200)
	bob.do("GET", "/api/apps/1/stats", nil, 200)
	bob.do("GET", "/api/status", nil, 403)
	is("a member with access", bob, "app calendar")

	// However many people look, an app is only asked once a minute.
	asked.Store(0)
	var all sync.WaitGroup
	for range 40 {
		all.Go(func() { ada.do("GET", "/api/status", nil, 200); mel.do("GET", "/api/status", nil, 200) })
	}
	all.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
	ada.do("PUT", "/api/apps/1/access", m{"groups": []int{}, "people": []int{}}, 200)
	is("a member who lost access", bob, "calendar")
}
