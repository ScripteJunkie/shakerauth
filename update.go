package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	_ "golang.org/x/crypto/x509roots/fallback" // for systems without certificates of their own, such as the Docker image
)

// releases is where new versions come from. A fork can set its own when it builds, with -X main.releases=...
var releases = "https://github.com/ScripteJunkie/shakerauth/releases"

// update installs the newest release over this one, for installs made by deploy/install.sh.
func update() error {
	if _, err := os.Stat("/etc/shakerauth.env"); err != nil {
		return errors.New("this only updates installs made with install.sh. For Docker, get the new code and run: docker compose up -d --build")
	}
	if os.Getuid() != 0 {
		return errors.New("run this as root")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	latest, err := newest(ctx)
	if err != nil {
		return err
	}
	if !newer(latest, version) {
		fmt.Printf("ShakerAuth %s is up to date.\n", version)
		return nil
	}
	fmt.Printf("Updating ShakerAuth from %s to %s...\n", version, latest)
	pack, err := download(ctx, latest, "shakerauth-linux-"+runtime.GOARCH+".tgz")
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "shakerauth-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := unpack(pack, dir); err != nil {
		return err
	}
	c := exec.Command("sh", filepath.Join(dir, "deploy", "install.sh"), filepath.Join(dir, "shakerauth"))
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	return c.Run()
}

func get(ctx context.Context, path string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", releases+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("%s answered %s", r.URL, res.Status)
	}
	const most = 200 << 20
	b, err := io.ReadAll(io.LimitReader(res.Body, most+1))
	if err == nil && len(b) > most {
		err = fmt.Errorf("%s is too large", r.URL)
	}
	return b, err
}

func newest(ctx context.Context) (string, error) {
	b, err := get(ctx, "/latest/download/version.txt")
	if err != nil {
		return "", fmt.Errorf("find the newest version: %w", err)
	}
	v := strings.TrimSpace(string(b))
	if _, ok := number(v); !ok {
		return "", fmt.Errorf("the newest version is called %q, which isn't a version", v)
	}
	return v, nil
}

// number reads v1.2.3, and what git describe adds to it for a build between releases.
func number(v string) (n [3]int, ok bool) {
	c, err := fmt.Sscanf(v, "v%d.%d.%d", &n[0], &n[1], &n[2])
	return n, err == nil && c == 3
}

// newer also says yes when this build has no version number to compare.
func newer(latest, mine string) bool {
	a, _ := number(latest)
	b, ok := number(mine)
	if !ok {
		return true
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// download gets one of a release's files and compares it with the release's checksums.
func download(ctx context.Context, tag, name string) ([]byte, error) {
	sums, err := get(ctx, "/download/"+tag+"/SHA256SUMS")
	if err != nil {
		return nil, err
	}
	want := ""
	for l := range strings.Lines(string(sums)) {
		if f := strings.Fields(l); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			want = f[0]
		}
	}
	if want == "" {
		return nil, fmt.Errorf("%s has no %s", tag, name)
	}
	b, err := get(ctx, "/download/"+tag+"/"+name)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("%s doesn't match its checksum. Nothing was changed. Try again", name)
	}
	return b, nil
}

func unpack(pack []byte, dir string) error {
	z, err := gzip.NewReader(bytes.NewReader(pack))
	if err != nil {
		return err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("unexpected file %q in the release", h.Name)
		}
		p := filepath.Join(dir, h.Name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, t)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
}
