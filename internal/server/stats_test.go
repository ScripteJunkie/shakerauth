package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"shakerauth/internal/store"
)

func TestAppWidgets(t *testing.T) {
	seen := ""
	var mu sync.Mutex
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen = r.Header.Get("Authorization") + r.Header.Get("X-Api-Key")
		if strings.Contains(seen, "wrong") {
			w.WriteHeader(401)
			return
		}
		answer := map[string]string{
			"/api2/json/cluster/resources": `{"data":[{"type":"node","node":"a","status":"online","cpu":0.5,"maxcpu":4,"mem":4,"maxmem":8},{"type":"node","node":"b","status":"online","cpu":0,"maxcpu":4,"mem":0,"maxmem":8},
				{"type":"node","status":"offline"},{"type":"qemu","status":"running","template":0},{"type":"lxc","status":"stopped"},{"type":"qemu","status":"stopped","template":1},
				{"type":"storage","storage":"nas","node":"a","shared":1,"disk":5,"maxdisk":10},{"type":"storage","storage":"nas","node":"b","shared":1,"disk":5,"maxdisk":10}]}`,
			"/api2/json/nodes/a/rrddata": `{"data":[{"cpu":0.1,"maxcpu":4},{"cpu":0.5,"maxcpu":4,"netin":10},{"time":1}]}`,
			"/Items/Counts":              `{"MovieCount":12,"SeriesCount":3,"EpisodeCount":40,"SongCount":0}`,
			"/Sessions":                  `[{"UserName":"bob"},{"UserName":"bob","NowPlayingItem":{"Name":"Pilot","SeriesName":"Lost","RunTimeTicks":100},"PlayState":{"PositionTicks":25,"IsPaused":true}}]`,
			"/control/stats":             `{"num_dns_queries":200,"num_blocked_filtering":50,"dns_queries":[1,2,3],"time_units":"hours"}`,
			"/api/server/statistics":     `{"photos":7,"videos":2,"usage":1024,"usageByUser":[]}`,
			"/moved/Items/Counts":        "",
		}[r.URL.Path]
		if answer == "" {
			http.Redirect(w, r, "/Items/Counts", 302)
			return
		}
		w.Write([]byte(answer))
	}))
	defer fake.Close()

	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	c.do("POST", "/api/apps", m{"name": "One", "url": fake.URL, "icon": "proxmox", "color": "", "category": ""}, 200)
	c.do("GET", "/api/apps/1/connection", nil, 404)
	set := func(kind, address, user, secret string, status int) {
		t.Helper()
		c.do("PUT", "/api/apps/1/connection", m{"kind": kind, "address": address, "user": user, "secret": secret, "insecure": false}, status)
	}
	for _, x := range []struct{ kind, user, secret, header string }{
		{"proxmox", "", "root@pam!x=1", "PVEAPIToken=root@pam!x=1"}, {"jellyfin", "", "k", `MediaBrowser Token="k"`},
		{"adguard", "a", "b", "Basic YTpi"}, {"immich", "", "k", "k"},
	} {
		set(x.kind, fake.URL+"/", x.user, x.secret, 200)
		if seen != x.header {
			t.Errorf("%s was sent %q", x.kind, seen)
		}
	}
	set("proxmox", fake.URL, "", "wrong", 400)
	set("jellyfin", fake.URL+"/moved", "", "k", 400) // a redirect doesn't get the key
	set("stocks", fake.URL, "", "k", 400)
	set("immich", "file:///etc/passwd", "", "k", 400)
	set("immich", "http://127.0.0.1:1", "", "", 400) // the saved key stays with its address
	set("immich", fake.URL, "", "", 200)
	if got := c.do("GET", "/api/apps/1/connection", nil, 200)["connection"].(map[string]any); got["secret"] != nil || got["kind"] != "immich" {
		t.Errorf("connection = %v", got)
	}
	values := func(by *client) map[string]map[string]any {
		t.Helper()
		out := map[string]map[string]any{}
		for _, x := range by.list("/api/apps/1/stats") {
			out[x["id"].(string)] = x
		}
		return out
	}
	is := func(name string, want any) {
		t.Helper()
		got := values(c)
		if v := got[name]["value"]; v != want {
			t.Errorf("%s = %v in %v", name, v, got)
		}
	}
	c.do("GET", "/api/apps/1/stats", nil, 404) // not assigned, even to an admin
	c.do("PUT", "/api/apps/1/access", m{"groups": []int{1}, "people": []int{}}, 200)
	is("photos", 7.0)
	set("proxmox", fake.URL, "", "k", 200)
	is("cpu", 25.0)
	is("memory", 25.0)
	is("storage", 50.0)
	is("guests", 1.0)
	is("nodes", 2.0)
	is("cpu-over-time", 50.0)
	if got := values(c); got["guests"]["of"] != 2.0 || got["nodes"]["of"] != 3.0 || len(got["cpu-over-time"]["points"].([]any)) != 2 {
		t.Errorf("proxmox = %v", got)
	}
	set("adguard", fake.URL, "a", "k", 200)
	is("blocked", 25.0)
	set("jellyfin", fake.URL, "", "k", 200)
	is("streams", 1.0)
	if got := values(c); got["playing"] == nil || strings.Contains(strings.ToLower(jsonOf(got)), "bob") {
		t.Errorf("playing = %v", got)
	}
	open().do("GET", "/api/apps/1/stats", nil, 401)
	c.do("DELETE", "/api/apps/1/connection", nil, 200)
	c.do("GET", "/api/apps/1/stats", nil, 404)
}

// Any app with a JSON API: the key goes only where it was meant to, and people only see the values that were chosen.
func TestCustomAPI(t *testing.T) {
	seen, host := "", ""
	var mu sync.Mutex
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		seen, host = r.Header.Get("Authorization")+"|"+r.Header.Get("X-Key")+"|"+r.URL.Query().Get("k"), r.Host
		switch r.URL.Path {
		case "/api/things":
			w.Write([]byte(`{"count":3,"secret":"hush","load":[1,2,4],"list":[{"name":"One","on":true},{"name":"Two","on":false}]}`))
		case "/page":
			w.Write([]byte("<html>"))
		case "/away":
			http.Redirect(w, r, "/api/things", 302)
		default:
			w.WriteHeader(404)
		}
	}))
	defer fake.Close()
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	c.do("POST", "/api/apps", m{"name": "Mine", "url": fake.URL, "icon": "proxmox", "color": "", "category": "", "groups": []int{1}}, 200)
	try := func(path string, status int) map[string]any {
		t.Helper()
		return c.do("POST", "/api/apps/1/connection/try", m{"path": path}, status)
	}
	try("/api/things", 404)
	for _, x := range []struct{ auth, header, seen string }{{"bearer", "", "Bearer s||"}, {"basic", "", "Basic dTpz||"}, {"header", "X-Key", "|s|"}, {"query", "k", "||s"}} {
		c.do("PUT", "/api/apps/1/connection", m{"kind": "custom", "address": fake.URL, "user": "u", "secret": "s", "auth": x.auth, "header": x.header}, 200)
		if try("/api/things?a=1", 200); seen != x.seen {
			t.Errorf("%s sent %q", x.auth, seen)
		}
	}
	c.do("PUT", "/api/apps/1/connection", m{"kind": "custom", "address": fake.URL, "secret": "", "auth": "header", "header": "X-Other"}, 400) // a saved key isn't sent another way
	c.do("PUT", "/api/apps/1/connection", m{"kind": "custom", "address": fake.URL, "secret": "s", "auth": "header", "header": "X: y"}, 400)
	host = ""
	for _, p := range []string{"", "api", "//evil.example/x", "@evil.example/", ".evil.example/", "http://evil.example/", "/a b", "/\\evil"} {
		try(p, 400)
	}
	if host != "" {
		t.Errorf("asked %s", host)
	}
	try("/page", 400)
	try("/away", 400)
	add := func(status int, id, name, path, pick string) {
		t.Helper()
		c.do("PUT", "/api/apps/1/fields", m{"fields": []m{{"id": id, "name": name, "path": path, "pick": pick, "unit": ""}}}, status)
	}
	add(400, "A B", "n", "/api/things", "count")
	add(400, "x1", "", "/api/things", "count")
	add(400, "x1", "n", "//evil.example", "count")
	c.do("PUT", "/api/apps/1/fields", m{"fields": []m{{"id": "x1", "name": "Count", "path": "/api/things", "pick": "count", "unit": ""}, {"id": "x2", "name": "Load", "path": "/api/things", "pick": "load", "unit": ""},
		{"id": "x3", "name": "Gone", "path": "/nope", "pick": "a", "unit": ""}, {"id": "x4", "name": "List", "path": "/api/things", "pick": "list", "unit": ""}}}, 200)
	if got := c.list("/api/apps/1/stats"); len(got) != 3 || got[0]["value"] != 3.0 || got[1]["type"] != "series" || got[2]["type"] != "list" || strings.Contains(jsonOf(got), "hush") {
		t.Errorf("values = %v", got)
	}
	c.do("PUT", "/api/apps/1/connection", m{"kind": "custom", "address": fake.URL, "auth": "query", "header": "k"}, 200) // keeps the key and the values
	if got := c.list("/api/apps/1/stats"); len(got) != 3 {
		t.Errorf("values = %v", got)
	}
}

func TestPick(t *testing.T) {
	var v any
	json.Unmarshal([]byte(`{"a":{"b.c":7},"l":[{"id":"light.x","on":true,"n":2},{"id":"light.y","on":false,"n":"3"},{"id":"fan","on":true}]}`), &v)
	for path, want := range map[string]any{
		`a.b\.c`: 7.0, `l.#`: 3.0, `l.1.n`: "3", `l.[id^=light.].[on=true].#`: 1.0, `l.9.n`: nil, `a.x.y`: nil, `l.-1`: nil, `[`: nil, `l.[].#`: 0.0,
	} {
		if got := pick(v, path); got != want {
			t.Errorf("%s = %v", path, got)
		}
	}
	if got, ok := (field{Pick: "l.*.n"}).metric(v); !ok || got.Value != 5 {
		t.Errorf("sum = %v", got)
	}
}

// Every built-in connector is complete, and its ids can be saved in a widget.
func TestConnectors(t *testing.T) {
	kinds := map[string]bool{}
	for _, k := range connectors {
		if kinds[k.Kind] || k.Name == "" || k.Key == "" || (k.auth == "" && k.login == nil && k.Kind != "custom") || (k.read == nil && len(k.Fields) == 0 && k.Kind != "custom") {
			t.Errorf("%s isn't complete", k.Kind)
		}
		kinds[k.Kind] = true
		ids := map[string]bool{}
		for _, f := range k.Fields {
			if ids[f.ID] || !fieldRE.MatchString(f.ID) || !okPath(f.Path) || f.Name == "" {
				t.Errorf("%s: %+v", k.Kind, f)
			}
			ids[f.ID] = true
		}
	}
}

// Pi-hole and qBittorrent need signing in to first, and again when that has run out.
func TestSignInAgain(t *testing.T) {
	logins := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/auth" {
			logins++
			fmt.Fprintf(w, `{"session":{"sid":"s%d"}}`, logins)
		} else if r.Header.Get("X-FTL-SID") != "s2" {
			w.WriteHeader(401)
		} else {
			w.Write([]byte(`{"queries":{"total":10,"percent_blocked":20.5}}`))
		}
	}))
	defer fake.Close()
	s, _, _ := start(t)
	c := &store.Connection{Kind: "pi-hole", Address: fake.URL, Secret: "p"}
	for range 2 {
		b, _, err := s.call(t.Context(), c, "/api/stats/summary")
		if err != nil || !strings.Contains(string(b), "20.5") {
			t.Fatal(string(b), err)
		}
	}
	if logins != 2 {
		t.Errorf("signed in %d times", logins)
	}
}

func TestStatus(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(map[string]int{"/login": 401, "/gone": 502}[r.URL.Path])
	}))
	defer fake.Close()
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	for _, u := range []string{fake.URL + "/login", fake.URL + "/gone", "http://127.0.0.1:1"} {
		c.do("POST", "/api/apps", m{"name": "x", "url": u, "icon": "proxmox", "color": "", "category": "", "groups": []int{1}}, 200)
	}
	c.do("POST", "/api/apps", m{"name": "Not mine", "url": fake.URL, "icon": "proxmox", "color": "", "category": ""}, 200)
	got := c.do("GET", "/api/status", nil, 200)
	up := func(id string) bool { return got[id].([]any)[0].(float64) >= 0 }
	if len(got) != 3 || !up("1") || up("2") || up("3") {
		t.Errorf("status = %v", got)
	}
}

func TestClockAndAppWidgetSettings(t *testing.T) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	set := func(clock m, status int) {
		t.Helper()
		c.do("PUT", "/api/prefs", m{"wallpaper": "yosemite", "dim": 0.2, "blur": 0, "size": 80, "view": "cards", "theme": "", "hideClock": false, "rev": 0, "clock": clock}, status)
	}
	set(m{"style": "glass", "weight": 800, "round": 0, "size": 150, "color": "#ffe08a", "date": "above", "font": "serif"}, 200)
	set(m{"color": "auto"}, 200)
	for _, x := range []m{{"style": "neon"}, {"weight": 5}, {"round": 101}, {"size": 900}, {"color": "red;x"}, {"date": "left"}, {"font": "comic"}} {
		set(x, 400)
	}
	add := func(stat string, status int) {
		t.Helper()
		c.do("PUT", "/api/layout", m{"layout": []m{{"folder": "", "apps": []int{}, "widget": m{"kind": "app", "size": "medium", "app": 1, "stat": stat, "style": "line"}}}}, status)
	}
	c.do("POST", "/api/apps", m{"name": "One", "url": "https://one.example", "icon": "proxmox", "color": "", "category": "", "groups": []int{1}}, 200)
	add("cpu-over-time", 200)
	add("", 200)
	add("No Good", 400)
}
