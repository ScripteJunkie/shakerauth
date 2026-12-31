package server

import (
	"bytes"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"shakerauth/internal/store"
	"shakerauth/web"
)

// What the sign-in page may still know: nothing after signing out, and only a name and a built-in look after a session expired.
func TestLeaving(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(Config{URL: "http://localhost:8080", DataDir: dir}, db, web.Static)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", filepath.Join(dir, "shakerauth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	open := func() *client { return newClient(t, ts.URL) }
	exec := func(q string) {
		t.Helper()
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	c := open()
	c.do("POST", "/api/setup", m{"code": s.SetupCode(), "username": "ada", "first": "Ada"}, 200)
	c.do("PUT", "/api/account/password", m{"password": pw}, 200)
	look := func(wall string) m {
		return m{"wallpaper": wall, "dim": 0.3, "size": 80, "view": "cards", "theme": "dark", "rev": 7, "newTab": true, "clock": m{"color": "#ffe08a"}}
	}
	c.do("PUT", "/api/prefs", look("nope"), 400)
	c.do("PUT", "/api/prefs", look("aurora"), 200)
	res, err := c.Post(ts.URL+"/api/wallpaper", "image/jpeg", bytes.NewReader([]byte("\xff\xd8\xff\xe0 photo")))
	if err != nil || res.StatusCode != 200 {
		t.Fatal(res, err)
	}
	image := func(want int) {
		t.Helper()
		r, err := c.Get(ts.URL + "/api/wallpaper")
		if err != nil {
			t.Fatal(err)
		}
		if r.StatusCode != want || r.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("wallpaper: %d %q", r.StatusCode, r.Header.Get("Cache-Control"))
		}
	}
	renew := func(c *client) m {
		t.Helper()
		st := c.do("GET", "/api/state", nil, 200)
		if st["user"] != nil {
			t.Fatal("still signed in")
		}
		r, _ := st["renew"].(m)
		return r
	}
	image(200)

	exec(`UPDATE sessions SET last_seen=last_seen-8*86400`)
	image(401)
	c.do("GET", "/api/apps", nil, 401)
	r := renew(c)
	p, _ := r["prefs"].(m)
	if r["username"] != "ada" || p["wallpaper"] != "aurora" || p["theme"] != "dark" || len(p) != 4 {
		t.Fatalf("expired: %v", r)
	}
	if err := db.Tidy(); err != nil { // keeps it
		t.Fatal(err)
	}
	if renew(c) == nil {
		t.Error("tidied too soon")
	}
	if renew(open()) != nil {
		t.Error("another browser was told who it was")
	}
	// Signing in again replaces it. Their own image is never offered.
	password(c, "ada", 200)
	c.do("PUT", "/api/prefs", look("own"), 200)
	exec(`UPDATE sessions SET last_seen=last_seen-8*86400`)
	if p := renew(c)["prefs"].(m); len(p) != 1 || p["theme"] != "dark" {
		t.Errorf("own image: %v", p)
	}
	// Choosing another account ends even an expired session.
	c.do("POST", "/api/logout", nil, 200)
	if renew(c) != nil {
		t.Error("remembered after choosing another account")
	}

	// Each of these ends the session for good, even for a browser that keeps its cookie.
	for name, end := range map[string]func(){
		"signed out": func() {
			req, _ := http.NewRequest("POST", ts.URL+"/api/logout", nil)
			for _, k := range c.Jar.Cookies(req.URL) {
				req.AddCookie(k)
			}
			if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 || res.Header.Get("Clear-Site-Data") == "" {
				t.Fatal(res, err)
			}
		},
		"ended elsewhere": func() { d := open(); password(d, "ada", 200); d.do("DELETE", "/api/account/sessions", nil, 200) },
		"password changed": func() {
			d := open()
			password(d, "ada", 200)
			d.do("PUT", "/api/account/password", m{"password": pw}, 200)
		},
		"disabled": func() { exec(`UPDATE users SET disabled=1`) },
		"too old":  func() { exec(`UPDATE sessions SET last_seen=last_seen-40*86400`) },
	} {
		exec(`UPDATE users SET disabled=0`)
		password(c, "ada", 200)
		end()
		if r := renew(c); r != nil {
			t.Errorf("%s: %v", name, r)
		}
		exec(`UPDATE sessions SET last_seen=last_seen-8*86400`)
		if r := renew(c); r != nil {
			t.Errorf("%s, later: %v", name, r)
		}
	}
}
