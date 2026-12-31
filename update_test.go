package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, mine string
		want         bool
	}{
		{"v0.2.0", "v0.1.9", true},
		{"v0.10.0", "v0.9.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v0.1.0", "v0.1.0-3-gabc1234-dirty", false}, // made after that release
		{"v0.1.0", "60f1bde-dirty", true},
		{"v0.1.0", "dev", true},
	} {
		if got := newer(c.latest, c.mine); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.latest, c.mine, got)
		}
	}
}

func pack(t *testing.T, name string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: 2, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("hi"))
	w.Close()
	z.Close()
	return b.Bytes()
}

func TestDownload(t *testing.T) {
	good := pack(t, "deploy/install.sh")
	files := map[string]string{
		"/latest/download/version.txt":  "v0.2.0\n",
		"/download/v0.2.0/SHA256SUMS":   fmt.Sprintf("%x  good.tgz\n%x  bad.tgz\n", sha256.Sum256(good), sha256.Sum256(good)),
		"/download/v0.2.0/good.tgz":     string(good),
		"/download/v0.2.0/bad.tgz":      "something else",
		"/download/v0.2.0/unlisted.tgz": "something else",
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(f))
	}))
	defer s.Close()
	defer func(was string) { releases = was }(releases)
	releases = s.URL
	if v, err := newest(t.Context()); v != "v0.2.0" || err != nil {
		t.Fatal(v, err)
	}
	b, err := download(t.Context(), "v0.2.0", "good.tgz")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := unpack(b, dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "deploy", "install.sh")); string(got) != "hi" {
		t.Errorf("unpacked %q", got)
	}
	if _, err := download(t.Context(), "v0.2.0", "bad.tgz"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Error("took a file with the wrong checksum:", err)
	}
	if _, err := download(t.Context(), "v0.2.0", "unlisted.tgz"); err == nil {
		t.Error("took a file without a checksum")
	}
	if err := unpack(pack(t, "../outside"), dir); err == nil {
		t.Error("unpacked a file outside the folder")
	}
}
