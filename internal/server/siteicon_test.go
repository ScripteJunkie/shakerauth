package server

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestSiteIcon(t *testing.T) {
	picture := func(n int) []byte {
		var b bytes.Buffer
		png.Encode(&b, image.NewRGBA(image.Rect(0, 0, n, n)))
		return b.Bytes()
	}
	small, big, svg := picture(16), picture(192), []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`)
	pages := map[string][]byte{}
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := pages[r.URL.Path]
		if !ok {
			b = []byte("<html>a page for every path") // as single-page apps do, with a 200
		}
		if to, ok := strings.CutPrefix(string(b), "to:"); ok {
			http.Redirect(w, r, to, 302)
			return
		}
		w.Write(b)
	}))
	defer site.Close()
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	get := func(want []byte) {
		t.Helper()
		status := 200
		if want == nil {
			status = 400
		}
		got := c.do("POST", "/api/site-icon", m{"url": site.URL + "/app/"}, status)
		if want != nil && got["data"] != base64.StdEncoding.EncodeToString(want) {
			t.Fatalf("wrong icon: %v", got)
		}
	}
	get(nil) // only pages, no icon
	pages["/favicon.ico"] = small
	get(small)
	pages["/app/"] = []byte(`<!-- <link rel="icon" sizes="256x256" href="/gone.png"> --><LINK href=big.png sizes='192x192' rel="shortcut icon"><link rel=icon href="/favicon.ico">`)
	pages["/app/big.png"] = big
	get(big)
	pages["/app/"] = []byte(`<link rel="manifest" href="/m.json">`)
	pages["/m.json"] = []byte(`{"icons":[{"src":"i/big.png","sizes":"48x48 192x192"},{"src":"mono.svg","purpose":"monochrome"}]}`)
	pages["/i/big.png"] = big
	get(big)
	pages["/app/"] = []byte(`<base href="/static/"><link rel="icon" type="image/svg+xml" href="x?a=1&amp;b=2">`)
	pages["/static/x"] = svg
	get(svg)
	pages["/app/"] = []byte(`<link rel="icon" href="data:image/svg+xml;base64,` + base64.StdEncoding.EncodeToString(svg) + `">`)
	get(svg)

	// Another host on the network is never called, whether it's linked to or redirected to.
	called := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true; w.Write(big) }))
	defer other.Close()
	elsewhere := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	pages["/app/"] = []byte(`<link rel="icon" sizes="256x256" href="` + elsewhere + `/x.png">`)
	get(small)
	pages["/app/"] = []byte("to:" + elsewhere)
	get(small)
	if called {
		t.Fatal("called another host on the network")
	}

	for _, u := range []string{"", "file:///etc/passwd", "https://a:b@x.example", "x"} {
		c.do("POST", "/api/site-icon", m{"url": u}, 400)
	}
}

func TestSignInPageIsNotTheApp(t *testing.T) {
	at := func(s string) *url.URL { u, _ := url.Parse(s); return u }
	if sameSite(at("https://auth.example.com/login"), at("https://movies.example.com")) || !sameSite(at("https://www.example.com"), at("http://example.com/x")) {
		t.Fatal("wrong site")
	}
}
