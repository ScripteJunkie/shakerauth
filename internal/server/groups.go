package server

import (
	"strings"
	"unicode/utf8"

	"shakerauth/internal/store"
)

func (s *Server) groups(v *visit) (any, error) { return s.db.Groups() }

// CheckGroup tidies a group's name and description, or says what is wrong with them.
func CheckGroup(name, description string) (string, string, error) {
	name, description = strings.TrimSpace(name), strings.TrimSpace(description)
	if !plain(name + description) {
		return "", "", bad("Names and descriptions can't have line breaks or hidden characters.")
	}
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return "", "", bad("Enter a group name, up to 60 characters.")
	}
	if utf8.RuneCountInString(description) > 200 {
		return "", "", bad("Keep the description under 200 characters.")
	}
	return name, description, nil
}

func readGroup(v *visit) (string, string, error) {
	var in struct{ Name, Description string }
	if err := read(v.Request, &in); err != nil {
		return "", "", err
	}
	return CheckGroup(in.Name, in.Description)
}

func (s *Server) pathGroup(v *visit) (*store.Group, error) {
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	return s.db.Group(id)
}

func (s *Server) addGroup(v *visit) (any, error) {
	name, about, err := readGroup(v)
	if err != nil {
		return nil, err
	}
	g, err := s.db.AddGroup(name, about)
	if err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Added the group "+name)
	return g, nil
}

func (s *Server) saveGroup(v *visit) (any, error) {
	name, about, err := readGroup(v)
	if err != nil {
		return nil, err
	}
	g, err := s.pathGroup(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.SaveGroup(g.ID, name, about); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed the group "+name)
	return nil, nil
}

func (s *Server) setGroupPeople(v *visit) (any, error) {
	var in struct{ People []int64 }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if in.People == nil {
		return nil, notUnderstood
	}
	g, err := s.pathGroup(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.SetGroupPeople(g.ID, in.People, !v.user.Admin()); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed members of "+g.Name)
	return nil, nil
}

func (s *Server) setGroupApps(v *visit) (any, error) {
	var in struct{ Apps []int64 }
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if in.Apps == nil {
		return nil, notUnderstood
	}
	g, err := s.pathGroup(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.SetGroupApps(g.ID, in.Apps); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Changed apps for "+g.Name)
	return nil, nil
}

func (s *Server) removeGroup(v *visit) (any, error) {
	g, err := s.pathGroup(v)
	if err != nil {
		return nil, err
	}
	if err := s.db.RemoveGroup(g.ID, !v.user.Admin()); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Deleted the group "+g.Name)
	return nil, nil
}
