package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func sum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func TestLogos(t *testing.T) {
	const drawing = `<svg xmlns="http://www.w3.org/2000/svg"/>`
	var asked atomic.Int32
	from := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/other.svg" {
			t.Error("asked for", r.URL.Path)
		}
		w.Write([]byte(drawing))
	}))
	defer from.Close()

	dir := t.TempDir()
	fresh := func() *logos {
		l := newLogos(dir)
		l.from = from.URL + "/"
		l.all["gitea"] = &logo{sum: sum("something else"), file: "other"}
		return l
	}
	if l := newLogos(dir); len(l.names) < 150 || l.all["proxmox"].file != "proxmox" || l.all["karakeep"].file != "karakeep-dark" {
		t.Fatal("the list wasn't read:", len(l.names))
	}

	// Something other than what's listed is never used or saved, and isn't asked for again right away.
	l := fresh()
	for range 2 {
		if _, err := l.get("gitea"); err == nil {
			t.Fatal("used a logo that isn't the listed one")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "gitea.svg")); err == nil || asked.Load() != 1 {
		t.Error("saved it, or asked again:", asked.Load())
	}

	// It's downloaded once, however many people are waiting.
	l = fresh()
	l.all["gitea"].sum = sum(drawing)
	asked.Store(0)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if b, err := l.get("gitea"); err != nil || string(b) != drawing {
				t.Error(string(b), err)
			}
		})
	}
	wg.Wait()
	// After a restart, the saved copy is used. If that's been changed, it's downloaded again.
	l = fresh()
	l.all["gitea"].sum = sum(drawing)
	if _, err := l.get("gitea"); err != nil || asked.Load() != 1 {
		t.Error("asked", asked.Load(), "times", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gitea.svg"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	l = fresh()
	l.all["gitea"].sum = sum(drawing)
	if b, err := l.get("gitea"); err != nil || string(b) != drawing || asked.Load() != 2 {
		t.Error("kept a changed copy:", string(b), err)
	}
	// After a failure, it works again once the wait is over.
	l.all["gitea"] = &logo{sum: sum(drawing), file: "other", failed: time.Now().Add(-2 * time.Minute)}
	if _, err := l.get("gitea"); err != nil {
		t.Error(err)
	}
	if _, err := l.get("../shakerauth"); err == nil {
		t.Error("looked for a logo that isn't listed")
	}
}
