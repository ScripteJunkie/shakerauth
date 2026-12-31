package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"shakerauth/internal/store"
	"shakerauth/web"
)

type client struct {
	t *testing.T
	*http.Client
	base string
}

func start(t *testing.T) (*Server, *store.Store, func() *client) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := New(Config{URL: "http://localhost:8080", DataDir: dir}, db, web.Static)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, db, func() *client { return newClient(t, ts.URL) }
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t, &http.Client{Jar: jar}, base}
}

func (c *client) do(method, path string, body any, want int) map[string]any {
	c.t.Helper()
	b, _ := json.Marshal(body)
	r, _ := http.NewRequest(method, c.base+path, bytes.NewReader(b))
	res, err := c.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var out any
	json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != want {
		c.t.Fatalf("%s %s: got %d, want %d: %v", method, path, res.StatusCode, want, out)
	}
	m, _ := out.(map[string]any)
	return m
}

type m = map[string]any

func code(t *testing.T, secret string, at time.Time) string {
	c, err := totp.GenerateCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const pw = "correct horse battery"

func enrolled(t *testing.T, s *Server, c *client) (secret string) {
	c.do("POST", "/api/setup", m{"code": s.SetupCode(), "username": "ada", "first": "Ada"}, 200)
	c.do("PUT", "/api/account/password", m{"password": pw}, 200)
	return addCode(t, c)
}

func addCode(t *testing.T, c *client) (secret string) {
	secret = c.do("POST", "/api/account/code/begin", nil, 200)["secret"].(string)
	c.do("POST", "/api/account/code/finish", m{"code": "000000"}, 400)
	c.do("POST", "/api/account/code/finish", m{"code": code(t, secret, time.Now().Add(-30*time.Second))}, 200)
	return
}

func password(c *client, name string, want int) map[string]any {
	c.t.Helper()
	return c.do("POST", "/api/login/password", m{"username": name, "password": pw}, want)
}

func TestSetup(t *testing.T) {
	s, _, open := start(t)
	c := open()
	c.do("POST", "/api/setup", m{"code": "WRONG", "username": "ada", "first": "Ada"}, 400)
	c.do("POST", "/api/setup", m{"code": s.SetupCode(), "username": "ada", "first": "Ada"}, 200)
	c.do("GET", "/api/apps", nil, 403) // no way to sign in yet, so nothing else works

	// An abandoned setup can be started again, which ends the first attempt.
	d := open()
	enrolled(t, s, d)
	c.do("GET", "/api/account", nil, 401)
	d.do("GET", "/api/apps", nil, 200)
	open().do("POST", "/api/setup", m{"code": s.SetupCode(), "username": "eve", "first": "Eve"}, 400)
}

func TestPasswordSignIn(t *testing.T) {
	s, _, open := start(t)
	secret := enrolled(t, s, open())
	now := code(t, secret, time.Now())
	c := open()
	c.do("POST", "/api/login/password", m{"username": "ada", "password": "wrong password!"}, 401)
	password(c, "nobody", 401)
	c.do("POST", "/api/login/code", m{"code": now}, 400) // no password yet
	if out := password(c, "ADA", 200); out["code"] != true {
		t.Fatalf("no second step: %v", out)
	}
	c.do("GET", "/api/apps", nil, 401) // the password alone isn't enough
	c.do("POST", "/api/login/code", m{"code": "000"}, 401)
	c.do("POST", "/api/login/code", m{"code": now}, 200)
	d := open()
	password(d, "ada", 200)
	d.do("POST", "/api/login/code", m{"code": now}, 401) // a code works once
	c.do("GET", "/api/apps", nil, 200)
	c.do("POST", "/api/logout", nil, 200)
	c.do("GET", "/api/apps", nil, 401)
}

func TestGuessingIsSlowed(t *testing.T) {
	s, _, open := start(t)
	enrolled(t, s, open())
	c := open()
	for range 10 {
		c.do("POST", "/api/login/password", m{"username": "ada", "password": "x"}, 401)
	}
	c.do("POST", "/api/login/password", m{"username": "Ada", "password": "x"}, 429)
}

func TestGuessingManyNamesIsSlowed(t *testing.T) {
	s, _, open := start(t)
	enrolled(t, s, open())
	c := open()
	last := 0
	for i := range 40 {
		r := httptest.NewRequest("POST", "/api/login/password", strings.NewReader(fmt.Sprintf(`{"username":"guess%d","password":"x"}`, i)))
		r.RemoteAddr = "203.0.113.9:1000"
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if want := 401; i < 30 && w.Code != want {
			t.Fatalf("guess %d: got %d, want %d", i, w.Code, want)
		}
		last = w.Code
	}
	if last != 429 {
		t.Fatalf("got %d after 40 guesses, want 429", last)
	}
	c.do("POST", "/api/login/password", m{"username": "ada", "password": "x"}, 401) // other addresses still work
}

func TestChangeOwnName(t *testing.T) {
	s, _, open := start(t)
	c := open()
	c.do("PUT", "/api/account", m{"first": "X"}, 401)
	enrolled(t, s, c)
	c.do("PUT", "/api/account", m{"first": "  "}, 400)
	c.do("PUT", "/api/account", m{"first": "Ada L", "role": "member"}, 400)
	c.do("PUT", "/api/account", m{"first": "", "last": "L"}, 400)
	c.do("PUT", "/api/account", m{"first": " Ada ", "last": " L "}, 200)
	got := c.do("GET", "/api/state", nil, 200)["user"].(m)
	if got["name"] != "Ada L" || got["first"] != "Ada" || got["last"] != "L" || got["role"] != "admin" {
		t.Fatalf("got %v", got)
	}
}

func TestRecovery(t *testing.T) {
	s, db, open := start(t)
	old := open()
	enrolled(t, s, old)
	token, err := db.NewRecovery("ada")
	if err != nil {
		t.Fatal(err)
	}
	c := open()
	c.do("POST", "/api/recover", m{"token": "nope"}, 400)
	c.do("POST", "/api/recover", m{"token": token}, 200)
	c.do("GET", "/api/account", nil, 200)
	old.do("GET", "/api/account", nil, 401)
	open().do("POST", "/api/recover", m{"token": token}, 400) // works once
}

func TestCannotRemoveLastMethod(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	c.do("DELETE", "/api/account/password", nil, 409)
	c.do("GET", "/api/apps", nil, 200)
}

func TestApps(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	good := m{"name": "Proxmox", "url": "https://pve.example.com:8006", "icon": "proxmox", "color": "", "category": "Lab"}
	open().do("POST", "/api/apps", good, 401)
	id := c.do("POST", "/api/apps", good, 200)["id"].(float64)
	if id != 1 {
		t.Fatalf("id = %v", id)
	}
	for _, u := range []string{"javascript:alert(1)", "pve.example.com", "data:text/html,x", "https://a:b@pve.example.com"} {
		c.do("POST", "/api/apps", m{"name": "x", "url": u, "icon": "proxmox"}, 400)
	}
	c.do("POST", "/api/apps", m{"name": "x", "url": "https://x.example", "icon": "../../etc"}, 400)
	c.do("POST", "/api/apps", m{"name": "x", "url": "https://x.example", "icon": "glyph:app-window", "color": "red;}"}, 400)
	c.do("PUT", "/api/apps/1", m{"name": "PVE", "url": "https://pve.example.com", "icon": "glyph:box", "color": "#112233"}, 200)
	c.do("DELETE", "/api/apps/1", nil, 200)
	c.do("DELETE", "/api/apps/1", nil, 404)
}

func TestOtherSitesCannotAct(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	send := func(origin, site string) int {
		r, _ := http.NewRequest("POST", c.base+"/api/logout", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := send("https://evil.example", "cross-site"); got != 403 {
		t.Fatalf("cross-site: %d", got)
	}
	if got := send("http://jellyfin.localhost", "same-site"); got != 403 {
		t.Fatalf("sibling app: %d", got)
	}
	c.do("GET", "/api/apps", nil, 200)
}

func TestVisitorAddress(t *testing.T) {
	s := &Server{cfg: Config{Proxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.2/32")}}}
	for _, x := range []struct{ remote, fwd, want string }{
		{"10.0.0.2:1", "192.168.1.5", "192.168.1.5"},
		{"10.0.0.2:1", "6.6.6.6, 192.168.1.5", "192.168.1.5"}, // the visitor made up the first one
		{"10.0.0.9:1", "192.168.1.5", "10.0.0.9"},             // not our proxy
		{"10.0.0.2:1", "junk", "10.0.0.2"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = x.remote
		r.Header.Set("X-Forwarded-For", x.fwd)
		if got := s.ip(r); got != x.want {
			t.Errorf("%+v: got %s", x, got)
		}
	}
}

func TestAddress(t *testing.T) {
	for u, ok := range map[string]bool{"https://auth.example.com": true, "https://auth.lan/": true, "http://localhost:8080": true,
		"http://auth.lan": false, "https://10.0.20.5": false, "https://x.com/auth": false, "auth.example.com": false} {
		if _, err := CheckURL(u); (err == nil) != ok {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestWallpaper(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	up := func(body string) int {
		res, err := c.Post(c.base+"/api/wallpaper", "image/jpeg", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if got := up("<svg onload=alert(1)>"); got != 400 {
		t.Fatalf("not an image: %d", got)
	}
	if got := up("\xff\xd8\xff\xe0 pretend jpeg"); got != 200 {
		t.Fatalf("jpeg: %d", got)
	}
	if got := up("\xff\xd8\xff" + strings.Repeat("x", 11<<20)); got != 400 {
		t.Fatalf("too large: %d", got)
	}
}

// Passwords saved by an earlier version must keep working.
func TestStoredPasswordFormat(t *testing.T) {
	const saved = "$argon2id$v=19$m=19456,t=2,p=1$XnDSKwa0KUYlVT/Gj7wF9g$TVN/25mwrhlHk/wADN9NX3dRyNG2uBrJeE/VHMSSEoo"
	if !checkPassword(pw, saved) || checkPassword(pw+" ", saved) {
		t.Fatal("the password format changed, which would lock everyone out")
	}
}

func TestLayout(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	for _, name := range []string{"One", "Two", "Three"} {
		c.do("POST", "/api/apps", m{"name": name, "url": "https://x.example", "icon": "proxmox", "color": "", "category": ""}, 200)
	}
	is := func(want string) {
		t.Helper()
		got, err := json.Marshal(c.do("GET", "/api/state", nil, 200)["user"].(map[string]any)["layout"])
		if err != nil || string(got) != want {
			t.Fatalf("layout = %s, want %s (%v)", got, want, err)
		}
	}
	set := func(status int, slots ...m) { t.Helper(); c.do("PUT", "/api/layout", m{"layout": slots}, status) }
	is(`[]`)
	open().do("PUT", "/api/layout", m{"layout": []m{}}, 401)
	set(200, m{"folder": "", "apps": []int{3}}, m{"folder": " Lab ", "apps": []int{2, 1, 99, 3}}) // 99 doesn't exist, 3 is already placed
	is(`[{"apps":[3],"folder":""},{"apps":[2,1],"folder":"Lab"}]`)
	set(400, m{"folder": "", "apps": []int{1, 2}})
	set(400, m{"folder": "Empty", "apps": []int{}})
	set(400, m{"folder": strings.Repeat("x", 41), "apps": []int{1}})
	is(`[{"apps":[3],"folder":""},{"apps":[2,1],"folder":"Lab"}]`)

	// Places are kept for each arrangement, for apps, folders and widgets.
	set(200, m{"folder": "", "apps": []int{3}, "at": m{"cards4": []int{2, 0}, "icons7": []int{6, 3}}}, m{"folder": "Lab", "apps": []int{2, 1}, "at": m{"cards4": []int{0, 5}}}, m{"folder": "", "apps": []int{}, "widget": m{"kind": "moon", "size": "small"}, "at": m{"cards4": []int{0, 0}}})
	is(`[{"apps":[3],"at":{"cards4":[2,0],"icons7":[6,3]},"folder":""},{"apps":[2,1],"at":{"cards4":[0,5]},"folder":"Lab"},{"apps":[],"at":{"cards4":[0,0]},"folder":"","widget":{"kind":"moon","size":"small"}}]`)
	for _, at := range []m{{"cards0": []int{0, 0}}, {"cards13": []int{0, 0}}, {"list4": []int{0, 0}}, {"cards4": []int{-1, 0}}, {"cards4": []int{12, 0}}, {"cards4": []int{0, 1000}}, {"cards4": "x"}} {
		set(400, m{"folder": "", "apps": []int{3}, "at": at})
	}
	set(200, m{"folder": "", "apps": []int{3}}, m{"folder": "Lab", "apps": []int{2, 1}})

	// A deleted app leaves its folder, and a new one doesn't take its place.
	c.do("DELETE", "/api/apps/3", nil, 200)
	c.do("POST", "/api/apps", m{"name": "Four", "url": "https://x.example", "icon": "proxmox", "color": "", "category": ""}, 200)
	is(`[{"apps":[2,1],"folder":"Lab"}]`)
}

func TestWidgets(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	c.do("POST", "/api/apps", m{"name": "One", "url": "https://x.example", "icon": "proxmox", "color": "", "category": ""}, 200)
	set := func(status int, w m) {
		t.Helper()
		c.do("PUT", "/api/layout", m{"layout": []m{{"folder": "", "apps": []int{}, "widget": w}, {"folder": "", "apps": []int{1}}}}, status)
	}
	set(200, m{"kind": "note", "size": "medium", "text": "<b>milk</b>"})
	got, _ := json.Marshal(c.do("GET", "/api/state", nil, 200)["user"].(map[string]any)["layout"])
	if want := `[{"apps":[],"folder":"","widget":{"kind":"note","size":"medium","text":"\u003cb\u003emilk\u003c/b\u003e"}},{"apps":[1],"folder":""}]`; string(got) != want {
		t.Fatalf("layout = %s", got)
	}
	set(200, m{"kind": "clock", "size": "small", "zone": "America/Port-au-Prince"})
	set(200, m{"kind": "clock", "size": "medium", "style": "world", "zones": []string{"Asia/Tokyo", ""}})
	set(200, m{"kind": "tracker", "size": "small", "text": "Water", "unit": "cups", "goal": 8, "log": m{"2026-12-28": 3}})
	set(200, m{"kind": "timer", "size": "small", "minutes": 5, "ends": 1798480000000})
	for _, w := range []m{{"kind": "tracker", "size": "small", "log": m{"today": 1}}, {"kind": "tracker", "size": "small", "goal": -1}, {"kind": "timer", "size": "small", "minutes": 9999},
		{"kind": "clock", "size": "small", "style": "<x>"}, {"kind": "clock", "size": "small", "zones": []string{"<x>"}}, {"kind": "stocks", "size": "small"}, {"kind": "clock", "size": "huge"}, {"kind": "clock", "size": "small", "zone": "<x>"},
		{"kind": "weather", "size": "small"}, {"kind": "weather", "size": "small", "place": "X", "lat": 91}, {"kind": "note", "size": "small", "text": strings.Repeat("x", 2001)}} {
		set(400, w)
	}
}

func TestWeather(t *testing.T) {
	asked, up := 0, true
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if !up {
			w.WriteHeader(500)
		} else if r.URL.Query().Has("name") {
			fmt.Fprint(w, `{"results":[{"name":"Berlin","admin1":"State of Berlin","country":"Germany","latitude":52.52437,"longitude":13.41053}]}`)
		} else {
			fmt.Fprint(w, `{"utc_offset_seconds":3600,"timezone":"Europe/Berlin","hourly":{"time":["2026-12-28T14:00","2026-12-28T15:00","2026-12-28T16:00"],"temperature_2m":[1,2,3],"precipitation_probability":[0,40,null],"precipitation":[0,0.2,0],"weather_code":[1,61,3],"is_day":[1,1,0]},"current":{"time":"2026-12-28T15:15","temperature_2m":7.3,"weather_code":3,"is_day":0,"apparent_temperature":4.1,"relative_humidity_2m":71},"daily":{"time":["2026-12-28"],"weather_code":[80],"temperature_2m_max":[9.3],"temperature_2m_min":[4.3],"uv_index_max":[0.6],"precipitation_sum":[1.2]}}`)
		}
	}))
	defer fake.Close()
	f, p := forecastURL, placesURL
	forecastURL, placesURL = fake.URL, fake.URL
	defer func() { forecastURL, placesURL = f, p }()

	s, _, open := start(t)
	c := open()
	c.do("GET", "/api/weather?lat=52.52&lon=13.41", nil, 401)
	enrolled(t, s, c)
	for _, q := range []string{"52.52437&lon=13.41053", "52.5211&lon=13.4099"} { // close enough to share one answer
		if got := c.do("GET", "/api/weather?lat="+q, nil, 200); got["now"] != 7.3 || got["day"] != false {
			t.Fatalf("forecast = %v", got)
		}
	}
	if got := jsonOf(c.do("GET", "/api/weather?lat=52.52&lon=13.41", nil, 200)["hours"]); got != `[{"chance":40,"code":61,"day":true,"hour":15,"rain":0.2,"temp":2},{"chance":0,"code":3,"day":false,"hour":16,"rain":0,"temp":3}]` {
		t.Errorf("hours = %s", got)
	}
	// The chance of rain is missing from that day's answer, which must not lose the day.
	if got := c.do("GET", "/api/weather?lat=52.52&lon=13.41", nil, 200); got["feels"] != 4.1 || got["humid"] != 71.0 || jsonOf(got["days"]) != `[{"chance":0,"code":80,"date":"2026-12-28","high":9.3,"low":4.3,"rain":1.2,"uv":0.6}]` {
		t.Errorf("today = %v", got)
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	c.do("GET", "/api/weather?lat=NaN&lon=1", nil, 400)
	c.do("GET", "/api/weather?lat=1", nil, 400)
	up = false
	c.do("GET", "/api/weather?lat=1&lon=1", nil, 502)
	c.do("GET", "/api/places?q=berlin", nil, 502)
}

func jsonOf(v any) string { b, _ := json.Marshal(v); return string(b) }

// Confirming who they are uses steps of its own, which can't take the place of a change they're halfway through.
func TestConfirmingKeepsTheChange(t *testing.T) {
	s, _, open := start(t)
	ada := open()
	enrolled(t, s, ada)
	ada.do("GET", "/api/account/fresh", nil, 200)
	for _, change := range []string{"address", "new code", "passkey"} {
		for _, signingIn := range []string{"login", "code", "social"} {
			if s.stepCookie(change) == s.stepCookie(signingIn) {
				t.Errorf("%s and %s share a cookie", change, signingIn)
			}
		}
	}
	// Asking before a form is stricter than saving it, so there's time to fill it in.
	v := &visit{session: &store.Session{Created: time.Now().Add(-12 * time.Minute).Unix()}}
	if fresh(v) != nil || freshFor(v, 5*time.Minute) == nil {
		t.Fatal("there's no time left for the form")
	}
	open().do("GET", "/api/account/fresh", nil, 401)
}
