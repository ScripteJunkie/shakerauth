package server

// Sending email and text messages. Nothing here decides who gets one: see contact.go.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"shakerauth/internal/store"
)

const sendTime = 20 * time.Second

var (
	emailRE = regexp.MustCompile(`^[^\s@<>"(),:;\\\[\]\x00-\x1f\x7f-\x{10ffff}]{1,64}@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)
	phoneRE = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	hostRE  = regexp.MustCompile(`^[A-Za-z0-9.:-]{1,253}$`)
	twilio  = "https://api.twilio.com" // tests use their own
)

func checkEmail(a string) (string, error) {
	a = strings.TrimSpace(a)
	if a != "" && (len(a) > 254 || !emailRE.MatchString(a)) {
		return "", bad("Enter an email address like name@example.com.")
	}
	return a, nil
}

// checkPhone writes a number the one way every service understands: +15550101234.
func checkPhone(n string) (string, error) {
	n = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "", "\u00a0", "").Replace(strings.TrimSpace(n))
	if rest, ok := strings.CutPrefix(n, "00"); ok {
		n = "+" + rest
	}
	if n != "" && !phoneRE.MatchString(n) {
		return "", bad("Enter the phone number with its country code, like +1 555 010 1234.")
	}
	return n, nil
}

// message is what someone gets, by email or as a text.
type message struct {
	subject string
	title   string   // over the email, if not the subject
	lines   []string // before the button or code
	button  string
	link    string
	code    string
	after   string
	text    string // the whole of it as a text message
}

func (s *Server) send(ctx context.Context, channel, to string, m message) error {
	ctx, cancel := context.WithTimeout(ctx, sendTime)
	defer cancel()
	if channel == store.Email {
		c, err := s.db.Mail()
		if err != nil {
			return err
		}
		return s.sendMail(ctx, c, to, m)
	}
	c, err := s.db.Texts()
	if err != nil {
		return err
	}
	return sendText(ctx, c, to, m.text)
}

// later sends without making anyone wait, so how long a page takes says nothing about whether an account exists.
func (s *Server) later(what string, fn func(context.Context) error) {
	if s.sending.Add(1) > 100 {
		s.sending.Add(-1)
		slog.Warn("too many messages at once, so one wasn't sent", "what", what)
		return
	}
	go func() {
		defer s.sending.Add(-1)
		if err := fn(context.Background()); err != nil {
			slog.Error("could not send a message", "what", what, "err", err)
		}
	}()
}

// ---- email

// unsafeAuth is PLAIN or LOGIN without net/smtp's own check for encryption, which sendMail makes itself.
type unsafeAuth struct {
	user, pass string
	login      bool
}

func (a *unsafeAuth) Start(i *smtp.ServerInfo) (string, []byte, error) {
	if a.login = !slices.Contains(i.Auth, "PLAIN"); a.login {
		return "LOGIN", nil, nil
	}
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}

func (a *unsafeAuth) Next(from []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	if !a.login {
		return nil, errors.New("unexpected question from the server")
	}
	if strings.HasPrefix(strings.ToLower(string(from)), "user") {
		return []byte(a.user), nil
	}
	return []byte(a.pass), nil
}

func (s *Server) sendMail(ctx context.Context, c *store.Mail, to string, m message) error {
	body, err := s.compose(c.From, to, m)
	if err != nil {
		return err
	}
	conf := &tls.Config{ServerName: c.Host, InsecureSkipVerify: c.Insecure}
	d := &net.Dialer{Timeout: 10 * time.Second}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	direct := c.Security == "tls" || c.Security == "" && c.Port == 465
	var conn net.Conn
	if direct {
		conn, err = (&tls.Dialer{NetDialer: d, Config: conf}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return mailProblem("Couldn't connect to the mail server.", err)
	}
	defer conn.Close()
	if t, ok := ctx.Deadline(); ok {
		conn.SetDeadline(t)
	}
	x, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return mailProblem("The mail server didn't answer as expected. Check the port and encryption.", err)
	}
	defer x.Close()
	here := "localhost"
	if u, err := url.Parse(s.cfg.URL); err == nil {
		here = u.Hostname()
	}
	if err := x.Hello(here); err != nil {
		return mailProblem("The mail server refused the connection.", err)
	}
	if !direct && c.Security != "none" {
		// Never carry on without it: someone in between could have taken the offer out.
		if ok, _ := x.Extension("STARTTLS"); !ok {
			return bad("The mail server doesn't offer encryption on this port. Use another port, or set Encryption to None.")
		}
		if err := x.StartTLS(conf); err != nil {
			return mailProblem("Couldn't encrypt the connection to the mail server.", err)
		}
	}
	if c.Username != "" {
		if ok, _ := x.Extension("AUTH"); !ok {
			return bad("The mail server doesn't accept a username and password on this port.")
		}
		if err := x.Auth(&unsafeAuth{user: c.Username, pass: c.Password}); err != nil {
			return mailProblem("The mail server refused the username or password.", err)
		}
	}
	if err := x.Mail(c.From); err != nil {
		return mailProblem("The mail server refused the From address.", err)
	}
	if err := x.Rcpt(to); err != nil {
		return mailProblem("The mail server refused the recipient.", err)
	}
	w, err := x.Data()
	if err == nil {
		if _, err = w.Write(body); err == nil {
			err = w.Close()
		}
	}
	if err != nil {
		return mailProblem("The mail server refused the message.", err)
	}
	x.Quit() // it's already accepted
	return nil
}

func mailProblem(what string, err error) error {
	var cert *tls.CertificateVerificationError
	if errors.As(err, &cert) {
		return bad("The mail server's certificate isn't trusted. Allow self-signed certificates if that's expected.")
	}
	slog.Warn("email wasn't sent", "err", err)
	var said *textproto.Error
	if errors.As(err, &said) {
		return bad(fmt.Sprintf("%s It said: %d %.200s", what, said.Code, strings.Join(strings.Fields(said.Msg), " ")))
	}
	return bad(what)
}

func (s *Server) compose(from, to string, m message) ([]byte, error) {
	for _, a := range []string{from, to} {
		if ok, err := checkEmail(a); err != nil || ok != a || a == "" {
			return nil, bad("Enter an email address like name@example.com.")
		}
	}
	var b, parts bytes.Buffer
	id := make([]byte, 16)
	rand.Read(id)
	w := multipart.NewWriter(&parts)
	for _, p := range [][2]string{{"text/plain", m.plain()}, {"text/html", s.webpage(m)}} {
		h := textproto.MIMEHeader{}
		h.Set("Content-Type", p[0]+"; charset=utf-8")
		h.Set("Content-Transfer-Encoding", "quoted-printable")
		x, err := w.CreatePart(h)
		if err != nil {
			return nil, err
		}
		q := quotedprintable.NewWriter(x)
		if _, err := io.WriteString(q, p[1]); err != nil {
			return nil, err
		}
		if err := q.Close(); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	for _, h := range [][2]string{
		{"From", "ShakerAuth <" + from + ">"}, {"To", "<" + to + ">"}, {"Subject", mime.QEncoding.Encode("utf-8", oneLine(m.subject))},
		{"Date", time.Now().Format(time.RFC1123Z)}, {"Message-ID", "<" + hex.EncodeToString(id) + from[strings.LastIndex(from, "@"):] + ">"},
		{"Auto-Submitted", "auto-generated"}, {"MIME-Version", "1.0"}, {"Content-Type", `multipart/alternative; boundary="` + w.Boundary() + `"`},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	b.Write(parts.Bytes())
	return b.Bytes(), nil
}

// oneLine keeps a name from starting a header or a line of its own.
func oneLine(t string) string { return strings.Join(strings.Fields(t), " ") }

func (m message) plain() string {
	l := slices.Clone(m.lines)
	if m.link != "" {
		l = append(l, m.button+":\n"+m.link)
	}
	if m.code != "" {
		l = append(l, m.code)
	}
	if m.after != "" {
		l = append(l, m.after)
	}
	return strings.Join(l, "\n\n") + "\n"
}

// webpage is the message as a web page. Mail programs only understand tables and styles written on each element.
func (s *Server) webpage(m message) string {
	e := html.EscapeString
	const font = `font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;`
	var b strings.Builder
	p := func(style, text string) {
		b.WriteString(`<p style="margin:0 0 16px;` + font + style + `">` + text + `</p>`)
	}
	b.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>` + e(m.subject) + `</title></head>
<body style="margin:0;padding:0;background:#f1f1f6"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f1f1f6"><tr><td align="center" style="padding:40px 16px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:460px;background:#ffffff;border-radius:20px"><tr><td style="padding:36px 36px 20px">`)
	b.WriteString(`<h1 style="margin:0 0 16px;` + font + `font-size:22px;line-height:28px;font-weight:600;color:#17171c">` + e(cmp.Or(m.title, m.subject)) + `</h1>`)
	const text = `font-size:15px;line-height:23px;color:#3b3b45;`
	for _, l := range m.lines {
		p(text, e(l))
	}
	if m.link != "" {
		b.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" style="margin:8px 0 24px"><tr><td style="border-radius:12px;background:#5f57f3"><a href="` + e(m.link) + `" style="display:inline-block;padding:12px 22px;` + font + `font-size:15px;font-weight:600;color:#ffffff;text-decoration:none">` + e(m.button) + `</a></td></tr></table>`)
	}
	if m.code != "" {
		b.WriteString(`<p style="margin:8px 0 24px;` + font + `font-size:34px;line-height:40px;font-weight:600;letter-spacing:6px;color:#17171c">` + e(m.code) + `</p>`)
	}
	if m.after != "" {
		p(`font-size:13px;line-height:20px;color:#686873;`, e(m.after))
	}
	b.WriteString(`</td></tr></table><p style="margin:20px 0 0;` + font + `font-size:12px;color:#686873">Sent by <a href="` + e(s.cfg.URL) + `" style="color:#686873">` + e(strings.TrimPrefix(strings.TrimPrefix(s.cfg.URL, "https://"), "http://")) + `</a></p></td></tr></table></body></html>`)
	return b.String()
}

// ---- texts

func sendText(ctx context.Context, c *store.Texts, to, text string) error {
	var r *http.Request
	var err error
	if c.Kind == "twilio" {
		f := url.Values{"To": {to}, "Body": {text}}
		if strings.HasPrefix(c.From, "MG") {
			f.Set("MessagingServiceSid", c.From)
		} else {
			f.Set("From", c.From)
		}
		r, err = http.NewRequestWithContext(ctx, "POST", twilio+"/2010-04-01/Accounts/"+url.PathEscape(c.SID)+"/Messages.json", strings.NewReader(f.Encode()))
		if err == nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.SetBasicAuth(c.SID, c.Secret)
		}
	} else {
		b, _ := json.Marshal(map[string]string{"to": to, "message": text})
		r, err = http.NewRequestWithContext(ctx, "POST", c.URL, bytes.NewReader(b))
		if err == nil {
			r.Header.Set("Content-Type", "application/json")
			if c.Header != "" {
				r.Header.Set(c.Header, c.Secret)
			}
		}
	}
	if err != nil {
		return err
	}
	res, err := appClient.Do(r) // follows no redirects, so the key goes nowhere else
	if err != nil {
		slog.Warn("text message wasn't sent", "err", errors.Unwrap(err)) // the outer error has the address in it
		return bad("Couldn't reach the text message service.")
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode >= 300 {
		var said struct{ Message string }
		json.Unmarshal(b, &said)
		msg := fmt.Sprintf("The text message service answered with an error (%d).", res.StatusCode)
		if said.Message != "" {
			msg += " It said: " + fmt.Sprintf("%.200s", oneLine(said.Message))
		}
		return bad(msg)
	}
	return nil
}

// ---- settings

func (s *Server) getSettings(v *visit) (any, error) {
	all, err := s.db.CodeForAll()
	if err != nil {
		return nil, err
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	remember, err := s.db.RememberUsername()
	if err != nil {
		return nil, err
	}
	providers := map[string]any{}
	out := map[string]any{"requireCode": all, "emailLinks": can.EmailLinks, "messageCodes": can.MessageCodes, "rememberUsername": remember, "mail": nil, "texts": nil, "providers": providers}
	// Passwords and keys can be replaced, but never read back.
	if m, err := s.db.Mail(); err == nil {
		m.Password = ""
		out["mail"] = m
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if t, err := s.db.Texts(); err == nil {
		t.Secret = ""
		out["texts"] = t
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	for id := range s.providers {
		if p, err := s.db.Provider(id); err == nil {
			p.Secret = ""
			providers[id] = p
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return out, nil
}

func (s *Server) setMail(v *visit) (any, error) {
	var m store.Mail
	if err := read(v.Request, &m); err != nil {
		return nil, err
	}
	m.Host, m.Username = strings.TrimSpace(m.Host), strings.TrimSpace(m.Username)
	var err error
	if m.From, err = checkEmail(m.From); err != nil {
		return nil, err
	}
	switch {
	case !hostRE.MatchString(m.Host):
		return nil, bad("Enter the mail server's name, like smtp.example.com.")
	case m.Port < 1 || m.Port > 65535:
		return nil, bad("Enter a port between 1 and 65535.")
	case !slices.Contains([]string{"", "tls", "starttls", "none"}, m.Security):
		return nil, notUnderstood
	case m.From == "":
		return nil, bad("Enter the address to send from.")
	case len(m.Username) > 320 || len(m.Password) > 1000 || strings.ContainsAny(m.Username+m.Password, "\r\n\x00"):
		return nil, bad("Check the username and password.")
	}
	if m.Username == "" {
		m.Password = ""
	} else if m.Password == "" {
		// The saved password only ever goes to the server and in the way it was given for.
		old, err := s.db.Mail()
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err != nil || old.Password == "" || old.Host != m.Host || old.Port != m.Port || old.Username != m.Username || old.Security != m.Security || old.Insecure != m.Insecure {
			return nil, bad("Enter the password.")
		}
		m.Password = old.Password
	}
	if err := s.db.SetMail(&m); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed email settings")
	return nil, nil
}

func (s *Server) setTexts(v *visit) (any, error) {
	var t store.Texts
	if err := read(v.Request, &t); err != nil {
		return nil, err
	}
	t.SID, t.From, t.URL, t.Header = strings.TrimSpace(t.SID), strings.TrimSpace(t.From), strings.TrimSpace(t.URL), strings.TrimSpace(t.Header)
	if len(t.Secret) > 1000 || strings.ContainsAny(t.Secret, "\r\n\x00") {
		return nil, bad("Check the key.")
	}
	switch t.Kind {
	case "twilio":
		t.URL, t.Header = "", ""
		if !regexp.MustCompile(`^AC[0-9a-zA-Z]{8,64}$`).MatchString(t.SID) {
			return nil, bad("Enter the account SID. It starts with AC.")
		}
		if !regexp.MustCompile(`^(MG[0-9a-zA-Z]{8,64}|[A-Za-z0-9 ]{1,11})$`).MatchString(t.From) {
			n, err := checkPhone(t.From)
			if err != nil || n == "" {
				return nil, bad("Enter the phone number or messaging service to send from.")
			}
			t.From = n
		}
	case "webhook":
		t.SID, t.From = "", ""
		u, err := url.Parse(t.URL)
		if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || len(t.URL) > 2000 {
			return nil, bad("Enter a full address, starting with http:// or https://.")
		}
		if t.Header != "" && !headerRE.MatchString(t.Header) {
			return nil, bad("Header names can use letters, numbers and dashes.")
		}
		if t.Header == "" {
			t.Secret = ""
		}
	default:
		return nil, notUnderstood
	}
	if t.Secret == "" && (t.Kind == "twilio" || t.Header != "") {
		old, err := s.db.Texts()
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err != nil || old.Secret == "" || old.Kind != t.Kind || old.SID != t.SID || old.URL != t.URL || old.Header != t.Header {
			return nil, bad(map[string]string{"twilio": "Enter the auth token.", "webhook": "Enter the header's value."}[t.Kind])
		}
		t.Secret = old.Secret
	}
	if err := s.db.SetTexts(&t); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed text message settings")
	return nil, nil
}

func (s *Server) removeMail(v *visit) (any, error) {
	s.log(v.Request, v.user.Name, true, "Admin", "Removed email settings")
	return nil, s.db.RemoveMail()
}

func (s *Server) removeTexts(v *visit) (any, error) {
	s.log(v.Request, v.user.Name, true, "Admin", "Removed text message settings")
	return nil, s.db.RemoveTexts()
}

func (s *Server) testSending(channel string) handler {
	return func(v *visit) (any, error) {
		var in struct{ To string }
		if err := read(v.Request, &in); err != nil {
			return nil, err
		}
		check := checkEmail
		if channel == store.Phone {
			check = checkPhone
		}
		to, err := check(in.To)
		if err != nil {
			return nil, err
		}
		if to == "" {
			return nil, bad("Enter where to send the test.")
		}
		if err := s.slowSend(v.user, channel); err != nil {
			return nil, err
		}
		err = s.send(v.Context(), channel, to, message{subject: "Test message", lines: []string{"ShakerAuth can send messages."}, text: "ShakerAuth can send messages."})
		if errors.Is(err, store.ErrNotFound) {
			return nil, bad("Save your settings first.")
		}
		return nil, err
	}
}
