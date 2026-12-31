package server

// Setting up single sign-on for an app: OpenID Connect, SAML, or a reverse proxy that asks us. An app has one of them.

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"shakerauth/internal/store"
)

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// addresses checks the ones someone typed. Sign-ins are only ever sent to these.
func addresses(list []string) ([]string, error) {
	var out []string
	for _, x := range list {
		if x = strings.TrimSpace(x); x == "" {
			continue
		}
		u, err := url.Parse(x)
		if err != nil || u.Host == "" || u.User != nil || strings.Contains(x, "#") || strings.Contains(x, "*") || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, bad(fmt.Sprintf("%q isn't a full address. Use one like https://pve.example.com:8006.", x))
		}
		ip, err := netip.ParseAddr(u.Hostname())
		if u.Scheme == "http" && u.Hostname() != "localhost" && !(err == nil && (ip.IsPrivate() || ip.IsLoopback())) {
			return nil, bad(fmt.Sprintf("%s needs https, or anyone on the network could read the sign-in.", x))
		}
		// Browsers send hosts in lower case and leave out default ports, so store them that way.
		u.Host = strings.ToLower(u.Host)
		if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
			u.Host = u.Host[:strings.LastIndex(u.Host, ":")]
		}
		if x = u.String(); !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	if len(out) == 0 || len(out) > 20 {
		return nil, bad("Enter between 1 and 20 addresses.")
	}
	return out, nil
}

type ssoInput struct {
	Type      string // "oidc", "saml" or "proxy"
	Redirects []string
	EntityID  string
	Addresses []string
	NameID    string
	Address   string
}

func (s *Server) ssoApp(v *visit) (*store.App, error) {
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	return s.db.App(id)
}

func (s *Server) getSSO(v *visit) (any, error) {
	a, err := s.ssoApp(v)
	if err != nil {
		return nil, err
	}
	switch a.SSO {
	case "oidc":
		return s.db.ClientForApp(a.ID)
	case "saml":
		return s.db.SAMLForApp(a.ID)
	case "proxy":
		g, err := s.db.GateForApp(a.ID)
		if err != nil {
			return nil, err
		}
		return map[string]string{"address": g.Address()}, nil
	}
	return nil, store.ErrNotFound
}

func (s *Server) addSSO(v *visit) (any, error) {
	a, err := s.ssoApp(v)
	if err != nil {
		return nil, err
	}
	var in ssoInput
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	if a.SSO != "" {
		return nil, problem{409, "Single sign-on is already set up for this app.", false}
	}
	var out any
	switch in.Type {
	case "oidc":
		out, err = s.addClient(a, in)
	case "saml":
		out, err = s.setSAML(a, in)
	case "proxy":
		out, err = s.setGate(a, in)
	default:
		err = bad("Choose a type.")
	}
	if err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Set up single sign-on for "+a.Name)
	return out, nil
}

func (s *Server) saveSSO(v *visit) (any, error) {
	a, err := s.ssoApp(v)
	if err != nil {
		return nil, err
	}
	var in ssoInput
	if err := read(v.Request, &in); err != nil {
		return nil, err
	}
	done := func(err error) error {
		if err == nil {
			s.log(v.Request, v.user.Name, true, "Admin", "Changed single sign-on for "+a.Name)
		}
		return err
	}
	switch a.SSO {
	case "oidc":
		list, err := addresses(in.Redirects)
		if err != nil {
			return nil, err
		}
		return nil, done(s.db.SetRedirects(a.ID, list))
	case "saml":
		out, err := s.setSAML(a, in)
		return out, done(err)
	case "proxy":
		out, err := s.setGate(a, in)
		return out, done(err)
	}
	return nil, store.ErrNotFound
}

func (s *Server) addClient(a *store.App, in ssoInput) (any, error) {
	list, err := addresses(in.Redirects)
	if err != nil {
		return nil, err
	}
	clientID := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(a.Name), "-"), "-")
	if clientID == "" {
		clientID = "app"
	}
	if _, err := s.db.Client(clientID); err == nil {
		clientID += "-" + strconv.FormatInt(a.ID, 10)
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	secret := store.NewSecret()
	if err := s.db.AddClient(a.ID, clientID, secret, list); err != nil {
		return nil, err
	}
	return map[string]any{"clientId": clientID, "redirects": list, "secret": secret}, nil
}

func (s *Server) setSAML(a *store.App, in ssoInput) (any, error) {
	list, err := addresses(in.Addresses)
	if err != nil {
		return nil, err
	}
	x := store.SAMLApp{AppID: a.ID, EntityID: strings.TrimSpace(in.EntityID), Addresses: list, NameID: in.NameID}
	if x.EntityID == "" || len(x.EntityID) > 1024 {
		return nil, bad("Enter the app's entity ID.")
	}
	if _, ok := samlNames[x.NameID]; !ok {
		return nil, bad("Choose a name ID.")
	}
	if other, err := s.db.SAMLBy(x.EntityID); err == nil && other.AppID != a.ID {
		return nil, problem{409, "Another app already has that entity ID.", false}
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return x, s.db.SetSAML(x)
}

func (s *Server) setGate(a *store.App, in ssoInput) (any, error) {
	list, err := addresses([]string{in.Address})
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(list[0])
	if err != nil {
		return nil, err
	}
	g := store.Gate{AppID: a.ID, Scheme: u.Scheme, Host: u.Host}
	// Cookies are shared by every port of a name, so a name can only have one app.
	if own, err := url.Parse(s.cfg.URL); err != nil || own.Hostname() == u.Hostname() {
		return nil, bad("That's ShakerAuth's own name. Give the app a name of its own.")
	}
	hosts, err := s.db.GateHosts()
	if err != nil {
		return nil, err
	}
	for id, h := range hosts {
		if o, err := url.Parse("//" + h); id != a.ID && (err != nil || o.Hostname() == u.Hostname()) {
			return nil, problem{409, "Another app already has that name. Each needs its own.", false}
		}
	}
	return map[string]string{"address": g.Address()}, s.db.SetGate(g)
}

func (s *Server) newSecret(v *visit) (any, error) {
	id, err := pathID(v)
	if err != nil {
		return nil, err
	}
	secret := store.NewSecret()
	if err := s.db.SetSecret(id, secret); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Replaced an app's client secret")
	return map[string]string{"secret": secret}, nil
}

func (s *Server) removeSSO(v *visit) (any, error) {
	a, err := s.ssoApp(v)
	if err != nil {
		return nil, err
	}
	if a.SSO == "" {
		return nil, store.ErrNotFound
	}
	if err := s.db.RemoveSSO(a.ID); err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Admin", "Turned off single sign-on for "+a.Name)
	return nil, nil
}
