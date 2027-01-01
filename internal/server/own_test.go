package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shakerauth/internal/store"
)

func listOf(t *testing.T, c *client, path string) (out []m) {
	t.Helper()
	res, err := c.Get(c.base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return
}

// A link someone adds is theirs alone: other people can't see, change, assign or arrange it, and that includes admins.
func TestOwnLinks(t *testing.T) {
	s, db, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	bea, cal, beaID := open(), open(), int64(2)
	joined(ada, bea, "bea", nil)
	joined(ada, cal, "cal", nil)

	link := m{"name": "News", "url": "https://news.example.com", "icon": "glyph:app-window", "color": "#3366ff", "category": ""}
	made := bea.do("POST", "/api/account/apps", link, 200)
	id := int64(made["id"].(float64))
	at := fmt.Sprintf("/%d", id)
	if made["own"] != true || len(listOf(t, bea, "/api/apps")) != 1 {
		t.Fatalf("got %v", made)
	}
	for _, c := range []*client{ada, cal} {
		if l := listOf(t, c, "/api/apps"); len(l) != 0 {
			t.Fatalf("someone else sees %v", l)
		}
		c.do("PUT", "/api/account/apps"+at, link, 404)
		c.do("DELETE", "/api/account/apps"+at, nil, 404)
	}
	if l := listOf(t, ada, "/api/admin/apps"); len(l) != 0 {
		t.Fatalf("an admin sees %v", l)
	}
	ada.do("PUT", "/api/apps"+at, link, 404)
	ada.do("DELETE", "/api/apps"+at, nil, 404)
	ada.do("PUT", "/api/apps"+at+"/access", m{"groups": []int{1}, "people": []int{}}, 404)
	ada.do("GET", "/api/apps"+at+"/sso", nil, 404)
	ada.do("POST", "/api/apps"+at+"/sso", m{"redirects": []string{"https://news.example.com/cb"}}, 404)
	ada.do("PUT", "/api/groups/1/apps", m{"apps": []int64{id}}, 200)
	if l := listOf(t, cal, "/api/apps"); len(l) != 0 {
		t.Fatalf("assigned to everyone: %v", l)
	}

	// Only its owner can place it.
	place := m{"layout": []m{{"folder": "", "apps": []int64{id}}}}
	for c, want := range map[*client]int{bea: 1, cal: 0} {
		c.do("PUT", "/api/layout", place, 200)
		me := c.do("GET", "/api/state", nil, 200)["user"].(m)
		if l := me["layout"].([]any); len(l) != want {
			t.Fatalf("got %v, want %d", l, want)
		}
	}

	link["name"] = "Papers"
	if got := bea.do("PUT", "/api/account/apps"+at, link, 200); got["name"] != "Papers" {
		t.Fatal(got)
	}
	link["url"] = "javascript:alert(1)"
	bea.do("POST", "/api/account/apps", link, 400)
	open().do("POST", "/api/account/apps", link, 401)

	// It goes when they do.
	if err := db.RemovePerson(beaID); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.CanOpen(&store.User{ID: beaID}, id); err != nil || ok {
		t.Fatal("still there", err)
	}
}

// Someone who doesn't manage apps can't use this server to reach its own network.
func TestOwnLinksStayOutside(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	asked := 0
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		http.NotFound(w, r)
	}))
	defer site.Close()
	bea := open()
	joined(ada, bea, "bea", nil)
	bea.do("POST", "/api/account/apps", m{"name": "In", "url": site.URL, "icon": "glyph:app-window", "color": "#3366ff", "category": ""}, 200)
	bea.do("POST", "/api/site-icon", m{"url": site.URL}, 400)
	ada.do("POST", "/api/account/apps", m{"name": "In", "url": site.URL, "icon": "glyph:app-window", "color": "#3366ff", "category": ""}, 200)
	if got := ada.do("GET", "/api/status", nil, 200); asked != 0 || len(got) != 0 {
		t.Fatalf("asked %d times: %v", asked, got)
	}
	ada.do("POST", "/api/site-icon", m{"url": site.URL}, 400)
	if asked == 0 {
		t.Fatal("an admin should reach it")
	}
	s.perIcon = newLimiter(1, time.Hour)
	bea.do("POST", "/api/site-icon", m{"url": site.URL}, 400)
	bea.do("POST", "/api/site-icon", m{"url": site.URL}, 429)
}
