// ShakerAuth: one place to sign in to your home lab.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"shakerauth/internal/server"
	"shakerauth/internal/store"
	"shakerauth/web"
)

var version = "dev"

const usage = `ShakerAuth %s

  shakerauth                     start the server
  shakerauth backup <file>       copy the database while the server runs
  shakerauth health              check that the server is answering
  shakerauth version             show the version
  shakerauth update              install the newest version (as root, for installs made with install.sh)

People and groups (these work whether or not the server is running):
  shakerauth user list
  shakerauth user add <username> [first name] [last name] [--role <role>]
                                                    add someone and print their invite link
  shakerauth user link <username>                   make a one-time link for someone who is locked out
  shakerauth user password <username>               set a new password, typed twice or piped in
  shakerauth user code-off <username>               turn off two-factor authentication
  shakerauth user role <username> <role>            set their role: admin, apps (App manager), people (People manager) or member
  shakerauth user enable|disable <username>         enable or disable an account
  shakerauth user signout <username>                end all of their sessions
  shakerauth user delete <username>                 delete an account for good

Groups:
  shakerauth group list
  shakerauth group add <name>
  shakerauth group members <key>
  shakerauth group join|leave <key> <username>

Settings (environment):
  SHAKER_URL              public address           (now %s)
  SHAKER_LISTEN           address to listen on     (now %s)
  SHAKER_DATA             folder for all data      (now %s)
  SHAKER_TRUSTED_PROXIES  your reverse proxy's IP addresses or ranges, separated by commas
`

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "shakerauth:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	addr, listen, data := env("SHAKER_URL", "http://localhost:8080"), env("SHAKER_LISTEN", ":8080"), env("SHAKER_DATA", "./data")
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch {
	case cmd == "serve" && len(args) <= 1:
		return serve(addr, listen, data)
	case cmd == "health" && len(args) == 1:
		return health(listen)
	case cmd == "recover" && len(args) == 2: // the old name
		return people(data, []string{"link", args[1]})
	case cmd == "user" && len(args) > 1:
		return people(data, args[1:])
	case cmd == "group" && len(args) > 1:
		return groups(data, args[1:])
	case cmd == "backup" && len(args) == 2:
		db, err := existing(data)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Backup(args[1]); err != nil {
			return err
		}
		fmt.Println("Saved", args[1])
		return nil
	case cmd == "update" && len(args) == 1:
		return update()
	case cmd == "version":
		fmt.Println(version)
		return nil
	case cmd == "help" || cmd == "-h" || cmd == "--help":
		fmt.Printf(usage, version, addr, listen, data)
		return nil
	}
	fmt.Fprintf(os.Stderr, usage, version, addr, listen, data)
	return errors.New("that command isn't one of the above")
}

// existing stops a mistyped folder from quietly creating a new, empty database.
func existing(data string) (*store.Store, error) {
	if _, err := os.Stat(data + "/shakerauth.db"); err != nil {
		return nil, fmt.Errorf("no ShakerAuth database in %s: set SHAKER_DATA to the folder the server uses", data)
	}
	return store.Open(data)
}

func proxies(list string) (out []netip.Prefix, err error) {
	for _, p := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' }) {
		if a, err := netip.ParseAddr(p); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		n, err := netip.ParsePrefix(p)
		if err != nil {
			return nil, fmt.Errorf("SHAKER_TRUSTED_PROXIES: %q isn't an IP address or range", p)
		}
		out = append(out, n)
	}
	return out, nil
}

func serve(addr, listen, data string) error {
	trusted, err := proxies(os.Getenv("SHAKER_TRUSTED_PROXIES"))
	if err != nil {
		return err
	}
	db, err := store.Open(data)
	if err != nil {
		return fmt.Errorf("open data folder %s: %w", data, err)
	}
	defer db.Close()
	s, err := server.New(server.Config{URL: addr, DataDir: data, Proxies: trusted, Version: version}, db, web.Static)
	if err != nil {
		return err
	}
	if err := db.SetURL(s.URL()); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go s.Tidy(ctx)
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	h := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 32 << 10}
	slog.Info("ShakerAuth is running", "version", version, "address", s.URL(), "listening", ln.Addr().String(), "data", data)
	if c := s.SetupCode(); c != "" {
		fmt.Printf("\n  Create your admin account at %s\n  Setup code: %s\n\n", s.URL(), c)
	}
	done := make(chan error, 1)
	go func() { done <- h.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return h.Shutdown(end)
}

func health(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("the server answered %s", r.Status)
	}
	return nil
}
