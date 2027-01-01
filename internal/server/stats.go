package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"shakerauth/internal/store"
)

// Widgets for apps: the server asks the app, keeps the answer for a moment, and passes on only the chosen values.

const (
	statsFor  = 20 * time.Second
	statusFor = time.Minute
	statusLog = 24 // checks remembered for each app
)

type stats struct {
	sync.Mutex
	kept     map[int64]stat
	sessions map[string][2]string // for apps that need signing in to
	checks   map[int64]*check
	busy     sync.Mutex            // one round of checks at a time
	reading  map[int64]*sync.Mutex // one read of an app at a time
}

type stat struct {
	at  time.Time
	of  store.Connection
	got []metric
	err error
}

type check struct {
	at  time.Time
	url string
	ms  []int // the newest last, -1 when it was down
}

var (
	noRedirects = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // a key is only for the address it was given for
	appClient   = &http.Client{Timeout: 6 * time.Second, CheckRedirect: noRedirects}
	laxClient   = &http.Client{Timeout: 6 * time.Second, CheckRedirect: noRedirects, Transport: lax()}
)

func lax() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	return t
}

// metric is one value an app gives, and each can be its own widget.
type metric struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Type   string    `json:"type"` // number, text, list or series
	Value  float64   `json:"value,omitempty"`
	Of     float64   `json:"of,omitempty"`
	Unit   string    `json:"unit,omitempty"`
	Text   string    `json:"text,omitempty"`
	Items  []item    `json:"items,omitempty"`
	Points []float64 `json:"points,omitempty"`

	private bool // only for app managers
}

type item struct {
	Name  string   `json:"name"`
	Value *float64 `json:"value,omitempty"`
	Text  string   `json:"text,omitempty"`
	Share *float64 `json:"share,omitempty"`
	Up    *bool    `json:"up,omitempty"`
}

func number(id, name string, v float64, unit string) metric {
	return metric{ID: id, Name: name, Type: "number", Value: v, Unit: unit}
}

type getter func(path string, into any) error

var errRefused = bad("The app didn't accept those credentials.")

// call asks a connected app for one path. The path can't change which server gets the key.
func (s *Server) call(ctx context.Context, c *store.Connection, path string) ([]byte, http.Header, error) {
	k := connectorFor(c.Kind)
	if k == nil {
		return nil, nil, bad("Choose a type.")
	}
	client := appClient
	if c.Insecure {
		client = laxClient
	}
	for again := false; ; again = true {
		r, err := http.NewRequestWithContext(ctx, "GET", c.Address+path, nil)
		if err != nil {
			return nil, nil, bad("Enter a full address, such as https://app.example.com.")
		}
		r.Header.Set("Accept", "application/json")
		if err := s.sign(r, client, k, c, again); err != nil {
			return nil, nil, err
		}
		b, res, err := fetchApp(client, r)
		if err != nil {
			return nil, nil, err
		}
		refused := res.StatusCode == 401 || res.StatusCode == 403
		switch {
		case refused && k.login != nil && !again: // its session may have run out
			continue
		case refused:
			return nil, nil, errRefused
		case res.StatusCode != 200:
			return nil, nil, bad(fmt.Sprintf("The app answered with an error (%d).", res.StatusCode))
		}
		return b, res.Header, nil
	}
}

func fetchApp(client *http.Client, r *http.Request) ([]byte, *http.Response, error) {
	res, err := client.Do(r)
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return nil, nil, bad("The app's certificate isn't trusted. Turn on Allow self-signed certificate if that's expected.")
		}
		return nil, nil, bad("Couldn't reach the app at that address.")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, nil, bad("Couldn't reach the app at that address.")
	}
	return b, res, nil
}

func (s *Server) sign(r *http.Request, client *http.Client, k *connector, c *store.Connection, again bool) error {
	if k.login != nil {
		key := fmt.Sprintf("%s\x00%s\x00%s\x00%s", c.Kind, c.Address, c.User, c.Secret)
		s.stats.Lock()
		h, ok := s.stats.sessions[key]
		s.stats.Unlock()
		if !ok || again {
			var err error
			if h, err = k.login(r.Context(), client, c); err != nil {
				return err
			}
			s.stats.Lock()
			if s.stats.sessions == nil || len(s.stats.sessions) > 200 {
				s.stats.sessions = map[string][2]string{}
			}
			s.stats.sessions[key] = h
			s.stats.Unlock()
		}
		r.Header.Set(h[0], h[1])
		return nil
	}
	auth, name := k.auth, k.header
	if k.Kind == "custom" {
		auth, name = c.Auth, c.Header
	}
	if c.Secret == "" && auth != "basic" {
		return nil
	}
	switch auth {
	case "bearer":
		r.Header.Set("Authorization", "Bearer "+c.Secret)
	case "basic":
		if c.User != "" || c.Secret != "" {
			r.SetBasicAuth(c.User, c.Secret)
		}
	case "header":
		r.Header.Set(name, strings.Replace(cmp.Or(k.format, "%s"), "%s", c.Secret, 1))
	case "query":
		q := r.URL.Query()
		q.Set(name, c.Secret)
		r.URL.RawQuery = q.Encode()
	}
	return nil
}

// decoding is held while an answer is read, because even a short one can take a lot of memory.
var decoding sync.Mutex

const mostValues = 1500000

func decode(b []byte, into any) error {
	if bytes.Count(b, []byte(","))+bytes.Count(b, []byte("{"))+bytes.Count(b, []byte("[")) > mostValues {
		return bad("The app's answer is too large.")
	}
	if json.Unmarshal(b, into) != nil {
		return bad("That address didn't answer like the type of app you chose.")
	}
	return nil
}

// readApp gets every value of an app. One that isn't available is left out, and it only fails when all are.
func (s *Server) readApp(ctx context.Context, c *store.Connection) ([]metric, error) {
	k := connectorFor(c.Kind)
	if k == nil {
		return nil, bad("Choose a type.")
	}
	out := []metric{}
	if k.read != nil {
		l, err := k.read(func(path string, into any) error {
			b, _, err := s.call(ctx, c, path)
			if err != nil {
				return err
			}
			decoding.Lock()
			defer decoding.Unlock()
			return decode(b, into)
		})
		if err != nil {
			return nil, err
		}
		out = l
	}
	fields := append([]field{}, k.Fields...)
	for _, f := range c.Fields {
		fields = append(fields, field{ID: f.ID, Name: f.Name, Path: f.Path, Pick: f.Pick, Unit: f.Unit})
	}
	// Each path is asked for once. Only the values picked from an answer are kept.
	by := map[string][]int{}
	for i, f := range fields {
		by[f.Path] = append(by[f.Path], i)
	}
	picked, errs := make([]*metric, len(fields)), make([]error, len(fields))
	var wait sync.WaitGroup
	room := make(chan struct{}, 4)
	for p, of := range by {
		wait.Go(func() {
			room <- struct{}{}
			defer func() { <-room }()
			b, head, err := s.call(ctx, c, p)
			decoding.Lock()
			defer decoding.Unlock()
			var v any
			if err == nil {
				err = decode(b, &v)
			}
			for _, i := range of { // no other path has these
				if f := fields[i]; err != nil {
					errs[i] = err
				} else if f.Pick == total {
					if n, ok := numeric(head.Get("X-Total-Count")); ok {
						m := number(f.ID, f.Name, n, f.Unit)
						picked[i] = &m
					}
				} else if m, ok := f.metric(v); ok {
					picked[i] = &m
				}
			}
		})
	}
	wait.Wait()
	var first error
	for i := range fields {
		if err := errs[i]; err != nil && (first == nil || err == error(errRefused)) {
			first = err
		}
		if picked[i] != nil {
			out = append(out, *picked[i])
		}
	}
	if len(out) == 0 && (first != nil || len(k.Fields) > 0) {
		if first == nil {
			first = bad("That address didn't answer like the type of app you chose.")
		}
		return nil, first
	}
	return out, nil
}

// appStats is for anyone who can open the app. Values that say what other people do are only for app managers.
func (s *Server) appStats(v *visit) (any, error) {
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	if ok, err := s.db.CanOpen(v.user, a.ID); err != nil {
		return nil, err
	} else if !ok {
		return nil, store.ErrNotFound
	}
	c, err := s.db.Connection(a.ID)
	if err != nil {
		return nil, err
	}
	l, err := s.metrics(v.Context(), a, c)
	if err != nil {
		return nil, err
	}
	out := []metric{}
	for _, m := range l {
		if !m.private || v.user.CanApps() {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *Server) metrics(ctx context.Context, a *store.App, c *store.Connection) ([]metric, error) {
	s.stats.Lock()
	if s.stats.reading == nil {
		s.stats.reading = map[int64]*sync.Mutex{}
	}
	mu := s.stats.reading[a.ID]
	if mu == nil {
		mu = &sync.Mutex{}
		s.stats.reading[a.ID] = mu
	}
	s.stats.Unlock()
	mu.Lock()
	defer mu.Unlock()
	s.stats.Lock()
	k, ok := s.stats.kept[a.ID]
	s.stats.Unlock()
	if !ok || !reflect.DeepEqual(k.of, *c) || time.Since(k.at) > statsFor {
		got, err := s.readApp(context.WithoutCancel(ctx), c)
		if err != nil {
			slog.Warn("Couldn't read an app for its widget", "app", a.Name, "err", err)
			err = problem{502, "Couldn't get data from " + a.Name + ".", false}
		}
		k = stat{time.Now(), *c, got, err}
		s.stats.Lock()
		if s.stats.kept == nil {
			s.stats.kept = map[int64]stat{}
		}
		s.stats.kept[a.ID] = k
		s.stats.Unlock()
	}
	return k.got, k.err
}

func (s *Server) getConnection(v *visit) (any, error) {
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	c, err := s.db.Connection(a.ID)
	if err != nil {
		return nil, err
	}
	c.Secret = "" // it's never shown again
	l, err := s.metrics(v.Context(), a, c)
	out := map[string]any{"connection": c, "values": l}
	if err != nil {
		out["problem"] = err.Error()
	}
	return out, nil
}

var headerRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// setConnection tries it first, so a saved connection is one that worked.
func (s *Server) setConnection(v *visit) (any, error) {
	var in struct {
		Kind, Address, User, Secret, Auth, Header string
		Insecure                                  bool
	}
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	c := store.Connection{Kind: in.Kind, Insecure: in.Insecure, User: strings.TrimSpace(in.User), Secret: strings.TrimSpace(in.Secret)}
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	k := connectorFor(c.Kind)
	if k == nil {
		return nil, bad("Choose a type.")
	}
	u, err := url.Parse(strings.TrimSpace(in.Address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(in.Address) > 500 {
		return nil, bad("Enter a full address, such as https://app.example.com.")
	}
	u.RawQuery, u.Fragment = "", ""
	c.Address = strings.TrimRight(u.String(), "/")
	needs := !k.Open
	if k.Kind == "custom" {
		c.Auth, c.Header = in.Auth, strings.TrimSpace(in.Header)
		if !slices.Contains([]string{"", "bearer", "basic", "header", "query"}, c.Auth) || ((c.Auth == "header" || c.Auth == "query") && !headerRE.MatchString(c.Header)) {
			return nil, bad("Enter the name of the header or parameter.")
		}
		needs = c.Auth != ""
	}
	old, err := s.db.Connection(a.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	// A saved key never goes to a different place, or in a different way, than it was entered for.
	same := err == nil && old.Kind == c.Kind && old.Address == c.Address && old.Auth == c.Auth && old.Header == c.Header
	if c.Secret == "" && same {
		c.Secret = old.Secret
	}
	if c.Secret == "" && needs {
		return nil, bad("Enter the credentials for this address.")
	}
	if strings.ContainsAny(c.Secret+c.User, "\r\n") || len(c.Secret) > 1000 || len(c.User) > 200 {
		return nil, bad("Those credentials aren't valid.")
	}
	if err == nil && old.Kind == c.Kind {
		c.Fields = old.Fields
	}
	if k.Kind == "custom" {
		// Its address alone may well answer "not found", so this only checks that something is there.
		client := appClient
		if c.Insecure {
			client = laxClient
		}
		r, err := http.NewRequestWithContext(v.Context(), "GET", c.Address, nil)
		if err != nil {
			return nil, bad("Enter a full address, such as https://app.example.com.")
		}
		if _, _, err := fetchApp(client, r); err != nil {
			return nil, err
		}
	} else if _, err := s.readApp(v.Context(), &c); err != nil {
		return nil, err
	}
	if err := s.db.SetConnection(a.ID, &c); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Connected the widget for "+a.Name)
	return nil, nil
}

func okPath(p string) bool {
	u, err := url.Parse(p)
	return err == nil && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && u.Host == "" && u.Scheme == "" && len(p) <= 500 && !strings.ContainsAny(p, "\r\n\t \\")
}

// tryPath shows an app manager what one address of a connected app answers, to choose a value from.
func (s *Server) tryPath(v *visit) (any, error) {
	var in struct{ Path string }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	c, err := s.db.Connection(a.ID)
	if err != nil {
		return nil, err
	}
	if !okPath(in.Path) {
		return nil, bad("Enter a path that starts with /.")
	}
	b, _, err := s.call(v.Context(), c, in.Path)
	if err != nil {
		return nil, err
	}
	var got any
	if json.Unmarshal(b, &got) != nil {
		return nil, bad("That path didn't answer with JSON.")
	}
	if len(b) > 512<<10 {
		return nil, bad("That answer is too large. Choose a more specific path.")
	}
	return map[string]any{"answer": got}, nil
}

var fieldRE = regexp.MustCompile(`^[a-z0-9-]{1,24}$`)

func (s *Server) setFields(v *visit) (any, error) {
	var in struct{ Fields []store.Field }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	c, err := s.db.Connection(a.ID)
	if err != nil {
		return nil, err
	}
	if len(in.Fields) > 40 {
		return nil, bad("Use up to 40 values.")
	}
	for i := range in.Fields {
		f := &in.Fields[i]
		f.Name = strings.TrimSpace(f.Name)
		switch {
		case f.Name == "" || utf8.RuneCountInString(f.Name) > 40:
			return nil, bad("Enter a name of up to 40 characters.")
		case !okPath(f.Path):
			return nil, bad("Enter a path that starts with /.")
		case !fieldRE.MatchString(f.ID), len(f.Pick) > 500, utf8.RuneCountInString(f.Unit) > 12:
			return nil, bad("That value isn't valid.")
		}
	}
	c.Fields = in.Fields
	if err := s.db.SetConnection(a.ID, c); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed the widget values for "+a.Name)
	return nil, nil
}

func (s *Server) removeConnection(v *visit) (any, error) {
	a, err := s.pathApp(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.RemoveConnection(a.ID); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Disconnected the widget for "+a.Name)
	return nil, nil
}

// status says which of an app manager's apps answer. Each is checked at most once a minute, however many people are
// looking, and only while somebody is.
func (s *Server) status(v *visit) (any, error) {
	l, err := s.db.AppsFor(v.user)
	if err != nil {
		return nil, err
	}
	// Not their own links, or anyone could have this server look around its network.
	l = slices.DeleteFunc(l, func(a store.App) bool { return a.Own })
	st := &s.stats
	st.busy.Lock()
	defer st.busy.Unlock()
	if st.checks == nil {
		st.checks = map[int64]*check{}
	}
	var wait sync.WaitGroup
	slots := make(chan struct{}, 16)
	for _, a := range l {
		c := st.checks[a.ID]
		if c == nil || c.url != a.URL {
			c = &check{url: a.URL}
			st.checks[a.ID] = c
		}
		if time.Since(c.at) < statusFor {
			continue
		}
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			c.ms = append(c.ms, answers(a.URL))
			c.ms = c.ms[max(0, len(c.ms)-statusLog):]
			c.at = time.Now()
		})
	}
	wait.Wait()
	out := map[int64][]int{}
	for _, a := range l {
		out[a.ID] = append([]int{}, st.checks[a.ID].ms...)
	}
	return out, nil
}

// answers is how long an app took to reply in milliseconds, or -1. Any reply counts, even a sign-in page,
// except a proxy saying there's nothing behind it.
func answers(u string) int {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return -1
	}
	res, err := laxClient.Do(r)
	if err != nil {
		return -1
	}
	res.Body.Close()
	if res.StatusCode >= 502 && res.StatusCode <= 504 {
		return -1
	}
	return int(time.Since(start).Milliseconds())
}
