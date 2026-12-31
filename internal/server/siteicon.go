package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	linkRE    = regexp.MustCompile(`(?is)<!--.*?-->|<(link|base)\b((?:[^>"']|"[^"]*"|'[^']*')*)>`)
	attrRE    = regexp.MustCompile(`(?is)([a-z-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	noIcon    = bad("No icon found at that address.")
	errInside = errors.New("not a public address")
)

const maxIcon = 1 << 20

type siteIcon struct {
	url  string
	size int
}

// iconLimit is for people adding their own links. Those who manage apps can go on as long as they like.
func (s *Server) iconLimit(h handler) handler {
	return func(v *visit) (any, error) {
		if !v.user.CanApps() && !s.perIcon.allow(strconv.FormatInt(v.user.ID, 10)) {
			return nil, problem{429, "Too many icons at once. Try again in 15 minutes.", false}
		}
		return h(v)
	}
}

// siteIcon finds the icon of an app's site. The page turns it into a PNG and stores that, the same way as an upload.
// It comes back inside JSON, never as a file, because it can be an SVG from somewhere else.
func (s *Server) siteIcon(v *visit) (any, error) {
	var in struct{ URL string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	u, err := url.Parse(strings.TrimSpace(in.URL))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, bad("Enter the address first.")
	}
	ctx, cancel := context.WithTimeout(v.Context(), 8*time.Second)
	defer cancel()
	// Only people who manage apps can have this server look at something on its own network.
	inside := ""
	if v.user.CanApps() {
		inside = u.Hostname()
	}
	b, kind := findIcon(ctx, iconClient(inside), u)
	if b == nil {
		return nil, noIcon
	}
	return map[string]string{"type": kind, "data": base64.StdEncoding.EncodeToString(b)}, nil
}

// iconClient reaches the app wherever it is, if one is named, but other hosts only when they're public,
// so a page can't make this server call something else on the network.
func iconClient(app string) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DisableKeepAlives = true
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // nothing secret is sent, and many apps sign their own
	var mu sync.Mutex
	at := ""
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		d := net.Dialer{Timeout: 4 * time.Second}
		host, port, err := net.SplitHostPort(addr)
		if err != nil || host == "" {
			return nil, errInside
		}
		if app != "" && strings.EqualFold(host, app) {
			// Always the same machine, so the site can't change its address to have us call another one.
			mu.Lock()
			defer mu.Unlock()
			if at != "" {
				addr = net.JoinHostPort(at, port)
			}
			c, err := d.DialContext(ctx, network, addr)
			if err == nil && at == "" {
				at, _, _ = net.SplitHostPort(c.RemoteAddr().String())
			}
			return c, err
		}
		d.Control = func(_, to string, _ syscall.RawConn) error {
			host, _, _ := net.SplitHostPort(to)
			if ip := net.ParseIP(host); ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || sharedNet.Contains(ip) || nat64.Contains(ip) || nearby(ip) {
				return errInside
			}
			return nil
		}
		return d.DialContext(ctx, network, addr)
	}
	return &http.Client{Transport: t}
}

// Addresses that providers and Tailscale share between customers, which Go counts as public.
var _, sharedNet, _ = net.ParseCIDR("100.64.0.0/10")

// These can lead back to private IPv4 addresses.
var _, nat64, _ = net.ParseCIDR("64:ff9b::/32")

// nearby is for home networks where every device has a public IPv6 address, behind a firewall that we're inside of.
func nearby(ip net.IP) bool {
	l, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	return slices.ContainsFunc(l, func(a net.Addr) bool {
		n, ok := a.(*net.IPNet)
		return ok && n.Contains(ip)
	})
}

func getIcon(ctx context.Context, c *http.Client, u string) ([]byte, *http.Response) {
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, nil
	}
	r.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ShakerAuth)")
	res, err := c.Do(r)
	if err != nil {
		return nil, nil
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxIcon+1))
	if err != nil && len(b) == 0 {
		return nil, nil
	}
	return b, res
}

func findIcon(ctx context.Context, c *http.Client, app *url.URL) ([]byte, string) {
	var found []siteIcon
	page := *app
	page.Fragment = ""
	if b, res := getIcon(ctx, c, page.String()); res != nil && sameSite(res.Request.URL, app) { // or it's the sign-in page of something else
		found = pageIcons(b, res.Request.URL)
		if m := slices.IndexFunc(found, func(i siteIcon) bool { return i.size == manifest }); m >= 0 {
			at := found[m].url
			found = slices.Delete(found, m, m+1)
			if b, res := getIcon(ctx, c, at); res != nil && res.StatusCode == 200 {
				found = append(found, manifestIcons(b, res.Request.URL)...)
			}
		}
	}
	for p, size := range map[string]int{"/apple-touch-icon.png": 120, "/favicon.svg": 100, "/favicon.ico": 16} {
		found = append(found, siteIcon{app.ResolveReference(&url.URL{Path: p}).String(), size})
	}
	// Big enough for a sharp tile first, then the largest.
	slices.SortStableFunc(found, func(a, b siteIcon) int { return cmp.Compare(b.size, a.size) })
	tried := map[string]bool{}
	for _, i := range found {
		if tried[i.url] || len(tried) == 10 {
			continue
		}
		tried[i.url] = true
		var b []byte
		if data, ok := strings.CutPrefix(i.url, "data:"); ok {
			b = inline(data)
		} else if got, res := getIcon(ctx, c, i.url); res != nil && res.StatusCode == 200 {
			b = got
		}
		if kind := imageKind(b); kind != "" && len(b) <= maxIcon {
			return b, kind
		}
	}
	return nil, ""
}

func sameSite(a, b *url.URL) bool {
	bare := func(u *url.URL) string { return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") }
	return bare(a) == bare(b)
}

const manifest = -1

// pageIcons lists the icons a page names. A web app manifest is listed too, with manifest as its size.
func pageIcons(page []byte, at *url.URL) []siteIcon {
	var out []siteIcon
	for _, tag := range linkRE.FindAllStringSubmatch(string(page), 200) {
		a := map[string]string{}
		for _, m := range attrRE.FindAllStringSubmatch(tag[2], -1) {
			a[strings.ToLower(m[1])] = html.UnescapeString(m[2] + m[3] + m[4])
		}
		u, err := at.Parse(strings.TrimSpace(a["href"]))
		if err != nil || a["href"] == "" {
			continue
		}
		if strings.EqualFold(tag[1], "base") {
			at = u
			continue
		}
		rel := strings.Fields(strings.ToLower(a["rel"]))
		switch {
		case slices.Contains(rel, "manifest"):
			out = append(out, siteIcon{u.String(), manifest})
		case slices.Contains(rel, "apple-touch-icon"), slices.Contains(rel, "apple-touch-icon-precomposed"):
			out = append(out, siteIcon{u.String(), iconSize(a["sizes"], a["type"], u, 180)})
		case slices.Contains(rel, "icon"):
			out = append(out, siteIcon{u.String(), iconSize(a["sizes"], a["type"], u, 32)})
		}
	}
	return out
}

func manifestIcons(b []byte, at *url.URL) (out []siteIcon) {
	var m struct {
		Icons []struct{ Src, Sizes, Type, Purpose string }
	}
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &m) != nil {
		return nil
	}
	for _, i := range m.Icons {
		u, err := at.Parse(i.Src)
		if err != nil || i.Src == "" || i.Purpose == "monochrome" {
			continue
		}
		out = append(out, siteIcon{u.String(), iconSize(i.Sizes, i.Type, u, 48)})
	}
	return out
}

// iconSize is how wide an icon says it is. Beyond 256 there's nothing more to gain, and drawings are always sharp.
func iconSize(sizes, kind string, u *url.URL, usual int) int {
	if strings.Contains(kind, "svg") || strings.HasSuffix(strings.ToLower(u.Path), ".svg") || strings.HasPrefix(u.Opaque, "image/svg") {
		return 256
	}
	n := 0
	for _, s := range strings.Fields(strings.ToLower(sizes)) {
		w, _, _ := strings.Cut(s, "x")
		if x, err := strconv.Atoi(w); err == nil {
			n = max(n, x)
		}
	}
	if n == 0 {
		n = usual
	}
	return min(n, 256)
}

func inline(data string) []byte {
	head, body, _ := strings.Cut(data, ",")
	if text, err := url.PathUnescape(body); err == nil {
		body = text
	}
	if strings.HasSuffix(head, ";base64") {
		b, _ := base64.StdEncoding.DecodeString(body)
		return b
	}
	return []byte(body)
}

// imageKind says what an icon is from its contents. Servers often answer with a page instead.
func imageKind(b []byte) string {
	switch kind := http.DetectContentType(b); kind {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "image/x-icon":
		return kind
	}
	start := bytes.ToLower(b[:min(len(b), 1024)])
	if bytes.Contains(start, []byte("<svg")) && !bytes.Contains(start, []byte("<html")) {
		return "image/svg+xml"
	}
	return ""
}
