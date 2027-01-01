// Package server is the web side of ShakerAuth: pages, sign-in and the JSON API behind them.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"crypto/rand"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"shakerauth/internal/store"
)

type Config struct {
	URL     string         // public address, e.g. https://auth.example.com
	DataDir string         // where uploads live, next to the database
	Proxies []netip.Prefix // proxies whose X-Forwarded-For we believe
	Version string         // shown to admins
}

type Server struct {
	cfg       Config
	secure    bool
	db        *store.Store
	wa        *webauthn.WebAuthn
	static    map[string]asset
	logos     *logos
	setupCode string
	dummyHash string
	flows     flows
	perIP     *limiter
	perName   *limiter     // passwords by account and place, and codes by account
	perWide   *limiter     // passwords by account, from anywhere
	perDay    *limiter     // incorrect codes, by account
	perWait   *limiter     // sign-ins that apps ask for, by place
	peopleMu  sync.Mutex   // see inTurn
	perAsk    *limiter     // links asked for, by what was typed
	perSend   *limiter     // messages, by who gets them
	perIcon   *limiter     // pictures fetched and uploaded, by people who don't manage apps
	perPage   *limiter     // sign-in pages opened, which each get a passkey step ready
	sending   atomic.Int32 // messages on their way
	oidc      *oidc
	weather   weather
	stats     stats
	saml      *samlKey
	waits     waits
	gate      gate
	providers map[string]provider  // Google and GitHub: tests use their own
	glyphs    map[string][2]string // Lucide icons: name to drawing and search words
}

type asset struct {
	body       []byte
	kind, etag string
}

// CheckURL explains, in plain words, why an address can't work.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("SHAKER_URL must look like https://auth.example.com, not %q", raw)
	}
	if net.ParseIP(u.Hostname()) != nil {
		return nil, errors.New("SHAKER_URL needs a name, not an IP address: browsers don't allow passkeys on IP addresses")
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" {
		return nil, errors.New("SHAKER_URL must start with https:// unless it is localhost: browsers only allow passkeys over HTTPS")
	}
	return u, nil
}

func New(cfg Config, db *store.Store, static fs.FS) (*Server, error) {
	u, err := CheckURL(cfg.URL)
	if err != nil {
		return nil, err
	}
	cfg.URL = u.Scheme + "://" + strings.ToLower(u.Host)
	wa, err := webauthn.New(&webauthn.Config{
		RPID: strings.ToLower(u.Hostname()), RPDisplayName: "ShakerAuth", RPOrigins: []string{cfg.URL},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired},
	})
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, secure: u.Scheme == "https", db: db, wa: wa, providers: providers, static: map[string]asset{}, logos: newLogos(filepath.Join(cfg.DataDir, "logos")),
		dummyHash: hashPassword("no such account"), flows: flows{m: map[string]flow{}},
		perIP: newLimiter(30, 5*time.Minute), perName: newLimiter(10, 5*time.Minute), perWide: newLimiter(100, 5*time.Minute), perDay: newLimiter(20, 24*time.Hour), perWait: newLimiter(120, 5*time.Minute), perAsk: newLimiter(5, 15*time.Minute), perSend: newLimiter(6, 15*time.Minute), perIcon: newLimiter(60, 15*time.Minute), perPage: newLimiter(60, 5*time.Minute)}
	err = fs.WalkDir(static, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(static, p)
		if err != nil {
			return err
		}
		kind := mime.TypeByExtension(path.Ext(p))
		switch path.Ext(p) { // don't depend on the host's mime table
		case ".js":
			kind = "text/javascript; charset=utf-8"
		case ".woff2":
			kind = "font/woff2"
		case ".svg":
			kind = "image/svg+xml"
		}
		h := sha256.Sum256(b)
		s.static["/"+p] = asset{b, kind, `"` + hex.EncodeToString(h[:8]) + `"`}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := s.static["/app.js"]; !ok {
		return nil, errors.New("the pages weren't built into this program: build it with \"make\"")
	}
	if err := json.Unmarshal(s.static["/lucide.json"].body, &s.glyphs); err != nil {
		return nil, fmt.Errorf("read built-in icons: %w", err)
	}
	if s.oidc, err = newOIDC(db); err != nil {
		return nil, err
	}
	if s.saml, err = newSAML(db); err != nil {
		return nil, err
	}
	done, err := db.SetupDone()
	if err != nil {
		return nil, err
	}
	if !done {
		b := make([]byte, 10)
		rand.Read(b)
		s.setupCode = base32.StdEncoding.EncodeToString(b)
	}
	return s, nil
}

// SetupCode is empty once an admin exists.
func (s *Server) SetupCode() string { return s.setupCode }
func (s *Server) URL() string       { return s.cfg.URL }

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	api := func(pattern string, h func(*http.Request, http.ResponseWriter) (any, error)) {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { s.reply(w, r, h) })
	}
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.Ping(); err != nil {
			slog.Error("health check failed", "err", err)
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	api("GET /api/state", s.state)
	api("POST /api/setup", s.setup)
	api("POST /api/recover", s.recover)
	api("POST /api/login/passkey/begin", s.passkeyLoginBegin)
	api("POST /api/login/passkey/finish", s.passkeyLoginFinish)
	api("POST /api/login/password", s.passwordLogin)
	api("POST /api/login/code", s.codeLogin)
	api("POST /api/login/code/send", s.sendCode)
	api("POST /api/login/forgot", s.askLink(store.ResetLink))
	api("POST /api/login/email", s.askLink(store.SignInLink))
	api("POST /api/login/link", s.useLink)
	api("POST /api/login/{provider}/begin", s.socialBegin)
	api("POST /api/login/{provider}/finish", s.socialFinish)
	api("POST /api/logout", s.logout)

	api("GET /api/people", s.can(manage, s.people))
	api("POST /api/people", s.canNow(people, s.addPerson))
	api("PUT /api/people/{id}", s.canNow(people, s.inTurn(s.savePerson)))
	api("DELETE /api/people/{id}", s.canNow(people, s.inTurn(s.removePerson)))
	api("POST /api/people/{id}/link", s.canNow(people, s.personLink))
	api("POST /api/people/{id}/send", s.canNow(people, s.personSend))
	api("POST /api/people/{id}/signout", s.canNow(people, s.signOutPerson))
	api("PUT /api/people/{id}/groups", s.canNow(people, s.inTurn(s.setPersonGroups)))
	api("PUT /api/people/{id}/apps", s.canNow(apps, s.setPersonApps))
	api("GET /api/groups", s.can(manage, s.groups))
	api("POST /api/groups", s.canNow(people, s.addGroup))
	api("PUT /api/groups/{id}", s.canNow(people, s.saveGroup))
	api("PUT /api/groups/{id}/people", s.canNow(people, s.inTurn(s.setGroupPeople)))
	api("PUT /api/groups/{id}/apps", s.canNow(apps, s.setGroupApps))
	api("DELETE /api/groups/{id}", s.canNow(people, s.removeGroup))
	api("GET /api/settings", s.can(settings, s.getSettings))
	api("PUT /api/settings", s.canNow(settings, s.setSettings))
	api("PUT /api/settings/mail", s.canNow(settings, s.setMail))
	api("DELETE /api/settings/mail", s.canNow(settings, s.removeMail))
	api("POST /api/settings/mail/test", s.canNow(settings, s.testSending(store.Email)))
	api("PUT /api/settings/texts", s.canNow(settings, s.setTexts))
	api("DELETE /api/settings/texts", s.canNow(settings, s.removeTexts))
	api("POST /api/settings/texts/test", s.canNow(settings, s.testSending(store.Phone)))
	api("PUT /api/settings/providers/{provider}", s.canNow(settings, s.setProvider))
	api("DELETE /api/settings/providers/{provider}", s.canNow(settings, s.removeProvider))
	api("POST /api/images", s.user(s.iconLimit(s.addImage)))
	api("POST /api/site-icon", s.user(s.iconLimit(s.siteIcon)))
	m.HandleFunc("GET /api/images/{id}", s.image)

	api("GET /api/account", s.anyUser(s.account))
	api("GET /api/account/fresh", s.anyUser(func(v *visit) (any, error) { return nil, freshFor(v, 5*time.Minute) }))
	api("PUT /api/account", s.user(s.saveAccount))
	api("PUT /api/account/contact/{channel}", s.contactUser(s.setAddress))
	api("POST /api/account/contact/{channel}/verify", s.contactUser(s.verifyAddress))
	api("DELETE /api/account/contact/{channel}", s.contactUser(s.removeAddress))
	api("PUT /api/account/contact/{channel}/codes", s.contactUser(s.setAddressCodes))
	api("POST /api/account/passkeys/begin", s.recent(s.addPasskeyBegin))
	api("POST /api/account/passkeys/finish", s.recent(s.addPasskeyFinish))
	api("DELETE /api/account/passkeys/{id}", s.recent(s.removePasskey))
	api("PUT /api/account/password", s.recent(s.setPassword))
	api("POST /api/account/code/begin", s.recent(s.codeBegin))
	api("POST /api/account/code/finish", s.recent(s.codeFinish))
	api("DELETE /api/account/code", s.recent(s.removeCode))
	api("DELETE /api/account/password", s.recent(s.removePassword))
	api("POST /api/account/code/backup", s.contactUser(s.backupCodes))
	api("POST /api/account/links/{provider}", s.contactUser(s.linkBegin))
	api("DELETE /api/account/links/{provider}", s.contactUser(s.removeLink))
	api("POST /api/account/passkeys/offered", s.user(func(v *visit) (any, error) { return nil, s.db.PasskeyOffered(v.user.ID) }))
	api("DELETE /api/account/sessions", s.anyUser(s.endOthers))

	api("GET /api/apps", s.user(s.listApps))
	api("POST /api/account/apps", s.user(s.addOwn))
	api("PUT /api/account/apps/{id}", s.user(s.saveOwn))
	api("DELETE /api/account/apps/{id}", s.user(s.removeOwn))
	api("POST /api/apps", s.can(apps, s.addApp))
	api("PUT /api/apps/{id}/access", s.canNow(apps, s.setAppAccess))
	api("GET /api/admin/apps", s.can(manage, s.allApps))
	api("PUT /api/apps/{id}", s.can(apps, s.saveApp))
	api("DELETE /api/apps/{id}", s.can(apps, s.removeApp))
	api("GET /api/apps/{id}/sso", s.can(apps, s.getSSO))
	api("POST /api/apps/{id}/sso", s.canNow(apps, s.addSSO))
	api("PUT /api/apps/{id}/sso", s.canNow(apps, s.saveSSO))
	api("DELETE /api/apps/{id}/sso", s.canNow(apps, s.removeSSO))
	api("POST /api/apps/{id}/sso/secret", s.canNow(apps, s.newSecret))
	api("GET /api/apps/{id}/connection", s.can(apps, s.getConnection))
	api("PUT /api/apps/{id}/connection", s.can(apps, s.setConnection))
	api("DELETE /api/apps/{id}/connection", s.can(apps, s.removeConnection))
	api("GET /api/connectors", s.can(apps, func(*visit) (any, error) { return connectors, nil }))
	api("POST /api/apps/{id}/connection/try", s.can(apps, s.tryPath))
	api("PUT /api/apps/{id}/fields", s.can(apps, s.setFields))
	api("GET /api/apps/{id}/stats", s.user(s.appStats))
	api("GET /api/status", s.can(apps, s.status))
	api("GET /api/cities", s.user(s.findCities))
	api("GET /api/waiting/{id}", s.waitingApp)
	m.HandleFunc("GET /.well-known/openid-configuration", s.discovery)
	m.HandleFunc("GET /oauth/keys", s.jwks)
	m.HandleFunc("GET /oauth/authorize", s.authorize)
	m.HandleFunc("GET /signin/resume", s.resume)
	m.HandleFunc("GET /saml/metadata", s.samlMetadata)
	m.HandleFunc("GET /saml/certificate", s.samlCertificate)
	m.HandleFunc("GET /saml/sso", s.samlSignIn)
	m.HandleFunc("POST /saml/sso", s.samlSignIn)
	m.HandleFunc("GET /proxy/signin", s.gateSignIn)
	m.HandleFunc("GET /.shakerauth/check", s.gateCheck)
	m.HandleFunc("GET /.shakerauth/forward", s.gateForward)
	m.HandleFunc("GET /.shakerauth/start", s.gateStart)
	m.HandleFunc("GET /.shakerauth/finish", s.gateFinish)
	m.HandleFunc("/.shakerauth/", http.NotFound)
	m.HandleFunc("POST /oauth/token", s.token)
	m.HandleFunc("GET /oauth/userinfo", s.userinfo)
	m.HandleFunc("POST /oauth/userinfo", s.userinfo)
	api("GET /api/events", s.can(settings, s.events))
	api("PUT /api/prefs", s.user(s.setPrefs))
	api("PUT /api/layout", s.user(s.setLayout))
	api("GET /api/places", s.user(s.places))
	api("GET /api/weather", s.user(s.forecast))
	api("POST /api/wallpaper", s.user(s.setWallpaper))
	m.HandleFunc("GET /api/wallpaper", s.wallpaper)
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, map[string]string{"error": "No such address."})
	})
	m.HandleFunc("GET /icons/{file}", s.logo)
	m.HandleFunc("/", s.page)

	// Behind a proxy the Host header may differ from what the browser sees, so trust our own address by name.
	csrf := http.NewCrossOriginProtection()
	if err := csrf.AddTrustedOrigin(s.cfg.URL); err != nil {
		panic(err) // cfg.URL was validated in New
	}
	csrf.AddInsecureBypassPattern("POST /saml/sso") // apps send people here from their own address
	return headers(s.secure, csrf.Handler(m))
}

func headers(secure bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if secure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// page serves a built-in file, or the app itself for any other address.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	a, ok := s.static[r.URL.Path]
	if !ok {
		if path.Ext(r.URL.Path) != "" {
			http.NotFound(w, r)
			return
		}
		a = s.static["/index.html"]
	}
	w.Header().Set("Content-Type", a.kind)
	w.Header().Set("ETag", a.etag)
	w.Header().Set("Cache-Control", "no-cache") // always revalidate, so upgrades show at once
	for _, dir := range []string{"/fonts/", "/planets/", "/sky/", "/wallpapers/"} {
		if ok && strings.HasPrefix(r.URL.Path, dir) {
			w.Header().Set("Cache-Control", "public, max-age=86400") // these hardly ever change
		}
	}
	if r.Header.Get("If-None-Match") == a.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write(a.body)
}

// ---- replies

type problem struct {
	status int
	msg    string
	reauth bool
}

func (p problem) Error() string { return p.msg }

var notUnderstood = bad("That request wasn't understood. Reload the page and try again.")

func bad(msg string) error { return problem{status: 400, msg: msg} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request, h func(*http.Request, http.ResponseWriter) (any, error)) {
	if r.Method != "GET" && r.URL.Path != "/api/wallpaper" && r.URL.Path != "/api/images" {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	}
	v, err := h(r, w)
	var p problem
	switch {
	case err == nil:
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		writeJSON(w, 200, v)
	case errors.As(err, &p):
		writeJSON(w, p.status, map[string]any{"error": p.msg, "reauth": p.reauth})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, 404, map[string]string{"error": "That no longer exists."})
	case errors.Is(err, store.ErrLastMethod):
		writeJSON(w, 409, map[string]string{"error": "You need a password or a passkey to sign in. Add another first."})
	case errors.Is(err, store.ErrTaken):
		writeJSON(w, 409, map[string]string{"error": "Someone already has that username."})
	case errors.Is(err, store.ErrEmailTaken):
		writeJSON(w, 409, map[string]string{"error": "Someone already uses that email address."})
	case errors.Is(err, store.ErrOnlyCode):
		writeJSON(w, 400, map[string]string{"error": "Two-factor authentication is required for your account. Set up another way first."})
	case errors.Is(err, store.ErrGroupTaken):
		writeJSON(w, 409, map[string]string{"error": "A group with that name already exists."})
	case errors.Is(err, store.ErrReserved):
		writeJSON(w, 400, map[string]string{"error": "That name is reserved for a built-in group."})
	case errors.Is(err, store.ErrBuiltin):
		writeJSON(w, 400, map[string]string{"error": "Built-in groups can't be changed."})
	case errors.Is(err, store.ErrHasRole):
		writeJSON(w, 403, map[string]string{"error": "Only admins can change groups for people with an admin role."})
	case errors.Is(err, store.ErrLastAdmin):
		writeJSON(w, 409, map[string]string{"error": "ShakerAuth needs at least one admin who can sign in."})
	case errors.Is(err, store.ErrChanged):
		writeJSON(w, 409, map[string]string{"error": "That account just changed. Reload the page and try again."})
	case errors.Is(err, store.ErrOff):
		writeJSON(w, 409, map[string]string{"error": "That account is disabled. Enable it first."})
	default:
		slog.Error("request failed", "path", r.URL.Path, "err", err)
		writeJSON(w, 500, map[string]string{"error": "Something went wrong on the server. The log has the details."})
	}
}

func read(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return notUnderstood
	}
	return nil
}

// ---- who is asking

type visit struct {
	*http.Request
	w       http.ResponseWriter
	user    *store.User
	session *store.Session
}
type handler func(*visit) (any, error)

func (s *Server) cookie() string {
	if s.secure {
		return "__Host-shakerauth"
	}
	return "shakerauth"
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, age time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: int(age.Seconds())}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) who(r *http.Request) (*store.Session, *store.User, error) {
	c, err := r.Cookie(s.cookie())
	if err != nil {
		return nil, nil, store.ErrNotFound
	}
	return s.db.Session(c.Value)
}

// anyUser also lets in someone who is still choosing their first way to sign in.
func (s *Server) anyUser(h handler) func(*http.Request, http.ResponseWriter) (any, error) {
	return func(r *http.Request, w http.ResponseWriter) (any, error) {
		x, u, err := s.who(r)
		if errors.Is(err, store.ErrNotFound) {
			return nil, problem{401, "Sign in to continue.", true}
		} else if err != nil {
			return nil, err
		}
		return h(&visit{r, w, u, x})
	}
}

func (s *Server) user(h handler) func(*http.Request, http.ResponseWriter) (any, error) {
	return s.anyUser(func(v *visit) (any, error) {
		if !v.user.Enrolled() {
			return nil, problem{403, "Finish setting up your account first.", false}
		}
		if v.user.NeedsCode() {
			return nil, problem{403, "Set up two-factor authentication first.", false}
		}
		return h(v)
	})
}

// What a role allows. manage is for lists that anyone who manages something needs to see.
var (
	apps     = (*store.User).CanApps
	people   = (*store.User).CanPeople
	settings = (*store.User).CanSettings
	manage   = func(u *store.User) bool { return u.CanApps() || u.CanPeople() }
)

// can checks the role as it is now, not as it was at sign-in.
func (s *Server) can(allowed func(*store.User) bool, h handler) func(*http.Request, http.ResponseWriter) (any, error) {
	return s.user(func(v *visit) (any, error) {
		if !allowed(v.user) {
			return nil, problem{403, "You don't have permission to do that.", false}
		}
		return h(v)
	})
}

func fresh(v *visit) error { return freshFor(v, 0) }

// freshFor also leaves time to fill in a form before it's sent.
func freshFor(v *visit, more time.Duration) error {
	if time.Since(time.Unix(v.session.Created, 0))+more > 15*time.Minute {
		return problem{403, "Confirm it's you to continue.", true}
	}
	return nil
}

// recent guards changes to how someone signs in: a stolen, idle session can't lock them out.
func (s *Server) recent(h handler) func(*http.Request, http.ResponseWriter) (any, error) {
	return s.anyUser(func(v *visit) (any, error) {
		if err := fresh(v); err != nil {
			return nil, err
		}
		return h(v)
	})
}

// contactUser is recent, but only for accounts that are fully set up.
func (s *Server) contactUser(h handler) func(*http.Request, http.ResponseWriter) (any, error) {
	return s.can(func(*store.User) bool { return true }, func(v *visit) (any, error) {
		if err := fresh(v); err != nil {
			return nil, err
		}
		return h(v)
	})
}

// canNow is for changes to people's access, where an old session isn't proof enough.
func (s *Server) canNow(allowed func(*store.User) bool, h handler) func(*http.Request, http.ResponseWriter) (any, error) {
	return s.can(allowed, func(v *visit) (any, error) {
		if err := fresh(v); err != nil {
			return nil, err
		}
		return h(v)
	})
}

// ip is the visitor's address. Forwarded headers count only when they come from a trusted proxy.
func (s *Server) ip(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	trusted := func(a string) bool {
		ip, err := netip.ParseAddr(a)
		if err != nil {
			return false
		}
		for _, p := range s.cfg.Proxies {
			if p.Contains(ip.Unmap()) {
				return true
			}
		}
		return false
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(hops) - 1; i >= 0 && trusted(host); i-- {
		h := strings.TrimSpace(hops[i])
		if _, err := netip.ParseAddr(h); err != nil {
			break
		}
		host = h
	}
	return host
}

// place is where a visitor is, for counting. One IPv6 connection has at least a /64 to itself, so that's one place.
func (s *Server) place(r *http.Request) string {
	host := s.ip(r)
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	if ip = ip.Unmap().WithZone(""); ip.Is6() {
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}

// ---- short-lived state between the two halves of a passkey or password step

type flow struct {
	kind    string
	userID  int64
	wa      webauthn.SessionData
	secret  string
	codeFor int64 // who is halfway through signing in with a password and code
	expires time.Time

	via, link string // the link that was the first step: the channel it came by, and its kind

	method  string // where the code went: email or phone
	address string // the one being verified
	hash    string // of the code
	sentAt  time.Time
	tries   int

	social socialFlow
}
type flows struct {
	mu   sync.Mutex
	m    map[string]flow
	open int // how many of them anyone could have started
}

// anyone says whether a kind of flow starts before someone has shown who they are.
func (f flow) anyone() bool { return f.kind == "login" || f.kind == "social" && f.social.userID == 0 }

// drop needs the lock.
func (l *flows) drop(k string) {
	if f, ok := l.m[k]; ok {
		if f.anyone() {
			l.open--
		}
		delete(l.m, k)
	}
}

const flowTTL = 5 * time.Minute

// Every sign-in page has a passkey step waiting, so it has a cookie of its own and can't replace a step someone is in the middle of.
func (s *Server) stepCookie(kind string) string {
	switch kind {
	case "login":
		return s.cookie() + "-passkey"
	case "address", "new code", "passkey":
		return s.cookie() + "-change" // so confirming who they are halfway doesn't lose it
	}
	return s.cookie() + "-step"
}

func (s *Server) startFlow(w http.ResponseWriter, f flow) error {
	token, _ := store.Token()
	s.flows.mu.Lock()
	defer s.flows.mu.Unlock()
	// Too many open pages mustn't get in the way of someone who is halfway through signing in.
	if f.anyone() {
		if s.flows.open >= 5000 {
			for k, x := range s.flows.m {
				if x.anyone() {
					s.flows.drop(k)
					break
				}
			}
		}
		s.flows.open++
	} else if len(s.flows.m)-s.flows.open >= 5000 {
		return problem{429, "Too many sign-ins at once. Try again in a few minutes.", false}
	}
	ttl := flowTTL
	if f.hash != "" {
		ttl = sentCodeTTL // messages can take a while
	}
	if f.kind == "social" {
		ttl = socialTTL
	}
	f.expires = time.Now().Add(ttl)
	s.flows.m[token] = f
	s.setCookie(w, s.stepCookie(f.kind), token, ttl)
	return nil
}

// takeFlow can succeed only once for each flow, which stops replays.
func (s *Server) takeFlow(r *http.Request, w http.ResponseWriter, kind string, userID int64) (flow, error) {
	expired := bad("That took too long. Try again.")
	c, err := r.Cookie(s.stepCookie(kind))
	if err != nil {
		return flow{}, expired
	}
	s.setCookie(w, s.stepCookie(kind), "", 0)
	s.flows.mu.Lock()
	defer s.flows.mu.Unlock()
	f, ok := s.flows.m[c.Value]
	s.flows.drop(c.Value)
	if !ok || f.kind != kind || f.userID != userID || time.Now().After(f.expires) {
		return flow{}, expired
	}
	return f, nil
}

// Tidy runs until ctx ends, clearing out what has expired.
func (s *Server) Tidy(ctx context.Context) {
	quick, slow := time.NewTicker(time.Minute), time.NewTicker(time.Hour)
	defer quick.Stop()
	defer slow.Stop()
	clean := func() {
		if err := s.db.Tidy(); err != nil {
			slog.Error("tidy failed", "err", err)
		}
	}
	clean()
	for {
		select {
		case <-ctx.Done():
			return
		case <-slow.C:
			clean()
		case <-quick.C:
			s.oidc.tidy()
			s.waits.tidy()
			s.gate.tidy()
			for _, l := range []*limiter{s.perIP, s.perName, s.perWide, s.perDay, s.perWait, s.perAsk, s.perSend, s.perIcon, s.perPage} {
				l.tidy()
			}
			s.flows.mu.Lock()
			for k, f := range s.flows.m {
				if time.Now().After(f.expires) {
					s.flows.drop(k)
				}
			}
			s.flows.mu.Unlock()
		}
	}
}
