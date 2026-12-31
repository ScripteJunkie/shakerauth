package server

// Sending someone to an app, which may first need them to sign in. OpenID Connect, SAML and protected apps all
// come through here, so who may open an app is decided in one place.

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"shakerauth/internal/store"
)

const pendingTTL = 10 * time.Minute // time to finish signing in

// waiting is one app's request to sign someone in.
type waiting struct {
	at         time.Time
	appID      int64
	quiet      bool   // the app wants an answer, not a page
	notSession string // when the app wants a fresh sign-in, the session that won't do
	fresh      bool   // the same, but it can't be seen yet which session they have
	// still is asked again after signing in: it says why this can't go ahead, or nothing.
	still func() string
	// answer sends them to the app. It returns false if it had to refuse.
	answer func(http.ResponseWriter, *http.Request, *store.Session, *store.User) bool
	// deny tells the app no: "access", "signin" or "busy". The first two only when it's quiet.
	deny func(w http.ResponseWriter, r *http.Request, why string)
}

// waits are short-lived and stay in memory: a restart only means signing in again.
type waits struct {
	mu sync.Mutex
	m  map[string]waiting
}

func (l *waits) tidy() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for k, v := range l.m {
		if time.Since(v.at) > pendingTTL {
			delete(l.m, k)
		}
	}
}

func (l *waits) get(id string) (waiting, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.m[id]
	return a, ok && time.Since(a.at) <= pendingTTL
}

func (l *waits) add(a waiting) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.m) >= 5000 { // only in a flood. Any one will do
		for k := range l.m {
			delete(l.m, k)
			break
		}
	}
	if l.m == nil {
		l.m = map[string]waiting{}
	}
	id, _ := store.Token()
	a.at = time.Now()
	l.m[id] = a
	return id
}

// enter sends someone on to the app now if they're signed in, or after they have signed in.
func (s *Server) enter(w http.ResponseWriter, r *http.Request, a waiting) {
	if s.pass(w, r, a) {
		return
	}
	if a.quiet {
		a.deny(w, r, "signin")
		return
	}
	if !s.perWait.allow(s.place(r)) {
		a.deny(w, r, "busy")
		return
	}
	http.Redirect(w, r, "/signin?for="+s.waits.add(a), http.StatusSeeOther)
}

// pass answers if they are already signed in well enough. Otherwise it returns false and has sent nothing.
func (s *Server) pass(w http.ResponseWriter, r *http.Request, a waiting) bool {
	x, u, err := s.who(r)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("sign-in request failed", "err", err)
		refuse(w, r, "server")
		return true
	}
	if err != nil || !u.Ready() || x.Hash == a.notSession || a.fresh && (a.at.IsZero() || x.Created < a.at.Unix()) {
		return false
	}
	app, err := s.db.App(a.appID)
	if errors.Is(err, store.ErrNotFound) {
		refuse(w, r, "client")
		return true
	}
	var ok bool
	if err == nil {
		ok, err = s.db.CanOpen(u, a.appID)
	}
	if err != nil {
		slog.Error("could not check access", "err", err)
		refuse(w, r, "server")
		return true
	}
	if !ok {
		s.log(r, u.Name, false, "Single sign-on", "Isn't allowed to open "+app.Name)
		if a.quiet {
			a.deny(w, r, "access")
		} else {
			refuse(w, r, "access")
		}
		return true
	}
	if a.answer(w, r, x, u) {
		s.log(r, u.Name, true, "Single sign-on", "Opened "+app.Name)
	}
	return true
}

// waitingApp tells the sign-in page which app is waiting.
func (s *Server) waitingApp(r *http.Request, w http.ResponseWriter) (any, error) {
	a, ok := s.waits.get(r.PathValue("id"))
	if !ok {
		return nil, problem{404, "That took too long. Go back to the app and try again.", false}
	}
	app, err := s.db.App(a.appID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"name": app.Name, "icon": app.Icon, "color": app.Color, "glyph": s.drawing(app.Icon)}, nil
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("for")
	a, ok := s.waits.get(id)
	if !ok {
		refuse(w, r, "expired")
		return
	}
	if why := a.still(); why != "" {
		refuse(w, r, why)
		return
	}
	if !s.pass(w, r, a) {
		http.Redirect(w, r, "/signin?for="+url.QueryEscape(id), http.StatusSeeOther)
		return
	}
	s.waits.mu.Lock()
	delete(s.waits.m, id)
	s.waits.mu.Unlock()
}
