package server

// Email addresses and phone numbers: proving whose they are, and using them to sign in.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"shakerauth/internal/store"
)

const (
	sentCodeTTL   = 10 * time.Minute
	sentCodeTries = 5
)

var (
	badLink    = bad("This link has been used or has expired. Ask for a new one.")
	wrongCode  = "Incorrect code. Check the latest message."
	channelFor = map[string]string{store.Email: "Email", store.Phone: "Phone"}
)

func checkNickname(n string) (string, error) {
	n = strings.TrimSpace(n)
	if !plain(n) {
		return "", bad("Names can't have line breaks or hidden characters.")
	}
	if utf8.RuneCountInString(n) > 40 {
		return "", bad("Use a display name of up to 40 characters.")
	}
	return n, nil
}

func checkAddress(channel, a string) (string, error) {
	if channel == store.Email {
		return checkEmail(a)
	}
	return checkPhone(a)
}

// masked is enough of an address for its owner to recognize.
func masked(channel, a string) string {
	if channel == store.Phone {
		return "•••• " + a[max(0, len(a)-4):]
	}
	name, at, _ := strings.Cut(a, "@")
	return name[:min(1, len(name))] + "•••@" + at
}

func newCode() (code, hash string, err error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1e6))
	if err != nil {
		return "", "", err
	}
	code = fmt.Sprintf("%06d", n)
	return code, codeHash(code), nil
}

func codeHash(c string) string {
	h := sha256.Sum256([]byte(strings.ReplaceAll(strings.TrimSpace(c), " ", "")))
	return hex.EncodeToString(h[:])
}

func (s *Server) codeMessage(code, why string) message {
	host := s.cfg.URL
	if u, err := url.Parse(s.cfg.URL); err == nil {
		host = u.Hostname()
	}
	return message{subject: code + " is your ShakerAuth code", title: "Your code", lines: []string{why}, code: code,
		after: "It expires in 10 minutes. If you didn't ask for it, ignore this message and don't share the code.",
		// The last line lets phones fill the code in, on this site only.
		text: code + " is your ShakerAuth code. Don't share it.\n\n@" + host + " #" + code}
}

// checkSent says whether a code is the one that was sent, and counts the tries.
func (f *flow) checkSent(code string) (ok bool, why string) {
	if f.hash == "" || time.Since(f.sentAt) > sentCodeTTL {
		return false, "That code has expired. Send a new one."
	}
	if subtle.ConstantTimeCompare([]byte(codeHash(code)), []byte(f.hash)) == 1 {
		return true, ""
	}
	if f.tries++; f.tries >= sentCodeTries {
		f.hash = ""
		return false, "Too many incorrect codes. Send a new one."
	}
	return false, wrongCode
}

func (s *Server) slowSend(u *store.User, channel string) error {
	if !s.perSend.allow(fmt.Sprint(u.ID, channel)) {
		return problem{429, "Too many messages. Try again in 15 minutes.", false}
	}
	return nil
}

// ---- the second step

type proof struct {
	Method string `json:"method"` // app, email, phone or backup
	To     string `json:"to,omitempty"`
}

// proofs lists what can prove someone a second time. An address that got them this far can't be asked again.
func proofs(u *store.User, via string) []proof {
	l := []proof{}
	if u.TOTPSecret != "" {
		l = append(l, proof{Method: "app"})
	}
	for _, c := range []string{store.Email, store.Phone} {
		if a := u.On(c); a.Codes && via != c {
			l = append(l, proof{c, masked(c, a.Address)})
		}
	}
	if u.HasCode() && u.BackupCodes > 0 {
		l = append(l, proof{Method: "backup"})
	}
	return l
}

// linkWorks is false when a link would let someone in with less than their account needs:
// their only second step goes to the same place, or one is required and passkeys are what they use.
func linkWorks(u *store.User, via string) bool {
	return len(proofs(u, via)) > 0 || !u.HasCode() && (!u.CodeRequired || u.PasswordHash != "")
}

// secondStep starts it if there is one. Otherwise they're in. `first` is how they got this far, if not with a password or a link.
func (s *Server) secondStep(r *http.Request, w http.ResponseWriter, u *store.User, via, link, first string) (any, error) {
	l := proofs(u, via)
	if len(l) == 0 {
		return s.arrived(r, w, u, via, link, first)
	}
	return map[string]any{"code": true, "methods": l}, s.startFlow(w, flow{kind: "code", codeFor: u.ID, secret: u.PasswordHash, via: via, link: link})
}

// arrived signs someone in after every step they need.
func (s *Server) arrived(r *http.Request, w http.ResponseWriter, u *store.User, via, link, method string) (any, error) {
	s.perName.reset(s.nameAt(r, u.Username))
	s.perName.reset(codeKey(u))
	if link == "" {
		if method == "" {
			method = "Password"
		}
		return s.signIn(r, w, u, method, "Signed in")
	}
	how := channelFor[via] + " link"
	if link == store.ResetLink {
		if err := s.db.EndOtherSessions(u.ID, ""); err != nil {
			return nil, err
		}
		if _, err := s.signIn(r, w, u, how, "Signed out everywhere else to reset their password"); err != nil {
			return nil, err
		}
		return map[string]bool{"reset": true}, nil
	}
	return s.signIn(r, w, u, how, "Signed in")
}

// halfway finds who a second step is for, as long as nothing about them changed since the first.
func (s *Server) halfway(r *http.Request, w http.ResponseWriter) (flow, *store.User, error) {
	f, err := s.takeFlow(r, w, "code", 0)
	if err != nil {
		return f, nil, problem{400, "Sign-in timed out. Start again.", true}
	}
	u, err := s.db.UserByID(f.codeFor)
	if err != nil {
		return f, nil, err
	}
	if u.Disabled || u.PasswordHash != f.secret {
		return f, nil, problem{400, "Your account changed. Sign in again.", true}
	}
	return f, u, nil
}

// sendCode sends a code for the second step.
func (s *Server) sendCode(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Method string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	f, u, err := s.halfway(r, w)
	if err != nil {
		return nil, err
	}
	err = func() error {
		if in.Method == "app" || in.Method == "backup" || !slices.ContainsFunc(proofs(u, f.via), func(x proof) bool { return x.Method == in.Method }) {
			return notUnderstood
		}
		if err := s.slowSend(u, in.Method); err != nil {
			return err
		}
		code, hash, err := newCode()
		if err != nil {
			return err
		}
		if err := s.send(r.Context(), in.Method, u.On(in.Method).Address, s.codeMessage(code, "Use this code to finish signing in.")); err != nil {
			slog.Error("could not send a code", "err", err)
			return problem{502, "The code couldn't be sent. Try again, or use another way to sign in.", false}
		}
		f.method, f.address, f.hash, f.sentAt, f.tries = in.Method, u.On(in.Method).Address, hash, time.Now(), 0
		return nil
	}()
	return nil, errors.Join(s.startFlow(w, f), err)
}

// codeLogin is the second step, for people who have one. Wrong codes count against the same limit as wrong passwords.
func (s *Server) codeLogin(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Code, Method string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	f, u, err := s.halfway(r, w)
	if err != nil {
		return nil, err
	}
	// Only someone with the first step gets here, so these are counted apart from passwords: strangers can't use them up.
	if !s.perName.allow(codeKey(u)) {
		return nil, errors.Join(problem{429, "Too many attempts. Try again in five minutes, or use a passkey.", false}, s.startFlow(w, f))
	}
	if s.perDay.over(codeKey(u)) {
		return nil, problem{429, "Too many incorrect codes today. Use a passkey, or ask an admin for a recovery link.", false}
	}
	ok, why, method := false, "Incorrect code. Try the latest one from your app.", "Two-factor"
	switch in.Method {
	case "", "app":
		if u.TOTPSecret == "" {
			break
		}
		var step int64
		if step, ok = checkCode(u.TOTPSecret, in.Code, time.Now()); ok {
			if ok, err = s.db.UseCode(u.ID, step); err != nil {
				return nil, err
			}
		}
	case "backup":
		method, why = "Backup code", "Incorrect backup code. Each one works once."
		if u.HasCode() {
			if ok, err = s.db.UseBackupCode(u.ID, in.Code); err != nil {
				return nil, err
			}
		}
	default:
		method = channelFor[in.Method] + " code"
		// Still theirs, still allowed, and not where the link they came from went.
		if f.method != in.Method || f.address != u.On(in.Method).Address || !slices.ContainsFunc(proofs(u, f.via), func(x proof) bool { return x.Method == in.Method }) {
			return nil, errors.Join(s.startFlow(w, f), notUnderstood)
		}
		ok, why = f.checkSent(in.Code)
	}
	if !ok {
		s.perDay.allow(codeKey(u))
		s.log(r, u.Name, false, method, "Incorrect code")
		if err := s.startFlow(w, f); err != nil {
			return nil, err
		}
		return nil, problem{401, why, false}
	}
	return s.arrived(r, w, u, f.via, f.link, method)
}

// ---- links people ask for themselves

func (s *Server) named(typed string) (*store.User, error) {
	if strings.Contains(typed, "@") {
		return s.db.UserByEmail(typed)
	}
	return s.db.UserByName(typed)
}

// askLink sends a link to whoever has that username or email. The answer is the same whether or not anyone does,
// and comes before anything is looked up, so neither it nor the time it takes gives anything away.
func (s *Server) askLink(kind string) func(*http.Request, http.ResponseWriter) (any, error) {
	return func(r *http.Request, w http.ResponseWriter) (any, error) {
		if err := s.slow(r); err != nil {
			return nil, err
		}
		var in struct{ Username, For string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		in.Username = strings.TrimSpace(in.Username)
		if in.Username == "" || len(in.Username) > 254 {
			return nil, bad("Enter your username or email address.")
		}
		can, err := s.db.Sending()
		if err != nil {
			return nil, err
		}
		if kind == store.SignInLink && !can.EmailLinks || !can.Email && !can.Texts {
			return nil, bad("This isn't available. Ask an admin for help.")
		}
		if !s.perAsk.allow(nameKey(in.Username)) {
			return nil, problem{429, "Too many attempts. Try again in 15 minutes.", false}
		}
		if in.For != "" {
			if _, ok := s.waits.get(in.For); !ok {
				in.For = ""
			}
		}
		r = r.Clone(context.WithoutCancel(r.Context()))
		s.later("sign-in link", func(ctx context.Context) error { return s.sendLink(ctx, r, kind, in.Username, in.For, can) })
		return nil, nil
	}
}

func (s *Server) sendLink(ctx context.Context, r *http.Request, kind, typed, forApp string, can store.Sending) error {
	what, asked := "Password reset", "Asked for a reset link"
	if kind == store.SignInLink {
		what, asked = "Sign-in link", "Asked for a sign-in link"
	}
	u, err := s.named(typed)
	if errors.Is(err, store.ErrNotFound) {
		s.log(r, "Unknown", false, what, "No account with that username or email")
		return nil
	} else if err != nil {
		return err
	}
	channel := ""
	for _, c := range []string{store.Email, store.Phone} {
		if channel == "" && can.By(c) && u.On(c).State == store.Verified && (c == store.Email || kind == store.ResetLink) {
			channel = c
		}
	}
	switch {
	case u.Disabled:
		s.log(r, u.Name, false, what, "Account disabled")
		return nil
	case !u.Enrolled() || channel == "":
		s.log(r, u.Name, false, what, "No verified address to send it to")
		return nil
	case !s.perSend.allow(fmt.Sprint("link ", u.ID)): // counted apart, so strangers asking can't use up the codes someone needs
		s.log(r, u.Name, false, what, "Too many messages")
		return nil
	}
	to := u.On(channel).Address
	if !linkWorks(u, channel) {
		s.log(r, u.Name, false, what, "Their account needs more than a link")
		m := message{subject: "You can't sign in with a link", after: "If you didn't ask for a link, you can ignore this message.",
			lines: []string{"Your account needs a second step that a link can't replace. Sign in the way you usually do, or ask an admin for a recovery link."}}
		m.text = m.subject + ". " + m.lines[0]
		return s.send(ctx, channel, to, m)
	}
	page, ttl := "/reset", store.ResetTTL
	m := message{subject: "Reset your password", button: "Reset password",
		lines: []string{"Someone asked to reset the password for " + u.Username + ". Resetting it signs you out on every device."},
		after: "This link works once and expires in 30 minutes. If you didn't ask for it, you can ignore this message."}
	if kind == store.SignInLink {
		page, ttl = "/link", store.SignInTTL
		m = message{subject: "Your sign-in link", button: "Sign in", lines: []string{"Use this link to sign in as " + u.Username + "."},
			after: "It works once and expires in 10 minutes. If you didn't ask for it, you can ignore this message."}
	}
	token, err := s.db.SendLink(u, kind, channel, ttl)
	if err != nil {
		return err
	}
	if forApp != "" {
		page += "?for=" + url.QueryEscape(forApp)
	}
	m.link = s.cfg.URL + page + "#" + token
	m.text = m.subject + ": " + m.link
	s.log(r, u.Name, true, what, asked)
	return s.send(ctx, channel, to, m)
}

// useLink runs when someone presses the button on the link's page, never by only opening it.
func (s *Server) useLink(r *http.Request, w http.ResponseWriter) (any, error) {
	if err := s.slow(r); err != nil {
		return nil, err
	}
	var in struct{ Token string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	id, kind, via, err := s.db.UseLink(in.Token)
	if errors.Is(err, store.ErrNotFound) {
		s.log(r, "Unknown", false, "Link", "The link was used, expired or wrong")
		return nil, badLink
	} else if err != nil {
		return nil, err
	}
	u, err := s.db.UserByID(id)
	if err != nil {
		return nil, err
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	// Any of this may have changed since it was sent.
	if kind == store.SignInLink && !can.EmailLinks || !linkWorks(u, via) {
		s.log(r, u.Name, false, channelFor[via]+" link", "Their account needs more than a link")
		return nil, bad("This link can't be used. Sign in another way, or ask an admin for help.")
	}
	return s.secondStep(r, w, u, via, kind, "")
}

// ---- someone's own addresses

func pathChannel(v *visit) (string, error) {
	c := v.PathValue("channel")
	if channelFor[c] == "" {
		return "", store.ErrNotFound
	}
	return c, nil
}

// changeContact is every way an address changes, so the old one always hears about it.
func (s *Server) changeContact(r *http.Request, u *store.User, channel, address string, state int) error {
	old := u.On(channel)
	if err := s.db.SetContact(u.ID, channel, address, state); err != nil {
		return err
	}
	s.tellOld(r, u, channel, old, address)
	return nil
}

func (s *Server) tellOld(r *http.Request, u *store.User, channel string, old store.Contact, address string) {
	if old.State != store.Verified || strings.EqualFold(old.Address, address) {
		return
	}
	what := map[string]string{store.Email: "email address", store.Phone: "phone number"}[channel]
	m := message{subject: "Your " + what + " was changed", lines: []string{"This " + what + " is no longer used for the ShakerAuth account " + u.Username + "."},
		after: "If you didn't expect this, contact an admin."}
	m.text = m.lines[0] + " " + m.after
	s.later("address change", func(ctx context.Context) error {
		if err := s.send(ctx, channel, old.Address, m); !errors.Is(err, store.ErrNotFound) {
			return err
		}
		return nil // sending isn't set up any more
	})
}

// setAddress sends a code to a new address. It isn't used for anything, or even saved, until the code comes back.
// Without a way to send one it's saved as it is, and never used to sign in.
func (s *Server) setAddress(v *visit) (any, error) {
	channel, err := pathChannel(v)
	if err != nil {
		return nil, err
	}
	var in struct{ Address string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	a, err := checkAddress(channel, in.Address)
	if err != nil {
		return nil, err
	}
	if a == "" {
		return nil, bad(map[string]string{store.Email: "Enter an email address.", store.Phone: "Enter a phone number."}[channel])
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	state := store.Verified
	if !can.By(channel) {
		if state = store.Typed; v.user.Admin() {
			state = store.Vouched
		}
	}
	if channel == store.Email {
		if taken, err := s.db.EmailTaken(a, v.user.ID, state); err != nil {
			return nil, err
		} else if taken {
			return nil, store.ErrEmailTaken
		}
	}
	if !can.By(channel) {
		if err := s.changeContact(v.Request, v.user, channel, a, state); err != nil {
			return nil, err
		}
		s.log(v.Request, v.user.Name, true, "Account", "Changed their "+strings.ToLower(channelFor[channel]))
		return map[string]bool{"saved": true}, nil
	}
	if err := s.slowSend(v.user, channel); err != nil {
		return nil, err
	}
	if !s.perSend.allow("to " + strings.ToLower(a)) {
		return nil, problem{429, "Too many messages. Try again in 15 minutes.", false}
	}
	code, hash, err := newCode()
	if err != nil {
		return nil, err
	}
	why := "Use this code to verify your email address." // texts leave it out
	if err := s.send(v.Context(), channel, a, s.codeMessage(code, why)); err != nil {
		return nil, err
	}
	return map[string]bool{"code": true}, s.startFlow(v.w, flow{kind: "address", userID: v.user.ID, method: channel, address: a, hash: hash, sentAt: time.Now()})
}

func (s *Server) verifyAddress(v *visit) (any, error) {
	channel, err := pathChannel(v)
	if err != nil {
		return nil, err
	}
	var in struct{ Code string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	f, err := s.takeFlow(v.Request, v.w, "address", v.user.ID)
	if err != nil || f.method != channel {
		return nil, bad("That took too long. Try again.")
	}
	if ok, why := f.checkSent(in.Code); !ok {
		return nil, errors.Join(s.startFlow(v.w, f), bad(why))
	}
	if err := s.changeContact(v.Request, v.user, channel, f.address, store.Verified); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Verified their "+strings.ToLower(channelFor[channel]))
	return nil, nil
}

func (s *Server) removeAddress(v *visit) (any, error) {
	channel, err := pathChannel(v)
	if err != nil {
		return nil, err
	}
	old := v.user.On(channel)
	if err := s.db.RemoveContact(v.user.ID, channel); err != nil {
		return nil, err
	}
	s.tellOld(v.Request, v.user, channel, old, "")
	s.log(v.Request, v.user.Name, true, "Account", "Removed their "+strings.ToLower(channelFor[channel]))
	return nil, nil
}

// setAddressCodes turns sign-in codes at one address on or off.
func (s *Server) setAddressCodes(v *visit) (any, error) {
	channel, err := pathChannel(v)
	if err != nil {
		return nil, err
	}
	var in struct{ On bool }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if in.On {
		can, err := s.db.Sending()
		switch {
		case err != nil:
			return nil, err
		case !can.MessageCodes || !can.By(channel):
			return nil, bad("Codes by email and text are disabled.")
		case v.user.PasswordHash == "":
			return nil, bad("Set a password first.")
		case v.user.On(channel).State != store.Verified:
			return nil, bad("Verify it first.")
		}
	}
	if err := s.db.SetCodes(v.user.ID, channel, in.On); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", map[bool]string{true: "Enabled", false: "Disabled"}[in.On]+" sign-in codes by "+map[string]string{store.Email: "email", store.Phone: "text"}[channel])
	return nil, nil
}

// ---- for managers

func (s *Server) canSend(channel string) error {
	can, err := s.db.Sending()
	if err != nil {
		return err
	}
	if !can.By(channel) {
		return bad(map[string]string{store.Email: "Email isn't set up.", store.Phone: "Text messages aren't set up."}[channel])
	}
	return nil
}

// sendPersonLink sends an invite or a recovery link instead of showing it. Nobody but its owner sees it, the manager included.
func (s *Server) sendPersonLink(r *http.Request, by, u *store.User, channel string) error {
	if channelFor[channel] == "" {
		return notUnderstood
	}
	if err := s.canSend(channel); err != nil {
		return err
	}
	a := u.On(channel)
	if a.Address == "" {
		return bad("Add an address first.")
	}
	if u.Enrolled() && a.State != store.Verified {
		return bad(u.Name + " hasn't verified it yet. Create a link instead.")
	}
	if err := s.slowSend(u, channel); err != nil {
		return err
	}
	page, ttl, what := "/join", store.InviteTTL, "Sent an invite to "
	m := message{subject: "You've been invited", button: "Set up account", lines: []string{by.Name + " invited you to ShakerAuth. Your username is " + u.Username + "."},
		after: "This link works once and expires in 3 days."}
	if u.Enrolled() {
		page, ttl, what = "/recover", 24*time.Hour, "Sent a recovery link to "
		m = message{subject: "Recover your account", button: "Recover account", lines: []string{by.Name + " sent you a link to get back in to your account, " + u.Username + ". Using it signs you out on every device."},
			after: "This link works once and expires in 24 hours. If you didn't expect it, contact an admin."}
	}
	token, err := s.db.SendLink(u, "", channel, ttl)
	if err != nil {
		return err
	}
	m.link = s.cfg.URL + page + "#" + token
	m.text = oneLine(m.lines[0]) + " " + m.link
	if err := s.send(r.Context(), channel, a.Address, m); err != nil {
		return err
	}
	s.log(r, by.Name, true, "Admin", what+u.Name)
	return nil
}

func (s *Server) personSend(v *visit) (any, error) {
	var in struct{ By string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	u, err := s.person(v)
	if err != nil {
		return nil, err
	}
	if err := s.handled(v, u); err != nil {
		return nil, err
	}
	return nil, s.sendPersonLink(v.Request, v.user, u, in.By)
}

// contacts are the details of someone that a manager can also fill in. Missing ones stay as they are.
type contacts struct{ Nickname, Email, Phone *string }

func (c *contacts) check() (err error) {
	for _, x := range []struct {
		v  *string
		fn func(string) (string, error)
	}{{c.Nickname, checkNickname}, {c.Email, checkEmail}, {c.Phone, checkPhone}} {
		if x.v != nil {
			if *x.v, err = x.fn(*x.v); err != nil {
				return err
			}
		}
	}
	return nil
}

// setContacts saves them. An admin's word is enough to tell apps an address, but only its owner can make it good for signing in.
func (s *Server) setContacts(v *visit, u *store.User, c contacts) error {
	if c.Email != nil && *c.Email != "" { // before anything is saved
		if taken, err := s.db.EmailTaken(*c.Email, u.ID, store.Typed); err != nil {
			return err
		} else if taken {
			return store.ErrEmailTaken
		}
	}
	state := store.Typed
	if v.user.Admin() {
		state = store.Vouched
	}
	if c.Nickname != nil && *c.Nickname != u.Nickname {
		if err := s.db.SetNickname(u.ID, *c.Nickname); err != nil {
			return err
		}
	}
	for channel, a := range map[string]*string{store.Email: c.Email, store.Phone: c.Phone} {
		had := u.On(channel)
		if a == nil || *a == had.Address && (*a == "" || had.State >= state) {
			continue
		}
		if err := s.changeContact(v.Request, u, channel, *a, state); err != nil {
			return err
		}
	}
	return nil
}
