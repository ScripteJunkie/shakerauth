package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"golang.org/x/term"

	"shakerauth/internal/server"
	"shakerauth/internal/store"
)

// people manages accounts straight in the database. Whoever can run it already has the server's files,
// so it asks for no sign-in, but everything it changes goes in the activity log.
func people(data string, args []string) error {
	db, err := existing(data)
	if err != nil {
		return err
	}
	defer db.Close()
	what, rest := args[0], args[1:]
	if what == "list" && len(rest) == 0 {
		return list(db)
	}
	if len(rest) == 0 {
		return errors.New("which user? Run \"shakerauth help\" to see the commands")
	}
	if what == "add" {
		return add(db, data, rest)
	}
	u, err := db.UserByName(rest[0])
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("nobody has the username %q. Run \"shakerauth user list\" to see everyone", rest[0])
	} else if err != nil {
		return err
	}
	own, err := db.People()
	if err != nil {
		return err
	}
	var p store.Person
	for _, x := range own {
		if x.ID == u.ID {
			p = x
		}
	}
	save := func(done string) error {
		// This is the way back in when nobody can sign in, so it leaves their sign-in methods alone.
		was, err := db.WasHandled(p.ID)
		if err != nil {
			return err
		}
		if _, err := db.SavePerson(p.ID, store.FullName{First: p.First, Last: p.Last}, p.Role, p.Disabled, p.RequireCode, false); err != nil {
			return friendly(err)
		}
		if was && p.Role != store.Member {
			fmt.Println("A people manager has handled this account and may still have a way in. Have them check their password, passkeys and connected accounts.")
		}
		return report(db, u.Name, done)
	}
	role := func(to string) error {
		if store.RoleNames[to] == "" {
			return badRole(to)
		}
		p.Role = to
		return save("Changed their role to " + store.RoleNames[to])
	}
	switch arg := strings.Join(rest[1:], " "); {
	case what == "role" && arg != "":
		return role(arg)
	case what == "link" && arg == "":
		return link(db, u)
	case what == "password" && arg == "":
		pw, err := newPassword()
		if err != nil {
			return err
		}
		if err := db.SetPassword(u.ID, server.HashPassword(pw)); err != nil {
			return err
		}
		if err := db.EndOtherSessions(u.ID, ""); err != nil {
			return err
		}
		if err := report(db, u.Name, "Set a new password and signed them out"); err != nil {
			return err
		}
		if u.HasCode() {
			fmt.Printf("They still need their two-factor code. To remove it: shakerauth user code-off %s\n", u.Username)
		}
		if u.Disabled {
			fmt.Printf("The account is still disabled. To enable it: shakerauth user enable %s\n", u.Username)
		}
		return nil
	case what == "code-off" && arg == "":
		if !u.HasCode() {
			return fmt.Errorf("%s has no two-factor authentication", u.Username)
		}
		if err := db.ClearCodes(u.ID); err != nil {
			return err
		}
		if err := report(db, u.Name, "Turned off their two-factor authentication"); err != nil {
			return err
		}
		if u.CodeRequired {
			fmt.Println("It's required for them, so they'll set it up again at their next sign-in.")
		}
		return nil
	case what == "admin" && arg == "on": // the old way
		return role(store.Admin)
	case what == "admin" && arg == "off":
		return role(store.Member)
	case what == "enable" && arg == "":
		p.Disabled = false
		return save("Enabled their account")
	case what == "disable" && arg == "":
		p.Disabled = true
		return save("Disabled their account")
	case what == "signout" && arg == "":
		if err := db.EndOtherSessions(u.ID, ""); err != nil {
			return err
		}
		return report(db, u.Name, "Signed them out everywhere")
	case what == "delete" && arg == "":
		if term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Printf("Delete %s (%s) for good? Type the username to confirm: ", printable(u.Name), u.Username)
			if got, _ := bufio.NewReader(os.Stdin).ReadString('\n'); !strings.EqualFold(strings.TrimSpace(got), u.Username) {
				return errors.New("nothing was deleted")
			}
		}
		if err := db.RemovePerson(u.ID); err != nil {
			return friendly(err)
		}
		if err := removeWallpaper(data, u.ID); err != nil {
			return err
		}
		return report(db, u.Name, "Deleted their account")
	}
	return errors.New("that command isn't right. Run \"shakerauth help\" to see them all")
}

func removeWallpaper(data string, id int64) error {
	if err := os.Remove(server.WallpaperPath(data, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// printable is for names from before hidden characters were refused, which could rewrite what a terminal shows.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
}

func friendly(err error) error {
	switch {
	case errors.Is(err, store.ErrLastAdmin):
		return errors.New("that would leave no admin who can sign in. Make someone else an admin first")
	case errors.Is(err, store.ErrTaken):
		return errors.New("someone already has that username")
	case errors.Is(err, store.ErrGroupTaken):
		return errors.New("a group with that name already exists")
	case errors.Is(err, store.ErrReserved):
		return errors.New("that name is reserved for a built-in group")
	case errors.Is(err, store.ErrBuiltin):
		return errors.New("built-in groups can't be changed. For admins, use \"shakerauth user role\"")
	case errors.Is(err, store.ErrOff):
		return errors.New("that account is disabled. Enable it first with \"shakerauth user enable\"")
	}
	return err
}

func badRole(r string) error {
	return fmt.Errorf("%q isn't a role. Use admin, apps, people or member", r)
}

// groups manages who is in what. Choosing apps for a group is done in the browser.
func groups(data string, args []string) error {
	db, err := existing(data)
	if err != nil {
		return err
	}
	defer db.Close()
	what, rest := args[0], args[1:]
	l, err := db.Groups()
	if err != nil {
		return err
	}
	if what == "list" && len(rest) == 0 {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "KEY\tNAME\tPEOPLE\tAPPS")
		for _, g := range l {
			fmt.Fprintf(w, "%s\t%s\t%d\t%d\n", g.Key, g.Name, len(g.People), len(g.Apps))
		}
		return w.Flush()
	}
	if len(rest) == 0 {
		return errors.New("which group? Run \"shakerauth help\" to see the commands")
	}
	if what == "add" {
		name, _, err := server.CheckGroup(strings.Join(rest, " "), "")
		if err != nil {
			return err
		}
		g, err := db.AddGroup(name, "")
		if err != nil {
			return friendly(err)
		}
		fmt.Printf("Added %s. Its key is %s.\n", g.Name, g.Key)
		return note(db, "Command line", "Added the group "+g.Name)
	}
	g, err := db.GroupByKey(rest[0])
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("no group has the key %q. Run \"shakerauth group list\" to see them all", rest[0])
	} else if err != nil {
		return err
	}
	switch {
	case what == "members" && len(rest) == 1:
		all, err := db.People()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "USERNAME\tNAME")
		for _, p := range all {
			if slices.Contains(g.People, p.ID) {
				fmt.Fprintf(w, "%s\t%s\n", p.Username, printable(p.Name))
			}
		}
		return w.Flush()
	case (what == "join" || what == "leave") && len(rest) == 2:
		u, err := db.UserByName(rest[1])
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("nobody has the username %q", rest[1])
		} else if err != nil {
			return err
		}
		people, done := append(g.People, u.ID), "Joined "+g.Name
		if what == "leave" {
			people, done = slices.DeleteFunc(g.People, func(id int64) bool { return id == u.ID }), "Left "+g.Name
		}
		if err := db.SetGroupPeople(g.ID, people, false); err != nil {
			return friendly(err)
		}
		return report(db, u.Name, done)
	}
	return errors.New("that command isn't right. Run \"shakerauth help\" to see them all")
}

func note(db *store.Store, who, done string) error {
	return db.Log(store.Event{Who: who, OK: true, Method: "Command line", Detail: done, IP: "server"})
}

func report(db *store.Store, who, done string) error {
	fmt.Printf("%s: %s.\n", who, strings.ToLower(done[:1])+done[1:])
	return note(db, who, done)
}

func list(db *store.Store) error {
	l, err := db.People()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "USERNAME\tNAME\tROLE\tSIGNS IN WITH\tLAST SIGN-IN\tSTATUS")
	for _, p := range l {
		last, status := "never", "active"
		var how []string
		if p.Passkeys > 0 {
			how = append(how, "passkey")
		}
		if p.Password && p.Code {
			how = append(how, "password and 2FA")
		} else if p.Password {
			how = append(how, "password")
		}
		if p.LastLogin > 0 {
			last = time.Unix(p.LastLogin, 0).Format("2006-01-02 15:04")
		}
		if p.Disabled {
			status = "disabled"
		} else if how == nil {
			status = "invited"
		}
		if how == nil {
			how = []string{"nothing yet"}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", p.Username, printable(p.Name), store.RoleNames[p.Role], strings.Join(how, ", "), last, status)
	}
	return w.Flush()
}

func add(db *store.Store, data string, args []string) error {
	var words []string
	role := store.Member
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--admin" {
			role = store.Admin
		} else if a == "--role" && i+1 < len(args) {
			i++
			role = args[i]
		} else if to, ok := strings.CutPrefix(a, "--role="); ok {
			role = to
		} else if strings.HasPrefix(a, "-") {
			return fmt.Errorf("%s isn't an option here", a)
		} else {
			words = append(words, a)
		}
	}
	if len(words) == 0 {
		return errors.New("give a username")
	}
	if store.RoleNames[role] == "" {
		return badRole(role)
	}
	if done, err := db.SetupDone(); err != nil {
		return err
	} else if !done {
		return errors.New("finish setting up your own account in the browser first")
	}
	if err := server.CheckUsername(words[0]); err != nil {
		return err
	}
	// The first word is their first name, whether or not the name was in quotes.
	first, last, _ := strings.Cut(strings.TrimSpace(strings.Join(words[1:], " ")), " ")
	name, err := server.CheckName(cmp.Or(first, words[0]), last)
	if err != nil {
		return err
	}
	id, err := db.AddPerson(words[0], name, role, false, nil)
	if err != nil {
		return friendly(err)
	}
	if err := removeWallpaper(data, id); err != nil { // of whoever had this ID before
		return err
	}
	if err := report(db, name.String(), "Added"); err != nil {
		return err
	}
	u, err := db.UserByID(id)
	if err != nil {
		return err
	}
	return link(db, u)
}

func link(db *store.Store, u *store.User) error {
	addr, err := db.URL()
	if err != nil {
		return err
	}
	if set := os.Getenv("SHAKER_URL"); set != "" || addr == "" {
		x, err := server.CheckURL(env("SHAKER_URL", "http://localhost:8080"))
		if err != nil {
			return err
		}
		addr = x.String()
	}
	page, ttl, lasts, what := "/recover", store.RecoveryTTL, "15 minutes", "recovery"
	if !u.Enrolled() {
		page, ttl, lasts, what = "/join", store.InviteTTL, "3 days", "invite"
	}
	token, err := db.NewLink(u, ttl)
	if err != nil {
		return friendly(err)
	}
	fmt.Printf("\n  %s%s#%s\n\nThis %s link works once, within %s.", addr, page, token, what, lasts)
	if what != "invite" {
		fmt.Printf(" Using it signs %s out everywhere else.", u.Username)
	}
	fmt.Println()
	return db.Log(store.Event{Who: u.Name, OK: true, Method: "Command line", Detail: "Made a one-time link", IP: "server"})
}

func newPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 2048))
		if err != nil {
			return "", err
		}
		pw := strings.TrimRight(string(b), "\r\n")
		return pw, server.CheckNewPassword(pw)
	}
	fmt.Print("New password (at least 12 characters): ")
	a, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return "", err
	}
	if err := server.CheckNewPassword(string(a)); err != nil {
		return "", err
	}
	fmt.Print("Type it again: ")
	b, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return "", err
	}
	if string(a) != string(b) {
		return "", errors.New("those passwords don't match, so nothing changed")
	}
	return string(a), nil
}
