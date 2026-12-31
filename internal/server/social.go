package server

// Signing in with a Google or GitHub account that someone connected to theirs. Nobody gets an account this way, and an email
// address that matches means nothing: only the provider's own id for the account counts.

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"shakerauth/internal/store"
)

const socialTTL = 10 * time.Minute // time to choose an account there

// provider is where to send people, and how to find out who came back.
type provider struct {
	name  string
	auth  string // the page they sign in on
	token string // where a code becomes a token
	user  string // GitHub: says whose token it is
	scope string
}

var providers = map[string]provider{
	store.Google: {name: "Google", auth: "https://accounts.google.com/o/oauth2/v2/auth", token: "https://oauth2.googleapis.com/token", scope: "openid email"},
	store.GitHub: {name: "GitHub", auth: "https://github.com/login/oauth/authorize", token: "https://github.com/login/oauth/access_token", user: "https://api.github.com/user"},
}

// socialFlow is what has to still be true when they come back.
type socialFlow struct {
	provider               string
	state, nonce, verifier string
	userID                 int64  // connecting: who is signed in
	session                string // and in which session
}

// identity is an account at a provider.
type identity struct {
	subject string // never changes, unlike the rest
	name    string // to recognize it by
	email   string // Google: the mailbox it comes with
}

// askProvider doesn't follow redirects, so a code or secret only goes where it was meant to.
var askProvider = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Server) provider(r *http.Request) (string, provider, *store.Provider, error) {
	id := r.PathValue("provider")
	p, ok := s.providers[id]
	if !ok {
		return "", p, nil, store.ErrNotFound
	}
	c, err := s.db.Provider(id)
	if errors.Is(err, store.ErrNotFound) {
		return "", p, nil, bad("Signing in with " + p.name + " isn't available.")
	}
	return id, p, c, err
}

func (s *Server) returnURL(id string) string { return s.cfg.URL + "/signin/" + id }

// socialBegin gives the address to send someone to.
func (s *Server) socialBegin(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	return s.toProvider(r, w, socialFlow{})
}

func (s *Server) linkBegin(v *visit) (any, error) {
	return s.toProvider(v.Request, v.w, socialFlow{userID: v.user.ID, session: v.session.Hash})
}

func (s *Server) toProvider(r *http.Request, w http.ResponseWriter, f socialFlow) (any, error) {
	id, p, c, err := s.provider(r)
	if err != nil {
		return nil, err
	}
	f.provider = id
	f.state, _ = store.Token()
	f.verifier, _ = store.Token()
	sum := sha256.Sum256([]byte(f.verifier))
	q := url.Values{"client_id": {c.ClientID}, "redirect_uri": {s.returnURL(id)}, "response_type": {"code"}, "state": {f.state}, "prompt": {"select_account"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	if p.scope != "" {
		q.Set("scope", p.scope)
	}
	if id == store.Google {
		f.nonce, _ = store.Token()
		q.Set("nonce", f.nonce)
	} else {
		q.Set("allow_signup", "false")
	}
	return map[string]string{"url": p.auth + "?" + q.Encode()}, s.startFlow(w, flow{kind: "social", social: f})
}

// socialFinish is for both signing in and connecting. Which one it is was decided before they left.
func (s *Server) socialFinish(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Code, State string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	id, p, c, err := s.provider(r)
	if err != nil {
		return nil, err
	}
	f, err := s.takeFlow(r, w, "social", 0)
	if err != nil {
		return nil, err
	}
	x := f.social
	if x.provider != id || in.Code == "" || subtle.ConstantTimeCompare([]byte(in.State), []byte(x.state)) != 1 {
		return nil, bad("Sign-in with " + p.name + " didn't work. Try again.")
	}
	who, err := s.identify(r.Context(), id, p, c, x, in.Code)
	if err != nil {
		slog.Error("sign-in with a provider failed", "provider", id, "err", err)
		return nil, problem{502, "Sign-in with " + p.name + " didn't work. Try again, or ask an admin for help.", false}
	}
	if x.userID != 0 {
		return s.linkFinish(r, p, x, who)
	}
	u, err := s.db.UserByLink(id, who.subject)
	if errors.Is(err, store.ErrNotFound) {
		s.log(r, "Unknown", false, p.name, "Account not connected")
		return nil, problem{403, "This " + p.name + " account isn't connected. Sign in another way, then connect it in Account > Security.", false}
	} else if err != nil {
		return nil, err
	}
	if u.Disabled {
		s.log(r, u.Name, false, p.name, "Account disabled")
		return nil, problem{403, "This account is disabled. Contact an admin.", false}
	}
	via := ""
	if who.email != "" && sameMailbox(who.email, u.Email.Address) {
		via = store.Email // a code sent to that mailbox would prove nothing more
	}
	if !linkWorks(u, via) {
		s.log(r, u.Name, false, p.name, "Their account needs a second step")
		return nil, problem{403, "Your account needs a second step. Sign in with your passkey or password.", false}
	}
	if err := s.db.UsedLink(id, who.subject, who.name); err != nil {
		return nil, err
	}
	return s.secondStep(r, w, u, via, "", p.name)
}

// linkFinish is the second half of connecting. It has to be the same person, in the same session.
func (s *Server) linkFinish(r *http.Request, p provider, x socialFlow, who identity) (any, error) {
	session, u, err := s.who(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err != nil || u.ID != x.userID || session.Hash != x.session || !u.Ready() {
		return nil, problem{401, "Sign in to continue.", false} // the step is spent, so asking again can't work
	}
	err = s.db.AddLink(u.ID, x.provider, who.subject, who.name)
	if errors.Is(err, store.ErrLinked) {
		return nil, problem{409, "This " + p.name + " account is already connected to another account.", false}
	} else if err != nil {
		return nil, err
	}
	s.log(r, u.Name, true, "Account", "Connected a "+p.name+" account")
	return map[string]bool{"connected": true}, nil
}

func (s *Server) removeLink(v *visit) (any, error) {
	id := v.PathValue("provider")
	if err := s.db.RemoveLink(v.user.ID, id); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Disconnected a "+s.providers[id].name+" account")
	return nil, nil
}

// ---- asking the provider

func (s *Server) identify(ctx context.Context, id string, p provider, c *store.Provider, x socialFlow, code string) (identity, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {c.ClientID}, "client_secret": {c.Secret}, "code": {code},
		"redirect_uri": {s.returnURL(id)}, "code_verifier": {x.verifier}}
	r, err := http.NewRequestWithContext(ctx, "POST", p.token, strings.NewReader(form.Encode()))
	if err != nil {
		return identity{}, err
	}
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var t struct {
		IDToken string `json:"id_token"`
		Access  string `json:"access_token"`
		Error   string `json:"error"` // GitHub sends these with a 200
	}
	if err := fetchJSON(r, &t); err != nil {
		return identity{}, err
	}
	if t.Error != "" {
		return identity{}, fmt.Errorf("the token was refused: %.100q", t.Error)
	}
	if id == store.Google {
		return googleIdentity(t.IDToken, c.ClientID, x.nonce, time.Now())
	}
	if t.Access == "" {
		return identity{}, errors.New("no access token")
	}
	if r, err = http.NewRequestWithContext(ctx, "GET", p.user, nil); err != nil {
		return identity{}, err
	}
	r.Header.Set("Authorization", "Bearer "+t.Access)
	r.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	var u struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := fetchJSON(r, &u); err != nil {
		return identity{}, err
	}
	if u.ID <= 0 {
		return identity{}, errors.New("no user id")
	}
	return identity{subject: strconv.FormatInt(u.ID, 10), name: clip(u.Login)}, nil
}

func fetchJSON(r *http.Request, v any) error {
	r.Header.Set("Accept", "application/json")
	r.Header.Set("User-Agent", "ShakerAuth")
	res, err := askProvider.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		return err
	}
	if res.StatusCode != 200 {
		var why struct{ Error, Message string }
		_ = json.Unmarshal(b, &why) // only for the log
		return fmt.Errorf("%s answered %s: %.100q", r.URL.Host, res.Status, why.Error+why.Message)
	}
	return json.Unmarshal(b, v)
}

// googleIdentity reads an ID token. It came straight from Google's token endpoint over TLS, which stands in for checking its
// signature (OpenID Connect Core, 3.1.3.7, step 6). Everything it says about itself is still checked.
func googleIdentity(token, clientID, nonce string, now time.Time) (identity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return identity{}, errors.New("no ID token")
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return identity{}, err
	}
	var t struct {
		Iss, Sub, Aud, Azp, Nonce, Email string
		Exp, Iat                         int64
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return identity{}, err
	}
	switch {
	case !slices.Contains([]string{"https://accounts.google.com", "accounts.google.com"}, t.Iss):
		return identity{}, errors.New("the ID token has the wrong issuer")
	case t.Aud != clientID || t.Azp != "" && t.Azp != clientID:
		return identity{}, errors.New("the ID token is for another client")
	case now.Unix() >= t.Exp+60 || t.Iat > now.Unix()+300:
		return identity{}, errors.New("the ID token has expired, or this server's clock is wrong")
	case nonce == "" || subtle.ConstantTimeCompare([]byte(t.Nonce), []byte(nonce)) != 1:
		return identity{}, errors.New("the ID token has the wrong nonce")
	case t.Sub == "" || len(t.Sub) > 255:
		return identity{}, errors.New("the ID token has no subject")
	}
	return identity{subject: t.Sub, name: clip(t.Email), email: t.Email}, nil
}

func clip(n string) string {
	r := []rune(n)
	return string(r[:min(len(r), 254)])
}

// ---- setting it up

var clientIDRE = regexp.MustCompile(`^[\x21-\x7e]{1,255}$`)

func (s *Server) setProvider(v *visit) (any, error) {
	id := v.PathValue("provider")
	p, ok := s.providers[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	var in struct{ ClientID, Secret string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	c := store.Provider{ClientID: strings.TrimSpace(in.ClientID), Secret: strings.TrimSpace(in.Secret)}
	if !clientIDRE.MatchString(c.ClientID) {
		return nil, bad("Enter the client ID.")
	}
	if c.Secret == "" {
		old, err := s.db.Provider(id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err != nil || old.ClientID != c.ClientID {
			return nil, bad("Enter the client secret.")
		}
		c.Secret = old.Secret
	}
	if !clientIDRE.MatchString(c.Secret) {
		return nil, bad("Check the client secret.")
	}
	if err := s.db.SetProvider(id, &c); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed "+p.name+" sign-in settings")
	return nil, nil
}

func (s *Server) removeProvider(v *visit) (any, error) {
	id := v.PathValue("provider")
	p, ok := s.providers[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Removed "+p.name+" sign-in settings")
	return nil, s.db.RemoveProvider(id)
}

// ---- the last username

func (s *Server) lastCookie() string { return s.cookie() + "-last" }

// lastUsername is what this browser kept. It isn't looked up, or anyone could use it to find out which usernames exist.
func (s *Server) lastUsername(r *http.Request, w http.ResponseWriter) (string, error) {
	c, err := r.Cookie(s.lastCookie())
	if err != nil {
		return "", nil
	}
	on, err := s.db.RememberUsername()
	if err != nil {
		return "", err
	}
	if !on || !usernameRE.MatchString(c.Value) {
		s.setCookie(w, s.lastCookie(), "", 0)
		return "", nil
	}
	return c.Value, nil
}

func (s *Server) keepUsername(r *http.Request, w http.ResponseWriter, u *store.User) error {
	on, err := s.db.RememberUsername()
	if err != nil {
		return err
	}
	if on {
		s.setCookie(w, s.lastCookie(), u.Username, 365*24*time.Hour)
	} else if _, err := r.Cookie(s.lastCookie()); err == nil {
		s.setCookie(w, s.lastCookie(), "", 0)
	}
	return nil
}

// sameMailbox knows that Gmail ignores dots, and anything after a plus.
func sameMailbox(a, b string) bool {
	bare := func(x string) string {
		name, at, _ := strings.Cut(strings.ToLower(x), "@")
		if at == "gmail.com" || at == "googlemail.com" {
			name, _, _ = strings.Cut(name, "+")
			return strings.ReplaceAll(name, ".", "") + "@gmail.com"
		}
		return name + "@" + at
	}
	return bare(a) == bare(b)
}
