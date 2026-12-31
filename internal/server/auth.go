package server

import (
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/pquerna/otp/totp"
	"rsc.io/qr"

	"shakerauth/internal/store"
)

var usernameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

func (s *Server) state(r *http.Request, w http.ResponseWriter) (any, error) {
	done, err := s.db.SetupDone()
	if err != nil {
		return nil, err
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	// The other ways to get in that the sign-in page can offer.
	providers, err := s.db.Providers()
	if err != nil {
		return nil, err
	}
	out := map[string]any{"setup": !done, "url": s.cfg.URL, "canReset": can.Email || can.Texts, "emailLinks": can.EmailLinks, "providers": providers}
	here, err := s.passkeyHere(r, w)
	if err != nil {
		return nil, err
	}
	out["passkeyHere"] = here != ""
	last, err := s.lastUsername(r, w)
	if err != nil {
		return nil, err
	}
	_, u, err := s.who(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if err != nil && last != "" {
		out["last"] = last
	}
	if err == nil {
		layout, err := s.db.Layout(u.ID)
		if err != nil {
			return nil, err
		}
		out["user"] = map[string]any{"username": u.Username, "name": u.Name, "first": u.FullName.First, "last": u.FullName.Last, "nickname": u.Nickname, "role": u.Role, "can": map[string]bool{"apps": u.CanApps(), "people": u.CanPeople(), "settings": u.CanSettings()}, "enrolled": u.Enrolled(), "needsCode": u.NeedsCode(), "codeRequired": u.CodeRequired, "passkey": len(u.Passkeys) > 0, "password": u.PasswordHash != "", "code": u.HasCode(), "prefs": u.Prefs, "layout": layout}
		out["icons"] = s.logos.names
		if u.CanSettings() {
			out["version"] = s.cfg.Version
		}
	} else if c, err := r.Cookie(s.cookie()); err == nil {
		u, err := s.db.Expired(c.Value)
		if err == nil {
			out["renew"] = map[string]any{"username": u.Username, "prefs": public(u.Prefs)}
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return out, nil
}

func (s *Server) slow(r *http.Request) error {
	if !s.perIP.allow(s.place(r)) {
		return problem{429, "Too many attempts. Try again in five minutes.", false}
	}
	return nil
}

func agent(r *http.Request) string {
	a := r.UserAgent()
	if len(a) > 300 {
		a = strings.ToValidUTF8(a[:300], "")
	}
	return a
}

func (s *Server) log(r *http.Request, who string, ok bool, method, detail string) {
	if err := s.db.Log(store.Event{Who: who, OK: ok, Method: method, Detail: detail, IP: s.ip(r), Agent: agent(r)}); err != nil {
		slog.Error("could not record activity", "err", err)
	}
}

func (s *Server) signIn(r *http.Request, w http.ResponseWriter, u *store.User, method, detail string) (any, error) {
	if c, err := r.Cookie(s.cookie()); err == nil { // replace, don't pile up
		if err := s.db.Forget(c.Value); err != nil {
			return nil, err
		}
	}
	token, err := s.db.NewSession(u.ID, s.ip(r), agent(r))
	if err != nil {
		return nil, err
	}
	if err := s.db.SignedIn(u.ID); err != nil {
		return nil, err
	}
	if err := s.keepUsername(r, w, u); err != nil {
		return nil, err
	}
	s.setCookie(w, s.cookie(), token, store.SessionMax+store.SessionRenew) // the server decides when it ends
	s.log(r, u.Name, true, method, detail)
	return nil, nil
}

// ---- first run and recovery

func (s *Server) setup(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Code, Username, First, Last string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if s.setupCode == "" || subtle.ConstantTimeCompare([]byte(code), []byte(s.setupCode)) != 1 {
		return nil, bad("Incorrect setup code. Check the server log.")
	}
	if err := CheckUsername(in.Username); err != nil {
		return nil, err
	}
	name, err := CheckName(in.First, in.Last)
	if err != nil {
		return nil, err
	}
	id, err := s.db.CreateFirstAdmin(in.Username, name)
	if errors.Is(err, store.ErrSetupDone) {
		return nil, bad("Setup is already complete. Sign in instead.")
	} else if err != nil {
		return nil, err
	}
	u, err := s.db.UserByID(id)
	if err != nil {
		return nil, err
	}
	return s.signIn(r, w, u, "Setup", "Created the first admin account")
}

func (s *Server) recover(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Token string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	id, err := s.db.UseRecovery(in.Token)
	if errors.Is(err, store.ErrNotFound) {
		s.log(r, "Unknown", false, "Recovery link", "The link was used, expired or wrong")
		return nil, bad("This link has been used or has expired. Ask for a new one.")
	} else if err != nil {
		return nil, err
	}
	u, err := s.db.UserByID(id)
	if err != nil {
		return nil, err
	}
	if !u.Enrolled() {
		return s.signIn(r, w, u, "Invite link", "Joined")
	}
	return s.signIn(r, w, u, "Recovery link", "Signed out everywhere else")
}

// ---- signing in

func (s *Server) passkeyLoginBegin(r *http.Request, w http.ResponseWriter) (any, error) {
	// Just opening the page doesn't count as an attempt.
	if r.URL.Query().Has("waiting") {
		if !s.perPage.allow(s.place(r)) {
			return nil, problem{429, "Too many attempts. Try again in five minutes.", false}
		}
	} else if err := s.slow(r); err != nil {
		return nil, err
	}
	opts, data, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, err
	}
	return opts, s.startFlow(w, flow{kind: "login", wa: *data})
}

func (s *Server) passkeyLoginFinish(r *http.Request, w http.ResponseWriter) (any, error) {
	f, err := s.takeFlow(r, w, "login", 0)
	if err != nil {
		return nil, err
	}
	var u *store.User
	cred, err := s.wa.FinishDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
		found, err := s.db.UserByHandle(handle)
		if err != nil {
			return nil, err
		}
		u = found
		return u, nil
	}, f.wa, r)
	who := "Unknown"
	if u != nil {
		who = u.Name
	}
	if err != nil {
		slog.Warn("passkey refused", "err", err)
		s.log(r, who, false, "Passkey", "Unknown passkey")
		return nil, problem{401, "That passkey isn't registered here. Try your password.", false}
	}
	if cred.Authenticator.CloneWarning {
		s.log(r, who, false, "Passkey", "Possible copied passkey")
		return nil, problem{401, "This passkey may have been copied, so it was blocked. Use another way to sign in.", false}
	}
	if u.Disabled {
		s.log(r, who, false, "Passkey", "Account disabled")
		return nil, problem{403, "This account is disabled. Contact an admin.", false}
	}
	if err := s.db.UsedPasskey(cred); err != nil {
		return nil, err
	}
	s.keepPasskey(r, w, cred)
	return s.signIn(r, w, u, "Passkey", "Signed in")
}

func (s *Server) passwordLogin(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Username, Password string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if err := s.slowName(r, in.Username); err != nil {
		return nil, err
	}
	u, err := s.db.UserByName(in.Username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	hash, known := s.dummyHash, err == nil && u.PasswordHash != ""
	if known {
		hash = u.PasswordHash
	}
	if ok := checkPassword(in.Password, hash) && known; !ok { // always do the work, so timing says nothing
		who := "Unknown" // never log what was typed: people paste passwords into the wrong box
		if u != nil {
			who = u.Name
		}
		s.log(r, who, false, "Password", "Incorrect username or password")
		return nil, problem{401, "Incorrect username or password.", false}
	}
	if u.Disabled {
		s.log(r, u.Name, false, "Password", "Account disabled")
		return nil, problem{403, "This account is disabled. Contact an admin.", false}
	}
	return s.secondStep(r, w, u, "", "", "")
}

func nameKey(n string) string {
	n = strings.ToLower(n)
	return n[:min(len(n), 64)]
}

// nameAt counts guesses at one account from one place, so a stranger can't lock its owner out.
func (s *Server) nameAt(r *http.Request, n string) string { return nameKey(n) + " " + s.place(r) }

func codeKey(u *store.User) string { return fmt.Sprint("code ", u.ID) }

func (s *Server) slowName(r *http.Request, n string) error {
	if !s.perName.allow(s.nameAt(r, n)) || !s.perWide.allow(nameKey(n)) {
		return problem{429, "Too many attempts. Try again in five minutes, or use a passkey.", false}
	}
	return nil
}

func (s *Server) logout(r *http.Request, w http.ResponseWriter) (any, error) {
	// The username stays for next time if an admin wants that, but not when someone else is about to sign in.
	if r.URL.Query().Has("forget") {
		s.setCookie(w, s.lastCookie(), "", 0)
	} else if _, u, err := s.who(r); err == nil {
		if err := s.keepUsername(r, w, u); err != nil {
			return nil, err
		}
	}
	if c, err := r.Cookie(s.cookie()); err == nil {
		if err := s.db.Forget(c.Value); err != nil {
			return nil, err
		}
	}
	w.Header().Set("Clear-Site-Data", `"storage"`)
	s.setCookie(w, s.cookie(), "", 0)
	return nil, nil
}

// ---- your account

func (s *Server) account(v *visit) (any, error) {
	sessions, err := s.db.Sessions(v.user.ID, v.session.Hash)
	if err != nil {
		return nil, err
	}
	keys := v.user.Passkeys
	if keys == nil {
		keys = []store.Passkey{}
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	links, err := s.db.Links(v.user.ID)
	if err != nil {
		return nil, err
	}
	contact := func(c string) map[string]any {
		a := v.user.On(c)
		return map[string]any{"address": a.Address, "verified": a.State == store.Verified, "codes": a.Codes, "canSend": can.By(c)}
	}
	here, err := s.passkeyHere(v.Request, v.w)
	if err != nil {
		return nil, err
	}
	return map[string]any{"passkeys": keys, "passkeyHere": here, "password": v.user.PasswordHash != "", "code": v.user.TOTPSecret != "", "codeRequired": v.user.CodeRequired, "sessions": sessions,
		"email": contact(store.Email), "phone": contact(store.Phone), "messageCodes": can.MessageCodes, "links": links, "secondStep": v.user.HasCode(), "backupCodes": v.user.BackupCodes}, nil
}

func (s *Server) hereCookie() string { return s.cookie() + "-here" }

// keepPasskey notes in this browser which passkey is on this device. Browsers never say, so it's known once one was made or used here.
// One that came from a phone or a security key isn't.
func (s *Server) keepPasskey(r *http.Request, w http.ResponseWriter, c *webauthn.Credential) {
	if r.URL.Query().Has("here") {
		s.setCookie(w, s.hereCookie(), base64.RawURLEncoding.EncodeToString(c.ID), 365*24*time.Hour)
	}
}

// passkeyHere is the passkey on this device, if there's one that still works.
func (s *Server) passkeyHere(r *http.Request, w http.ResponseWriter) (string, error) {
	c, err := r.Cookie(s.hereCookie())
	if err != nil {
		return "", nil
	}
	has, err := s.db.HasPasskey(c.Value)
	if err != nil {
		return "", err
	}
	if !has {
		s.setCookie(w, s.hereCookie(), "", 0)
		return "", nil
	}
	return c.Value, nil
}

func (s *Server) addPasskeyBegin(v *visit) (any, error) {
	var skip []protocol.CredentialDescriptor
	for _, c := range v.user.WebAuthnCredentials() {
		skip = append(skip, c.Descriptor())
	}
	opts, data, err := s.wa.BeginRegistration(v.user, webauthn.WithExclusions(skip))
	if err != nil {
		return nil, err
	}
	return opts, s.startFlow(v.w, flow{kind: "passkey", userID: v.user.ID, wa: *data})
}

func (s *Server) addPasskeyFinish(v *visit) (any, error) {
	f, err := s.takeFlow(v.Request, v.w, "passkey", v.user.ID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(v.URL.Query().Get("name"))
	if name == "" || utf8.RuneCountInString(name) > 40 {
		name = "Passkey"
	}
	cred, err := s.wa.FinishRegistration(v.user, f.wa, v.Request)
	if err != nil {
		slog.Warn("could not add passkey", "err", err)
		return nil, bad("Your device's passkey couldn't be checked. Try again.")
	}
	if err := s.db.AddPasskey(v.user.ID, name, cred); err != nil {
		return nil, err
	}
	s.keepPasskey(v.Request, v.w, cred)
	s.log(v.Request, v.user.Name, true, "Account", "Added a passkey")
	return nil, nil
}

func (s *Server) removePasskey(v *visit) (any, error) {
	if err := s.db.RemovePasskey(v.user.ID, v.PathValue("id")); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Removed a passkey")
	return nil, nil
}

func (s *Server) saveAccount(v *visit) (any, error) {
	var in struct {
		First, Last string
		Nickname    *string
	}
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	name, err := CheckName(in.First, in.Last)
	if err != nil {
		return nil, err
	}
	if in.Nickname != nil {
		n, err := checkNickname(*in.Nickname)
		if err != nil {
			return nil, err
		}
		if n != v.user.Nickname {
			if err := s.db.SetNickname(v.user.ID, n); err != nil {
				return nil, err
			}
		}
	}
	if name == v.user.FullName {
		return nil, nil
	}
	if err := s.db.SetName(v.user.ID, name); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Changed their name to "+name.String())
	return nil, nil
}

// setPassword signs out other devices, in case the old password was the problem.
func (s *Server) setPassword(v *visit) (any, error) {
	var in struct{ Password string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if err := CheckNewPassword(in.Password); err != nil {
		return nil, err
	}
	if err := s.db.SetPassword(v.user.ID, hashPassword(in.Password)); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Set a password")
	return nil, s.db.EndOtherSessions(v.user.ID, v.session.Hash)
}

func (s *Server) codeBegin(v *visit) (any, error) {
	if v.user.PasswordHash == "" {
		return nil, bad("Set a password first.")
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "ShakerAuth", AccountName: v.user.Username})
	if err != nil {
		return nil, err
	}
	img, err := qr.Encode(key.URL(), qr.M)
	if err != nil {
		return nil, err
	}
	return map[string]string{"secret": key.Secret(), "qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(img.PNG())},
		s.startFlow(v.w, flow{kind: "new code", userID: v.user.ID, secret: key.Secret()})
}

func (s *Server) codeFinish(v *visit) (any, error) {
	var in struct{ Code string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	f, err := s.takeFlow(v.Request, v.w, "new code", v.user.ID)
	if err != nil {
		return nil, err
	}
	step, ok := checkCode(f.secret, in.Code, time.Now())
	if !ok {
		// Keep the same QR code valid for another go.
		if err := s.startFlow(v.w, f); err != nil {
			return nil, err
		}
		return nil, bad("Incorrect code. Try the latest one from your app.")
	}
	if err := s.db.SetCode(v.user.ID, f.secret, step); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Turned on two-factor authentication")
	if v.user.BackupCodes > 0 && v.user.HasCode() {
		return nil, nil // the ones they saved still work
	}
	return s.backupCodes(v)
}

func (s *Server) removeCode(v *visit) (any, error) {
	if err := s.db.RemoveCode(v.user.ID); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Turned off two-factor authentication")
	return nil, nil
}

func (s *Server) removePassword(v *visit) (any, error) {
	if err := s.db.RemovePassword(v.user.ID); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Removed the password")
	return nil, nil
}

func (s *Server) endOthers(v *visit) (any, error) {
	return nil, s.db.EndOtherSessions(v.user.ID, v.session.Hash)
}
