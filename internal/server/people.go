package server

import (
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"shakerauth/internal/store"
)

// plain is false for text that could rewrite a line around it, in a terminal or on a page.
func plain(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) })
}

func CheckName(first, last string) (store.FullName, error) {
	n := store.FullName{First: strings.TrimSpace(first), Last: strings.TrimSpace(last)}
	if !plain(n.String()) {
		return n, bad("Names can't have line breaks or hidden characters.")
	}
	if n.First == "" || utf8.RuneCountInString(n.First) > 60 {
		return n, bad("Enter a first name, up to 60 characters.")
	}
	if utf8.RuneCountInString(n.Last) > 60 {
		return n, bad("Use a last name of up to 60 characters.")
	}
	return n, nil
}

func CheckUsername(n string) error {
	if !usernameRE.MatchString(n) {
		return bad("Usernames can use letters, numbers, dots, dashes and underscores, up to 32.")
	}
	return nil
}

func (s *Server) people(v *visit) (any, error) {
	l, err := s.db.People()
	if err != nil {
		return nil, err
	}
	if !v.user.CanPeople() { // app managers only need to know who there is
		for i := range l {
			l[i].Email, l[i].EmailOK, l[i].Phone, l[i].PhoneOK = "", false, "", false
		}
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	all, err := s.db.CodeForAll()
	return map[string]any{"people": l, "you": v.user.ID, "requireCode": all, "canEmail": can.Email, "canText": can.Texts}, err
}

func (s *Server) link(u *store.User, page string, ttl time.Duration) (map[string]any, error) {
	token, err := s.db.NewLink(u, ttl)
	if err != nil {
		return nil, err
	}
	return map[string]any{"link": s.cfg.URL + page + "#" + token, "expires": time.Now().Add(ttl).Unix()}, nil
}

func (s *Server) addPerson(v *visit) (any, error) {
	var in struct {
		First, Last, Username, Role string
		RequireCode                 bool
		Groups                      []int64
		Send                        string // email or phone, to send the invite instead of showing it
		contacts
	}
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	name, err := CheckName(in.First, in.Last)
	if err != nil {
		return nil, err
	}
	if err := CheckUsername(in.Username); err != nil {
		return nil, err
	}
	if err := s.checkRole(v, in.Role); err != nil {
		return nil, err
	}
	if err := in.contacts.check(); err != nil {
		return nil, err
	}
	if in.Email != nil && *in.Email != "" {
		if taken, err := s.db.EmailTaken(*in.Email, 0, store.Typed); err != nil {
			return nil, err
		} else if taken {
			return nil, store.ErrEmailTaken
		}
	}
	if in.Send != "" {
		if a := map[string]*string{store.Email: in.Email, store.Phone: in.Phone}[in.Send]; a == nil || *a == "" {
			return nil, bad("Enter where to send the invite.")
		}
		if err := s.canSend(in.Send); err != nil {
			return nil, err
		}
	}
	id, err := s.db.AddPerson(in.Username, name, in.Role, in.RequireCode, in.Groups)
	if err != nil {
		return nil, err
	}
	// IDs can be used again, so make sure nothing is left of whoever had this one.
	if err := os.Remove(s.wallpaperPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Added "+name.String())
	u, err := s.db.UserByID(id)
	if err != nil {
		return nil, err
	}
	if err := s.setContacts(v, u, in.contacts); err != nil {
		return nil, err
	}
	if err := s.handled(v, u); err != nil {
		return nil, err
	}
	why := ""
	if in.Send != "" {
		if u, err = s.db.UserByID(id); err != nil {
			return nil, err
		}
		err := s.sendPersonLink(v.Request, v.user, u, in.Send)
		if err == nil {
			return map[string]any{"id": id, "sent": u.On(in.Send).Address}, nil
		}
		// The account is there now, so give them a link to pass on instead.
		if why = "The invite couldn't be sent."; errors.As(err, &problem{}) {
			why = err.Error()
		}
	}
	out, err := s.link(u, "/join", store.InviteTTL)
	if err != nil {
		return nil, err
	}
	out["id"], out["problem"] = id, why
	return out, nil
}

// person finds who a request is about, and stops a People manager from touching anyone who has a role, themselves included.
func (s *Server) person(v *visit) (*store.User, error) {
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	u, err := s.db.UserByID(id)
	if err == nil && !v.user.Admin() && u.Role != store.Member {
		return nil, problem{403, "Only admins can change accounts with an admin role.", false}
	}
	return u, err
}

// handled notes when a People manager can get into someone's account. See SavePerson.
func (s *Server) handled(v *visit, u *store.User) error {
	if v.user.Admin() {
		return nil
	}
	return s.db.Handled(u.ID)
}

// inTurn runs changes to people one at a time, so nobody's role changes between checking it and acting on it.
func (s *Server) inTurn(h handler) handler {
	return func(v *visit) (any, error) {
		s.peopleMu.Lock()
		defer s.peopleMu.Unlock()
		return h(v)
	}
}

func (s *Server) checkRole(v *visit, role string) error {
	if store.RoleNames[role] == "" {
		return bad("Choose a role.")
	}
	if role != store.Member && !v.user.Admin() {
		return problem{403, "Only admins can assign roles.", false}
	}
	return nil
}

func (s *Server) setPersonGroups(v *visit) (any, error) {
	var in struct{ Groups []int64 }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if in.Groups == nil {
		return nil, notUnderstood
	}
	u, err := s.person(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.SetPersonGroups(u.ID, in.Groups); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed "+u.Name+"'s groups")
	return nil, nil
}

// setPersonApps is part of managing apps, so it works on anyone.
func (s *Server) setPersonApps(v *visit) (any, error) {
	var in struct{ Apps []int64 }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if in.Apps == nil {
		return nil, notUnderstood
	}
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	u, err := s.db.UserByID(id)
	if err != nil {
		return nil, err
	}
	if err := s.db.SetPersonApps(u.ID, in.Apps); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed "+u.Name+"'s apps")
	return nil, nil
}

func (s *Server) savePerson(v *visit) (any, error) {
	var in struct {
		First, Last, Role     string
		Disabled, RequireCode bool
		contacts
	}
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	u, err := s.person(v)
	if err != nil {
		return nil, err
	}
	name, err := CheckName(in.First, in.Last)
	if err != nil {
		return nil, err
	}
	if err := s.checkRole(v, in.Role); err != nil {
		return nil, err
	}
	if u.ID == v.user.ID && (in.Role != u.Role || in.Disabled) {
		return nil, bad("You can't disable your own account or change your own role.")
	}
	if err := in.contacts.check(); err != nil {
		return nil, err
	}
	if err := s.setContacts(v, u, in.contacts); err != nil {
		return nil, err
	}
	again, err := s.db.SavePerson(u.ID, name, in.Role, in.Disabled, in.RequireCode, true)
	if err != nil {
		return nil, err
	}
	who := name.String()
	what := "Changed " + who
	switch {
	case in.Disabled && !u.Disabled:
		what = "Disabled " + who + "'s account"
	case !in.Disabled && u.Disabled:
		what = "Enabled " + who + "'s account"
	case in.Role != u.Role:
		what = "Changed " + who + "'s role to " + store.RoleNames[in.Role]
	}
	s.log(v.Request, v.user.Name, true, "Admin", what)
	if again {
		s.log(v.Request, v.user.Name, true, "Admin", "Reset how "+who+" signs in, because a people manager had set up their account")
	}
	if again && !in.Disabled {
		if u, err = s.db.UserByID(u.ID); err != nil {
			return nil, err
		}
		return s.link(u, "/join", store.InviteTTL)
	}
	return nil, nil
}

func (s *Server) removePerson(v *visit) (any, error) {
	u, err := s.person(v)
	if err != nil {
		return nil, err
	}
	if u.ID == v.user.ID {
		return nil, bad("You can't delete your own account.")
	}
	if err := s.db.RemovePerson(u.ID); err != nil {
		return nil, err
	}
	if err := os.Remove(s.wallpaperPath(u.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Deleted "+u.Name+"'s account")
	return nil, nil
}

// personLink invites someone who hasn't finished joining, or lets someone who is locked out back in.
func (s *Server) personLink(v *visit) (any, error) {
	u, err := s.person(v)
	if err != nil {
		return nil, err
	}
	page, ttl, what := "/recover", 24*time.Hour, "Made a recovery link for "
	if !u.Enrolled() {
		page, ttl, what = "/join", store.InviteTTL, "Made an invite link for "
	}
	if err := s.handled(v, u); err != nil {
		return nil, err
	}
	out, err := s.link(u, page, ttl)
	if err == nil {
		s.log(v.Request, v.user.Name, true, "Admin", what+u.Name)
	}
	return out, err
}

func (s *Server) signOutPerson(v *visit) (any, error) {
	u, err := s.person(v)
	if err != nil {
		return nil, err
	}
	keep := ""
	if u.ID == v.user.ID {
		keep = v.session.Hash
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Signed out "+u.Name)
	return nil, s.db.EndOtherSessions(u.ID, keep)
}

func (s *Server) setSettings(v *visit) (any, error) {
	var in struct{ RequireCode, EmailLinks, MessageCodes, RememberUsername *bool }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	can, err := s.db.Sending()
	if err != nil {
		return nil, err
	}
	if in.EmailLinks != nil && *in.EmailLinks && !can.Email || in.MessageCodes != nil && *in.MessageCodes && !can.Email && !can.Texts {
		return nil, bad("Set up email or text messages first.")
	}
	for _, x := range []struct {
		to      *bool
		set     func(bool) error
		on, off string
	}{
		{in.RequireCode, s.db.SetCodeForAll, "Required two-factor authentication", "Made two-factor authentication optional"},
		{in.EmailLinks, s.db.SetEmailLinks, "Enabled sign-in links by email", "Disabled sign-in links by email"},
		{in.MessageCodes, s.db.SetMessageCodes, "Enabled sign-in codes by email and text", "Disabled sign-in codes by email and text"},
		{in.RememberUsername, s.db.SetRememberUsername, "Enabled remembering the last username", "Disabled remembering the last username"},
	} {
		if x.to == nil {
			continue
		}
		if err := x.set(*x.to); err != nil {
			return nil, err
		}
		what := x.off
		if *x.to {
			what = x.on
		}
		s.log(v.Request, v.user.Name, true, "Admin", what)
	}
	return nil, nil
}

// ---- pictures for apps

var imageRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (s *Server) addImage(v *visit) (any, error) {
	limit, name := int64(1<<20), "1 MB"
	if !v.user.CanApps() { // plenty for what the page makes, and it can't fill the disk
		limit, name = 256<<10, "256 KB"
	}
	b, err := io.ReadAll(http.MaxBytesReader(v.w, v.Body, limit))
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return nil, bad("That image is too large. The limit is " + name + ".")
	} else if err != nil {
		return nil, err
	}
	// No SVG here: the page turns those into PNGs first, because an SVG can carry scripts.
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, http.DetectContentType(b)) {
		return nil, bad("Use a JPEG, PNG or WebP image.")
	}
	id, err := s.db.AddImage(b)
	return map[string]string{"icon": "image:" + id}, err
}

// image is public, because the sign-in page shows the app someone is signing in to.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	b, err := s.db.Image(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Write(b)
}
