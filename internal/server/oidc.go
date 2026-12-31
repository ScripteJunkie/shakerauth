package server

// OpenID Connect, kept to the one flow apps need: authorization code, with a client secret
// and optional S256 PKCE. No implicit flow, no refresh tokens, no dynamic registration.

import (
	"crypto"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"shakerauth/internal/store"
)

const (
	codeTTL  = time.Minute
	tokenTTL = 10 * time.Minute
)

// ask is one app's request to sign someone in.
type ask struct {
	clientID, redirect, state, nonce, challenge string
	scopes                                      []string
}

type grant struct {
	ask
	userID   int64
	authTime int64
	expires  time.Time
	token    string // set once the code is spent
}

type access struct {
	userID  int64
	scopes  []string
	expires time.Time
}

// oidc state is short-lived and stays in memory: a restart only means signing in again.
type oidc struct {
	mu     sync.Mutex
	signer jose.Signer
	keys   jose.JSONWebKeySet
	codes  map[string]grant
	tokens map[string]access
}

func newOIDC(db *store.Store) (*oidc, error) {
	key, err := db.SigningKey()
	if err != nil {
		return nil, err
	}
	jwk := jose.JSONWebKey{Key: key, Algorithm: "RS256", Use: "sig"}
	print, err := jwk.Thumbprint(crypto.SHA256)
	if err != nil {
		return nil, err
	}
	jwk.KeyID = base64.RawURLEncoding.EncodeToString(print)
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jwk}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return nil, err
	}
	return &oidc{signer: signer, keys: jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk.Public()}},
		codes: map[string]grant{}, tokens: map[string]access{}}, nil
}

func (o *oidc) tidy() {
	o.mu.Lock()
	defer o.mu.Unlock()
	t := time.Now()
	for k, v := range o.codes {
		if t.After(v.expires.Add(tokenTTL)) { // spent codes stay a while, to notice replays
			delete(o.codes, k)
		}
	}
	for k, v := range o.tokens {
		if t.After(v.expires) {
			delete(o.tokens, k)
		}
	}
}

func (s *Server) discovery(w http.ResponseWriter, r *http.Request) {
	u := s.cfg.URL
	writeJSON(w, 200, map[string]any{
		"issuer": u, "authorization_endpoint": u + "/oauth/authorize", "token_endpoint": u + "/oauth/token",
		"userinfo_endpoint": u + "/oauth/userinfo", "jwks_uri": u + "/oauth/keys",
		"response_types_supported": []string{"code"}, "response_modes_supported": []string{"query"},
		"grant_types_supported": []string{"authorization_code"}, "subject_types_supported": []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"code_challenge_methods_supported":      []string{"S256"},
		"scopes_supported":                      []string{"openid", "profile", "email", "phone", "groups"},
		"claims_supported":                      []string{"sub", "name", "given_name", "family_name", "nickname", "preferred_username", "username", "email", "email_verified", "phone_number", "phone_number_verified", "groups", "auth_time"},
		"request_parameter_supported":           false, "request_uri_parameter_supported": false,
	})
}

func (s *Server) jwks(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.oidc.keys) }

// sameRedirect is an exact match, except that https://host and https://host/ are the same place.
func sameRedirect(a, b string) bool {
	if a == b {
		return true
	}
	bare := func(u string) (string, bool) {
		p, err := url.Parse(u)
		if err != nil || (p.Path != "" && p.Path != "/") || p.RawQuery != "" || p.ForceQuery || p.Fragment != "" {
			return "", false
		}
		return strings.TrimSuffix(u, "/"), true
	}
	x, ok1 := bare(a)
	y, ok2 := bare(b)
	return ok1 && ok2 && x == y
}

func back(w http.ResponseWriter, r *http.Request, a ask, extra url.Values) {
	u, err := url.Parse(a.redirect)
	if err != nil {
		http.Error(w, "bad redirect", 400)
		return
	}
	q := u.Query()
	for k, v := range extra {
		q[k] = v
	}
	if a.state != "" {
		q.Set("state", a.state)
	}
	u.RawQuery = q.Encode()
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

// refuse shows our own page: until the client and address check out, we must not send anyone anywhere.
func refuse(w http.ResponseWriter, r *http.Request, why string) {
	http.Redirect(w, r, "/problem#"+why, http.StatusSeeOther)
}

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	for _, v := range q {
		if len(v) > 1 {
			refuse(w, r, "request")
			return
		}
	}
	c, err := s.db.Client(q.Get("client_id"))
	if errors.Is(err, store.ErrNotFound) {
		refuse(w, r, "client")
		return
	} else if err != nil {
		slog.Error("sign-in request failed", "err", err)
		refuse(w, r, "server")
		return
	}
	a := ask{clientID: c.ID, redirect: q.Get("redirect_uri"), state: q.Get("state"), nonce: q.Get("nonce"),
		challenge: q.Get("code_challenge"), scopes: strings.Fields(q.Get("scope"))}
	if !allowed(c, a.redirect) {
		slog.Warn("sign-in refused: address not registered", "app", c.App, "redirect_uri", a.redirect)
		refuse(w, r, "redirect")
		return
	}
	fail := func(code, why string) {
		back(w, r, a, url.Values{"error": {code}, "error_description": {why}, "iss": {s.cfg.URL}})
	}
	prompt := strings.Fields(q.Get("prompt"))
	switch {
	case q.Has("request"):
		fail("request_not_supported", "request objects are not supported")
		return
	case q.Has("request_uri"):
		fail("request_uri_not_supported", "request_uri is not supported")
		return
	case q.Get("response_type") != "code":
		fail("unsupported_response_type", "use response_type=code")
		return
	case q.Has("response_mode") && q.Get("response_mode") != "query":
		fail("invalid_request", "use response_mode=query")
		return
	case !slices.Contains(a.scopes, "openid"):
		fail("invalid_scope", "the openid scope is required")
		return
	case (a.challenge == "") != (q.Get("code_challenge_method") == ""), a.challenge != "" && q.Get("code_challenge_method") != "S256", a.challenge != "" && len(a.challenge) != 43:
		fail("invalid_request", "PKCE must use S256")
		return
	case slices.Contains(prompt, "none") && len(prompt) > 1:
		fail("invalid_request", "prompt=none can't be combined")
		return
	}
	again := slices.Contains(prompt, "login")
	x, _, err := s.who(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("sign-in request failed", "err", err)
		fail("server_error", "see the server log")
		return
	}
	if v := q.Get("max_age"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			fail("invalid_request", "max_age must be a number of seconds")
			return
		}
		again = again || n == 0 || (x != nil && time.Now().Unix()-x.Created > n)
	}
	wait := waiting{appID: c.AppID, quiet: slices.Contains(prompt, "none")}
	if again && x != nil {
		wait.notSession = x.Hash
	}
	wait.still = func() string {
		// The address may have been removed while they were signing in.
		if c, err := s.db.Client(a.clientID); err != nil {
			return "client"
		} else if !allowed(c, a.redirect) {
			return "redirect"
		}
		return ""
	}
	wait.deny = func(w http.ResponseWriter, r *http.Request, why string) {
		code := map[string]string{"access": "access_denied", "signin": "login_required", "busy": "temporarily_unavailable"}[why]
		back(w, r, a, url.Values{"error": {code}, "iss": {s.cfg.URL}})
	}
	wait.answer = func(w http.ResponseWriter, r *http.Request, x *store.Session, u *store.User) bool {
		code, _ := store.Token()
		s.oidc.mu.Lock()
		s.oidc.codes[code] = grant{ask: a, userID: u.ID, authTime: x.Created, expires: time.Now().Add(codeTTL)}
		s.oidc.mu.Unlock()
		back(w, r, a, url.Values{"code": {code}, "iss": {s.cfg.URL}})
		return true
	}
	s.enter(w, r, wait)
}

func allowed(c *store.Client, redirect string) bool {
	return slices.ContainsFunc(c.Redirects, func(ok string) bool { return sameRedirect(ok, redirect) })
}

func tokenError(w http.ResponseWriter, status int, code, why string) {
	if status == 401 {
		w.Header().Set("WWW-Authenticate", `Basic realm="ShakerAuth"`)
	}
	writeJSON(w, status, map[string]string{"error": code, "error_description": why})
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		tokenError(w, 400, "invalid_request", "send a form")
		return
	}
	f := r.PostForm
	id, secret, basic := r.BasicAuth()
	if basic {
		var err1, err2 error
		id, err1 = url.QueryUnescape(id)
		secret, err2 = url.QueryUnescape(secret)
		if err1 != nil || err2 != nil || f.Has("client_secret") {
			tokenError(w, 400, "invalid_request", "send the client secret one way only")
			return
		}
	} else {
		id, secret = f.Get("client_id"), f.Get("client_secret")
	}
	c, err := s.db.Client(id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("token request failed", "err", err)
		tokenError(w, 500, "server_error", "see the server log")
		return
	}
	if err != nil || !c.SecretIs(secret) {
		slog.Warn("app gave a wrong client ID or secret", "client_id", id, "ip", s.ip(r))
		tokenError(w, 401, "invalid_client", "wrong client ID or secret")
		return
	}
	if f.Get("grant_type") != "authorization_code" {
		tokenError(w, 400, "unsupported_grant_type", "use authorization_code")
		return
	}
	token, _ := store.Token()
	g, ok := s.spend(f.Get("code"), c.ID, token)
	sum := sha256.Sum256([]byte(f.Get("code_verifier")))
	proof := base64.RawURLEncoding.EncodeToString(sum[:])
	switch {
	case !ok, f.Get("redirect_uri") != g.redirect,
		g.challenge == "" && f.Get("code_verifier") != "",
		g.challenge != "" && subtle.ConstantTimeCompare([]byte(proof), []byte(g.challenge)) != 1:
		tokenError(w, 400, "invalid_grant", "the code is wrong, used or expired")
		return
	}
	u, err := s.db.UserByID(g.userID)
	if err != nil || u.Disabled {
		tokenError(w, 400, "invalid_grant", "that account no longer exists")
		return
	}
	if ok, err := s.db.CanOpen(u, c.AppID); err != nil || !ok { // removed in the last minute
		tokenError(w, 400, "invalid_grant", "that person can't open this app")
		return
	}
	now := time.Now()
	hash := sha256.Sum256([]byte(token))
	claims, err := s.claimsFor(u, g.scopes)
	if err != nil {
		slog.Error("could not read groups", "err", err)
		tokenError(w, 500, "server_error", "see the server log")
		return
	}
	claims["auth_time"] = g.authTime
	claims["at_hash"] = base64.RawURLEncoding.EncodeToString(hash[:16])
	if g.nonce != "" {
		claims["nonce"] = g.nonce
	}
	idToken, err := jwt.Signed(s.oidc.signer).Claims(claims).Claims(jwt.Claims{Issuer: s.cfg.URL, Subject: subject(u), Audience: jwt.Audience{c.ID},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(tokenTTL))}).Serialize()
	if err != nil {
		slog.Error("could not sign token", "err", err)
		tokenError(w, 500, "server_error", "see the server log")
		return
	}
	s.oidc.mu.Lock()
	s.oidc.tokens[token] = access{u.ID, g.scopes, now.Add(tokenTTL)}
	s.oidc.mu.Unlock()
	writeJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": int(tokenTTL.Seconds()), "id_token": idToken, "scope": strings.Join(g.scopes, " ")})
}

// spend uses up a code. Seeing one twice means it leaked, so the token it produced is cancelled too.
func (s *Server) spend(code, clientID, token string) (grant, bool) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()
	g, ok := s.oidc.codes[code]
	if !ok || g.clientID != clientID {
		return grant{}, false
	}
	if g.token != "" {
		delete(s.oidc.tokens, g.token)
		return grant{}, false
	}
	g.token = token
	s.oidc.codes[code] = g
	return g, time.Now().Before(g.expires)
}

func subject(u *store.User) string {
	h := sha256.Sum256(u.Handle)
	return hex.EncodeToString(h[:16])
}

func (s *Server) claimsFor(u *store.User, scopes []string) (map[string]any, error) {
	m := map[string]any{}
	if slices.Contains(scopes, "profile") {
		m["name"], m["given_name"] = u.Name, u.FullName.First
		if u.FullName.Last != "" {
			m["family_name"] = u.FullName.Last
		}
		m["preferred_username"] = u.Username
		m["username"] = u.Username // some apps look for this name instead
	}
	if u.Nickname != "" && slices.Contains(scopes, "profile") {
		m["nickname"] = u.Nickname
	}
	// Some apps match accounts by email without looking at whether it's verified,
	// so an address that only its supposed owner vouches for isn't sent at all.
	if u.Email.State >= store.Vouched && slices.Contains(scopes, "email") {
		m["email"], m["email_verified"] = u.Email.Address, u.Email.State == store.Verified
	}
	if u.Phone.State >= store.Vouched && slices.Contains(scopes, "phone") {
		m["phone_number"], m["phone_number_verified"] = u.Phone.Address, u.Phone.State == store.Verified
	}
	if slices.Contains(scopes, "groups") {
		g, err := s.db.GroupKeys(u)
		if err != nil {
			return nil, err
		}
		m["groups"] = g
	}
	return m, nil
}

func (s *Server) userinfo(w http.ResponseWriter, r *http.Request) {
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.oidc.mu.Lock()
	t, ok := s.oidc.tokens[token]
	s.oidc.mu.Unlock()
	var u *store.User
	if ok && time.Now().Before(t.expires) {
		if u, _ = s.db.UserByID(t.userID); u != nil && u.Disabled {
			u = nil
		}
	}
	if u == nil {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeJSON(w, 401, map[string]string{"error": "invalid_token"})
		return
	}
	m, err := s.claimsFor(u, t.scopes)
	if err != nil {
		slog.Error("could not read groups", "err", err)
		writeJSON(w, 500, map[string]string{"error": "server_error"})
		return
	}
	m["sub"] = subject(u)
	writeJSON(w, 200, m)
}
