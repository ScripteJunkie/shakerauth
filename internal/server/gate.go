package server

// Apps with no sign-in of their own. Their reverse proxy asks /.shakerauth/check about every request, and passes
// everything else under /.shakerauth/ on the app's address to us. That way each app's address has its own cookie:
// no app ever gets the one for ShakerAuth itself, or another app's.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"shakerauth/internal/store"
)

type gateCode struct {
	appID        int64
	session, try string
	to           string
	expires      time.Time
}

type gate struct {
	mu    sync.Mutex
	codes map[string]gateCode
}

func (g *gate) tidy() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, v := range g.codes {
		if time.Now().After(v.expires) {
			delete(g.codes, k)
		}
	}
}

func (g *gate) add(c gateCode) string {
	code, _ := store.Token()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.codes == nil {
		g.codes = map[string]gateCode{}
	}
	c.expires = time.Now().Add(codeTTL)
	g.codes[code] = c
	return code
}

func (g *gate) spend(code string) (gateCode, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.codes[code]
	delete(g.codes, code)
	return c, ok && time.Now().Before(c.expires)
}

// gateHost is a host as we store it: lower case, without the port browsers leave out.
func gateHost(scheme, host string) string {
	host = strings.ToLower(host)
	return strings.TrimSuffix(host, map[string]string{"https": ":443", "http": ":80"}[scheme])
}

func gateCookie(g *store.Gate, name string) string {
	if g.Scheme == "https" {
		return "__Host-shakerauth-" + name // browsers only take this from the address itself, not a neighbor
	}
	return "shakerauth-" + name
}

func setGateCookie(w http.ResponseWriter, g *store.Gate, name, value string, age time.Duration) {
	http.SetCookie(w, &http.Cookie{Name: gateCookie(g, name), Value: value, Path: "/", HttpOnly: true, Secure: g.Scheme == "https", SameSite: http.SameSiteLaxMode, MaxAge: int(age.Seconds())})
}

func hashOf(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:])
}

// localPath keeps only a path on the app's own address.
func localPath(to string) string {
	if !strings.HasPrefix(to, "/") || strings.ContainsAny(to, "\r\n\\") {
		return "/"
	}
	return to
}

func (s *Server) gateAt(host string) (*store.Gate, error) {
	g, err := s.db.GateAt(strings.ToLower(host))
	if errors.Is(err, store.ErrNotFound) {
		for _, scheme := range []string{"https", "http"} {
			if short := gateHost(scheme, host); short != strings.ToLower(host) {
				if g, err := s.db.GateAt(short); err == nil && g.Scheme == scheme {
					return g, nil
				}
			}
		}
	}
	return g, err
}

// gateUser finds who's asking, if they may open the app at this address.
func (s *Server) gateUser(r *http.Request, host string) (*store.Gate, *store.User, error) {
	g, err := s.gateAt(host)
	if err != nil {
		return nil, nil, err
	}
	c, err := r.Cookie(gateCookie(g, "app"))
	if err != nil {
		return g, nil, store.ErrNotFound
	}
	u, err := s.db.GateSession(g.AppID, c.Value)
	if err != nil {
		return g, nil, err
	}
	if !u.Ready() {
		return g, nil, store.ErrNotFound
	}
	if ok, err := s.db.CanOpen(u, g.AppID); err != nil {
		return g, nil, err
	} else if !ok {
		return g, nil, store.ErrNotFound
	}
	return g, u, nil
}

// gateLet answers yes, and says who it is. Every header is always there, so a proxy replaces any that a visitor made up.
func (s *Server) gateLet(w http.ResponseWriter, u *store.User) error {
	m, err := s.claimsFor(u, []string{"email", "groups"})
	if err != nil {
		return err
	}
	email, _ := m["email"].(string)
	groups, _ := m["groups"].([]string)
	h := w.Header()
	h.Set("Remote-User", u.Username)
	h.Set("Remote-Name", u.Name)
	h.Set("Remote-Email", email)
	h.Set("Remote-Groups", strings.Join(groups, ","))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	return nil
}

func gateFailed(w http.ResponseWriter, err error) {
	slog.Error("could not check access", "err", err)
	http.Error(w, "see the ShakerAuth log", 500)
}

// gateCheck is for nginx, which wants a plain yes or no. The address is only taken from Host, which the proxy sets.
// Any forwarded one could have come from the visitor.
func (s *Server) gateCheck(w http.ResponseWriter, r *http.Request) {
	_, u, err := s.gateUser(r, r.Host)
	if errors.Is(err, store.ErrNotFound) {
		w.WriteHeader(401)
		return
	}
	if err == nil {
		err = s.gateLet(w, u)
	}
	if err != nil {
		gateFailed(w, err)
	}
}

// gateForward is for Caddy and Traefik. They set X-Forwarded-* themselves, and pass a no on to the browser.
func (s *Server) gateForward(w http.ResponseWriter, r *http.Request) {
	h := r.Header
	g, u, err := s.gateUser(r, h.Get("X-Forwarded-Host"))
	switch {
	case err == nil:
		if err = s.gateLet(w, u); err != nil {
			gateFailed(w, err)
		}
	case !errors.Is(err, store.ErrNotFound):
		gateFailed(w, err)
	case g == nil:
		http.Error(w, "This address isn't set up in ShakerAuth.", 403)
	case h.Get("X-Forwarded-Method") != "GET" || !isPageLoad(r):
		http.Error(w, "Sign in to continue.", 401)
	default:
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Location", g.Address()+"/.shakerauth/start?to="+localPath(r.Header.Get("X-Forwarded-Uri")))
		w.WriteHeader(http.StatusFound)
	}
}

// isPageLoad is false for a page's own requests, which can't show a sign-in page.
func isPageLoad(r *http.Request) bool {
	m := r.Header.Get("Sec-Fetch-Mode")
	return m == "" || m == "navigate"
}

// gateStart runs on the app's address. It marks this browser, so that only it can finish.
func (s *Server) gateStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Del("Strict-Transport-Security") // that's for the app's address to decide
	g, err := s.gateAt(r.Host)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		gateFailed(w, err)
		return
	}
	if !isPageLoad(r) {
		http.Error(w, "Sign in to continue.", 401)
		return
	}
	// Two tabs can be signing in at once, so they share it.
	try := ""
	if c, err := r.Cookie(gateCookie(g, "try")); err == nil && len(c.Value) == 43 {
		try = c.Value
	} else {
		try, _ = store.Token()
	}
	setGateCookie(w, g, "try", try, pendingTTL+codeTTL)
	// Proxies put the address here as it is, so everything after "to=" belongs to it.
	to, _ := strings.CutPrefix(r.URL.RawQuery, "to=")
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, s.cfg.URL+"/proxy/signin?"+url.Values{"app": {strconv.FormatInt(g.AppID, 10)}, "try": {hashOf(try)}, "to": {localPath(to)}}.Encode(), http.StatusFound)
}

// gateSignIn runs on our own address, where they're signed in.
func (s *Server) gateSignIn(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, _ := strconv.ParseInt(q.Get("app"), 10, 64)
	c := gateCode{appID: id, try: q.Get("try"), to: localPath(q.Get("to"))}
	if len(c.try) != 64 || len(c.to) > 8<<10 {
		refuse(w, r, "request")
		return
	}
	a := waiting{appID: id}
	a.still = func() string {
		if _, err := s.db.GateForApp(id); err != nil {
			return "client"
		}
		return ""
	}
	if why := a.still(); why != "" {
		refuse(w, r, why)
		return
	}
	a.deny = func(w http.ResponseWriter, r *http.Request, why string) { refuse(w, r, why) }
	a.answer = func(w http.ResponseWriter, r *http.Request, x *store.Session, u *store.User) bool {
		g, err := s.db.GateForApp(id)
		if err != nil {
			refuse(w, r, "client")
			return false
		}
		c := c
		c.session = x.Hash
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, g.Address()+"/.shakerauth/finish?code="+s.gate.add(c), http.StatusSeeOther)
		return true
	}
	s.enter(w, r, a)
}

// gateFinish is back on the app's address, to give it its cookie.
func (s *Server) gateFinish(w http.ResponseWriter, r *http.Request) {
	w.Header().Del("Strict-Transport-Security")
	w.Header().Set("Cache-Control", "no-store")
	g, err := s.gateAt(r.Host)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		gateFailed(w, err)
		return
	}
	c, ok := s.gate.spend(r.URL.Query().Get("code"))
	try, err := r.Cookie(gateCookie(g, "try"))
	if !ok || err != nil || c.appID != g.AppID || hashOf(try.Value) != c.try {
		// Going back to this page, or a link someone else made. Someone who's in already just carries on.
		if _, _, err := s.gateUser(r, r.Host); err == nil {
			http.Redirect(w, r, g.Address()+"/", http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, s.cfg.URL+"/problem#expired", http.StatusSeeOther)
		return
	}
	token, err := s.db.NewGateSession(g.AppID, c.session)
	if err != nil { // signed out in the last minute
		slog.Warn("could not open a protected app", "err", err)
		http.Redirect(w, r, s.cfg.URL+"/problem#expired", http.StatusSeeOther)
		return
	}
	setGateCookie(w, g, "app", token, store.SessionMax)
	w.Header().Set("Location", g.Address()+c.to)
	w.WriteHeader(http.StatusSeeOther)
}
