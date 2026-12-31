package server

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const gated = "http://10.0.0.7:3000"

// gateRig sends the app's address to ShakerAuth as well, as its reverse proxy does.
func gateRig(t *testing.T) (*Server, *client, func() *client) {
	s, _, open := start(t)
	fresh := func() *client {
		c := open()
		u, _ := url.Parse(c.base)
		c.Transport = &http.Transport{DialContext: func(ctx context.Context, n, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, n, u.Host)
		}}
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return c
	}
	c := fresh()
	enrolled(t, s, c)
	s.cfg.URL = c.base
	for i, a := range []string{gated, "http://10.0.0.8"} {
		c.do("POST", "/api/apps", m{"name": "App", "url": a, "icon": "glyph:book", "color": "#2563eb", "groups": []int{2}}, 200)
		c.do("POST", []string{"/api/apps/1/sso", "/api/apps/2/sso"}[i], m{"type": "proxy", "address": a + "/ignored?x"}, 200)
	}
	return s, c, fresh
}

func (c *client) hop(u string, h ...string) (int, string, http.Header) {
	c.t.Helper()
	r, _ := http.NewRequest("GET", u, nil)
	for i := 0; i < len(h); i += 2 {
		r.Header.Set(h[i], h[i+1])
	}
	res, err := c.Do(r)
	if err != nil {
		c.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode, res.Header.Get("Location"), res.Header
}

// into goes through signing in to the app, and gives where it ended up.
func (c *client) into(to string) string {
	c.t.Helper()
	_, l, _ := c.hop(gated + "/.shakerauth/start?to=" + to)
	_, l, _ = c.hop(l)
	if strings.Contains(l, "/.shakerauth/finish") {
		_, l, _ = c.hop(l)
	}
	return l
}

func TestGate(t *testing.T) {
	s, c, fresh := gateRig(t)
	check := func(c *client, app string, want int, h ...string) http.Header {
		t.Helper()
		got, _, head := c.hop(app+"/.shakerauth/check", h...)
		if got != want {
			t.Fatalf("%s: got %d, want %d", app, got, want)
		}
		return head
	}
	check(c, gated, 401)
	if l := c.into("/a/b?x=1&y=%20#z"); l != gated+"/a/b?x=1&y=%20" {
		t.Fatalf("ended up at %s", l)
	}
	if h := check(c, gated, 200, "Remote-User", "mallory"); h.Get("Remote-User") != "ada" || h.Get("Remote-Groups") != "admins" || len(h["Remote-Email"]) != 1 {
		t.Fatalf("headers: %v", h)
	}
	// One app's cookie is no good at another, even when a visitor claims to be at the first.
	u, _ := url.Parse(gated)
	other, _ := url.Parse("http://10.0.0.8")
	c.Jar.SetCookies(other, c.Jar.Cookies(u))
	check(c, "http://10.0.0.8", 401, "X-Forwarded-Host", u.Host)

	// Nowhere but the app.
	for _, to := range []string{"//evil.example.com", "https://evil.example.com", "/%5cevil", "@evil.example.com", ""} {
		if l := c.into(to); !strings.HasPrefix(l, gated+"/") {
			t.Errorf("%q went to %s", to, l)
		}
	}

	// Someone who isn't signed in.
	b := fresh()
	if l := b.into("/"); !strings.HasPrefix(l, "/signin?for=") {
		t.Fatalf("a stranger went to %s", l)
	}
	if code, _, _ := b.hop(gated+"/.shakerauth/start?to=/", "Sec-Fetch-Mode", "cors"); code != 401 {
		t.Fatalf("a page's own request got %d", code)
	}

	// A link made in one browser doesn't sign another one in.
	_, l, _ := c.hop(gated + "/.shakerauth/start?to=/")
	_, l, _ = c.hop(l)
	if _, l, _ = b.hop(l); !strings.HasSuffix(l, "/problem#expired") {
		t.Fatalf("someone else's link went to %s", l)
	}
	check(b, gated, 401)

	// Losing access counts at once, and so does signing out.
	c.do("PUT", "/api/apps/1/access", m{"groups": []int{}, "people": []int{}}, 200)
	check(c, gated, 401)
	if l := c.into("/"); !strings.HasSuffix(l, "/problem#access") {
		t.Fatalf("no access: %s", l)
	}
	c.do("PUT", "/api/apps/1/access", m{"groups": []int{2}, "people": []int{}}, 200)
	check(c, gated, 200)
	c.do("POST", "/api/logout", nil, 200)
	check(c, gated, 401)
	_ = s
}

func TestGateForward(t *testing.T) {
	_, c, _ := gateRig(t)
	at := []string{"X-Forwarded-Host", "10.0.0.7:3000", "X-Forwarded-Method", "GET", "X-Forwarded-Uri", "/x?y=1&z"}
	ask := c.base + "/.shakerauth/forward"
	if code, l, _ := c.hop(ask, at...); code != 302 || l != gated+"/.shakerauth/start?to=/x?y=1&z" {
		t.Fatalf("got %d %s", code, l)
	}
	if code, _, _ := c.hop(ask, append(at, "Sec-Fetch-Mode", "cors")...); code != 401 {
		t.Fatalf("a page's own request got %d", code)
	}
	if code, _, _ := c.hop(ask, "X-Forwarded-Host", "nowhere"); code != 403 {
		t.Fatalf("an unknown address got %d", code)
	}
	c.into("/")
	u, _ := url.Parse(gated)
	at = append(at, "Cookie", c.Jar.Cookies(u)[0].String()+"; "+c.Jar.Cookies(u)[1].String())
	if code, _, h := c.hop(ask, at...); code != 200 || h.Get("Remote-User") != "ada" {
		t.Fatalf("got %d %v", code, h)
	}
}

func TestGateAddress(t *testing.T) {
	_, c, _ := gateRig(t)
	c.do("PUT", "/api/apps/2/sso", m{"address": gated}, 409)
	c.do("PUT", "/api/apps/2/sso", m{"address": "http://public.example.com"}, 400)
	c.do("PUT", "/api/apps/2/sso", m{"address": "HTTPS://Two.example.com:443/"}, 200)
	if a := c.do("GET", "/api/apps/2/sso", nil, 200)["address"]; a != "https://two.example.com" {
		t.Fatal(a)
	}
	c.do("PUT", "/api/apps/2/sso", m{"address": c.base}, 400)
}
