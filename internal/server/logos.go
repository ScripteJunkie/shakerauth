package server

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// App logos belong to their owners, so they aren't part of the program. Each is downloaded the first time it's shown, then
// kept in the data folder.

//go:embed logos.txt
var logoList string

type logo struct {
	sum, file string
	mu        sync.Mutex
	body      []byte
	failed    time.Time
}

type logos struct {
	from, dir string
	names     []string
	all       map[string]*logo
	busy      chan struct{} // how many download at once
}

func newLogos(dir string) *logos {
	l := &logos{dir: dir, all: map[string]*logo{}, busy: make(chan struct{}, 8)}
	for line := range strings.Lines(logoList) {
		switch f := strings.Fields(line); {
		case len(f) == 0 || f[0] == "#":
		case f[0] == "version":
			l.from = "https://raw.githubusercontent.com/homarr-labs/dashboard-icons/" + f[1] + "/svg/"
		default:
			l.names = append(l.names, f[0])
			l.all[f[0]] = &logo{sum: f[1], file: f[len(f)-1]}
			if len(f) == 2 {
				l.all[f[0]].file = f[0]
			}
		}
	}
	return l
}

func (g *logo) is(b []byte) bool {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]) == g.sum
}

// get returns a logo, downloading it if this server doesn't have it yet.
func (l *logos) get(name string) ([]byte, error) {
	g := l.all[name]
	if g == nil {
		return nil, os.ErrNotExist
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.body != nil {
		return g.body, nil
	}
	p := filepath.Join(l.dir, name+".svg")
	if b, err := os.ReadFile(p); err == nil && g.is(b) {
		g.body = b
		return b, nil
	}
	if time.Since(g.failed) < time.Minute {
		return nil, fmt.Errorf("logo %s: tried less than a minute ago", name)
	}
	b, err := l.download(g)
	if err != nil {
		g.failed = time.Now()
		slog.Warn("couldn't download a logo", "name", name, "error", err)
		return nil, err
	}
	g.body = b
	if err := keep(p, b); err != nil {
		slog.Warn("couldn't save a logo", "name", name, "error", err)
	}
	return b, nil
}

func (l *logos) download(g *logo) ([]byte, error) {
	l.busy <- struct{}{}
	defer func() { <-l.busy }()
	// Not the visitor's own context: someone else may be waiting for the same logo.
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, "GET", l.from+g.file+".svg", nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s answered %s", r.URL.Host, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if !g.is(b) {
		return nil, fmt.Errorf("%s sent something else", r.URL.Host)
	}
	return b, nil
}

// keep saves a file in one step, so a crash can't leave half of it.
func keep(p string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(p+".new", b, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".new", p)
}

func (s *Server) logo(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	if !ok || s.logos.all[name] == nil {
		http.NotFound(w, r)
		return
	}
	b, err := s.logos.get(name)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "couldn't download this logo", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write(b)
}
