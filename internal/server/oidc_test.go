package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	coreoidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const app = "https://pve.example.com:8006"

// rig is a signed-in admin, an app with single sign-on, and an independent OIDC client standing in for it.
type rig struct {
	*client
	s        *Server
	ctx      context.Context
	conf     oauth2.Config
	provider *coreoidc.Provider
}

func newRig(t *testing.T) (*rig, func() *client) {
	s, _, open := start(t)
	c := open()
	enrolled(t, s, c)
	s.cfg.URL = c.base // the issuer must match where the client finds us
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c.do("POST", "/api/apps", m{"name": "Proxmox VE", "url": app, "icon": "proxmox", "groups": []int{2}}, 200)
	out := c.do("POST", "/api/apps/1/sso", m{"type": "oidc", "redirects": []string{app, "https://pve2.example.com:8006"}}, 200)
	ctx := context.Background()
	p, err := coreoidc.NewProvider(ctx, c.base)
	if err != nil {
		t.Fatal(err)
	}
	return &rig{c, s, ctx, oauth2.Config{ClientID: out["clientId"].(string), ClientSecret: out["secret"].(string), Endpoint: p.Endpoint(), RedirectURL: app, Scopes: []string{"openid", "profile", "email", "groups"}}, p}, open
}

func (r *rig) visit(c *client, u string) *url.URL {
	r.t.Helper()
	res, err := c.Get(u)
	if err != nil {
		r.t.Fatal(err)
	}
	res.Body.Close()
	l, err := res.Location()
	if err != nil {
		r.t.Fatalf("no redirect, got %d", res.StatusCode)
	}
	return l
}

func TestSingleSignOn(t *testing.T) {
	for name, style := range map[string]oauth2.AuthStyle{"basic": oauth2.AuthStyleInHeader, "post": oauth2.AuthStyleInParams} {
		t.Run(name, func(t *testing.T) {
			r, _ := newRig(t)
			r.conf.Endpoint.AuthStyle = style
			v := oauth2.GenerateVerifier()
			l := r.visit(r.client, r.conf.AuthCodeURL("st&te", oauth2.S256ChallengeOption(v), coreoidc.Nonce("n1")))
			if l.Host != "pve.example.com:8006" || l.Query().Get("state") != "st&te" {
				t.Fatalf("sent to %s", l)
			}
			tok, err := r.conf.Exchange(r.ctx, l.Query().Get("code"), oauth2.VerifierOption(v))
			if err != nil {
				t.Fatal(err)
			}
			raw, _ := tok.Extra("id_token").(string)
			id, err := r.provider.Verifier(&coreoidc.Config{ClientID: "proxmox-ve"}).Verify(r.ctx, raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := id.VerifyAccessToken(tok.AccessToken); err != nil {
				t.Fatal(err)
			}
			var got struct {
				Username string `json:"preferred_username"`
				Alias    string `json:"username"`
				Groups   []string
			}
			if err := id.Claims(&got); err != nil {
				t.Fatal(err)
			}
			if got.Username != "ada" || got.Alias != "ada" || len(got.Groups) != 1 || id.Nonce != "n1" {
				t.Fatalf("claims: %+v nonce %q", got, id.Nonce)
			}
			info, err := r.provider.UserInfo(r.ctx, oauth2.StaticTokenSource(tok))
			if err != nil || info.Subject != id.Subject {
				t.Fatalf("userinfo: %v %v", info, err)
			}
			// Using the code again fails, and cancels the token it gave out.
			if _, err := r.conf.Exchange(r.ctx, l.Query().Get("code"), oauth2.VerifierOption(v)); err == nil {
				t.Fatal("code worked twice")
			}
			if _, err := r.provider.UserInfo(r.ctx, oauth2.StaticTokenSource(tok)); err == nil {
				t.Fatal("token survived a replayed code")
			}
		})
	}
}

func TestExchangeRefusals(t *testing.T) {
	r, _ := newRig(t)
	v := oauth2.GenerateVerifier()
	get := func(opts ...oauth2.AuthCodeOption) string {
		return r.visit(r.client, r.conf.AuthCodeURL("s", opts...)).Query().Get("code")
	}
	pkce := oauth2.S256ChallengeOption(v)
	if _, err := r.conf.Exchange(r.ctx, get(pkce)); err == nil {
		t.Error("worked without the PKCE verifier")
	}
	if _, err := r.conf.Exchange(r.ctx, get(pkce), oauth2.VerifierOption(oauth2.GenerateVerifier())); err == nil {
		t.Error("worked with the wrong PKCE verifier")
	}
	if _, err := r.conf.Exchange(r.ctx, get(), oauth2.VerifierOption(v)); err == nil {
		t.Error("PKCE could be stripped from the request")
	}
	other := r.conf
	other.RedirectURL = "https://pve2.example.com:8006"
	if _, err := other.Exchange(r.ctx, get(pkce), oauth2.VerifierOption(v)); err == nil {
		t.Error("worked with a different address")
	}
	wrong := r.conf
	wrong.ClientSecret = "nope"
	if _, err := wrong.Exchange(r.ctx, get(pkce), oauth2.VerifierOption(v)); err == nil {
		t.Error("worked with the wrong secret")
	}
	// A code for one app is useless to another.
	r.do("POST", "/api/apps", m{"name": "Other", "url": "https://other.example.com", "icon": "gitea", "groups": []int{2}}, 200)
	o := r.do("POST", "/api/apps/2/sso", m{"type": "oidc", "redirects": []string{app}}, 200)
	other = r.conf
	other.ClientID, other.ClientSecret = o["clientId"].(string), o["secret"].(string)
	if _, err := other.Exchange(r.ctx, get(pkce), oauth2.VerifierOption(v)); err == nil {
		t.Error("another app could spend the code")
	}
	// Expired codes fail.
	code := get()
	r.s.oidc.mu.Lock()
	g := r.s.oidc.codes[code]
	g.expires = time.Now().Add(-time.Second)
	r.s.oidc.codes[code] = g
	r.s.oidc.mu.Unlock()
	if _, err := r.conf.Exchange(r.ctx, code); err == nil {
		t.Error("expired code worked")
	}
}

func TestAuthorizeRefusals(t *testing.T) {
	r, open := newRig(t)
	set := oauth2.SetAuthURLParam
	for _, bad := range []string{"https://evil.example", app + ".evil.example", app + "/extra", app + "/?x=1", "https://PVE.example.com:8006@evil.example", ""} {
		if l := r.visit(r.client, r.conf.AuthCodeURL("s", set("redirect_uri", bad))); l.Path != "/problem" || l.Host != strings.TrimPrefix(r.base, "http://") {
			t.Errorf("%q: sent to %s", bad, l)
		}
	}
	if l := r.visit(r.client, r.conf.AuthCodeURL("s", set("client_id", "who"))); l.Path != "/problem" {
		t.Errorf("unknown app: %s", l)
	}
	if l := r.visit(r.client, r.conf.AuthCodeURL("s", set("redirect_uri", app+"/"))); l.Query().Get("code") == "" {
		t.Errorf("trailing slash should be fine: %s", l)
	}
	for want, o := range map[string]oauth2.AuthCodeOption{"unsupported_response_type": set("response_type", "token"), "invalid_scope": set("scope", "profile"),
		"invalid_request": set("code_challenge", strings.Repeat("a", 43)), "request_not_supported": set("request", "x")} {
		if l := r.visit(r.client, r.conf.AuthCodeURL("s", o)); l.Query().Get("error") != want || l.Query().Get("code") != "" {
			t.Errorf("want %s: %s", want, l)
		}
	}
	out := open()
	out.CheckRedirect = r.CheckRedirect
	if l := r.visit(out, r.conf.AuthCodeURL("s", set("prompt", "none"))); l.Query().Get("error") != "login_required" {
		t.Errorf("prompt=none signed out: %s", l)
	}
}

func TestSignInThenReturnToApp(t *testing.T) {
	r, _ := newRig(t)
	r.do("POST", "/api/logout", nil, 200)
	l := r.visit(r.client, r.conf.AuthCodeURL("s"))
	if l.Path != "/signin" {
		t.Fatalf("sent to %s", l)
	}
	id := l.Query().Get("for")
	if got := r.do("GET", "/api/waiting/"+id, nil, 200); got["name"] != "Proxmox VE" {
		t.Fatalf("waiting app: %v", got)
	}
	resume := r.base + "/signin/resume?for=" + id
	if l := r.visit(r.client, resume); l.Path != "/signin" {
		t.Fatalf("signed out, but sent to %s", l)
	}
	u, err := r.s.db.UserByName("ada")
	if err != nil {
		t.Fatal(err)
	}
	password(r.client, "ada", 200)
	if l := r.visit(r.client, resume); l.Path != "/signin" {
		t.Fatalf("a password without the code got in: %s", l)
	}
	r.do("POST", "/api/login/code", m{"code": code(t, u.TOTPSecret, time.Now().Add(30*time.Second))}, 200)
	if l := r.visit(r.client, resume); l.Host != "pve.example.com:8006" || l.Query().Get("code") == "" {
		t.Fatalf("sent to %s", l)
	}
	if l := r.visit(r.client, resume); l.Path != "/problem" {
		t.Fatalf("a finished request ran again: %s", l)
	}
}

func TestFreshSignIn(t *testing.T) {
	r, _ := newRig(t)
	for _, o := range []oauth2.AuthCodeOption{oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "0")} {
		l := r.visit(r.client, r.conf.AuthCodeURL("s", o))
		if l.Path != "/signin" {
			t.Fatalf("existing session was accepted: %s", l)
		}
		if l := r.visit(r.client, r.base+"/signin/resume?for="+l.Query().Get("for")); l.Path != "/signin" {
			t.Fatalf("skipped signing in again: %s", l)
		}
	}
	if l := r.visit(r.client, r.conf.AuthCodeURL("s", oauth2.SetAuthURLParam("max_age", "600"))); l.Query().Get("code") == "" {
		t.Fatalf("a recent sign-in was refused: %s", l)
	}
}

func TestSSOSettings(t *testing.T) {
	r, open := newRig(t)
	open().do("GET", "/api/apps/1/sso", nil, 401)
	for _, bad := range []string{"javascript:alert(1)", "https://*.example.com", "http://pve.example.com", "https://x.example/#a", "pve"} {
		r.do("PUT", "/api/apps/1/sso", m{"redirects": []string{bad}}, 400)
	}
	r.do("PUT", "/api/apps/1/sso", m{"redirects": []string{"http://192.168.1.4:3000/callback"}}, 200)
	r.do("PUT", "/api/apps/1/sso", m{"redirects": []string{"https://PVE.example.com:443", "https://pve.example.com"}}, 200)
	if c, err := r.s.db.ClientForApp(1); err != nil || len(c.Redirects) != 1 || c.Redirects[0] != "https://pve.example.com" {
		t.Fatalf("addresses not tidied: %+v %v", c, err)
	}
	if got := r.do("GET", "/api/apps/1/sso", nil, 200); got["secret"] != nil || got["clientId"] != "proxmox-ve" {
		t.Fatalf("settings: %v", got)
	}
	r.do("POST", "/api/apps/1/sso/secret", nil, 200)
	if _, err := r.conf.Exchange(r.ctx, "x"); err == nil || !strings.Contains(err.Error(), "invalid_client") {
		t.Fatalf("old secret still accepted: %v", err)
	}
	r.do("DELETE", "/api/apps/1", nil, 200) // takes its single sign-on with it
	r.do("GET", "/api/apps/1/sso", nil, 404)
}
