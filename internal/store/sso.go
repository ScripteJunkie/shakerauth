package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// SAMLApp is an app that signs people in through SAML.
type SAMLApp struct {
	AppID     int64    `json:"-"`
	EntityID  string   `json:"entityId"`
	Addresses []string `json:"addresses"` // where answers may be sent; the first is the usual one
	NameID    string   `json:"nameId"`    // what it knows people by: "username", "email" or "id"
}

func (s *Store) saml(where string, arg any) (*SAMLApp, error) {
	a := &SAMLApp{}
	var list string
	err := s.db.QueryRow(`SELECT app_id,entity_id,addresses,name_id FROM saml WHERE `+where, arg).Scan(&a.AppID, &a.EntityID, &list, &a.NameID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return a, json.Unmarshal([]byte(list), &a.Addresses)
}

func (s *Store) SAMLBy(entityID string) (*SAMLApp, error) { return s.saml(`entity_id=?`, entityID) }
func (s *Store) SAMLForApp(appID int64) (*SAMLApp, error) { return s.saml(`app_id=?`, appID) }

func (s *Store) SetSAML(a SAMLApp) error {
	list, err := json.Marshal(a.Addresses)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO saml VALUES(?,?,?,?,?) ON CONFLICT(app_id) DO UPDATE SET entity_id=excluded.entity_id,addresses=excluded.addresses,name_id=excluded.name_id`,
		a.AppID, a.EntityID, string(list), a.NameID, now())
	return err
}

// SAMLCertificate is nil until it's made.
func (s *Store) SAMLCertificate() (der []byte, err error) {
	if err = s.setting("saml_certificate", &der); errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return
}
func (s *Store) SetSAMLCertificate(der []byte) error { return s.set("saml_certificate", der) }

// Gate is an app without a sign-in of its own, whose reverse proxy asks us about each request.
type Gate struct {
	AppID        int64
	Scheme, Host string
}

func (g *Gate) Address() string { return g.Scheme + "://" + g.Host }

func (s *Store) gate(where string, arg any) (*Gate, error) {
	g := &Gate{}
	err := s.db.QueryRow(`SELECT app_id,scheme,host FROM gates WHERE `+where, arg).Scan(&g.AppID, &g.Scheme, &g.Host)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return g, err
}

func (s *Store) GateAt(host string) (*Gate, error)     { return s.gate(`host=?`, host) }
func (s *Store) GateForApp(appID int64) (*Gate, error) { return s.gate(`app_id=?`, appID) }

// GateHosts lists every protected address by its app.
func (s *Store) GateHosts() (map[int64]string, error) {
	rows, err := s.db.Query(`SELECT app_id,host FROM gates`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var host string
		if err := rows.Scan(&id, &host); err != nil {
			return nil, err
		}
		out[id] = host
	}
	return out, rows.Err()
}

func (s *Store) SetGate(g Gate) error {
	_, err := s.db.Exec(`INSERT INTO gates VALUES(?,?,?,?) ON CONFLICT(app_id) DO UPDATE SET scheme=excluded.scheme,host=excluded.host`, g.AppID, g.Scheme, g.Host, now())
	return err
}

// NewGateSession gives an app's address its own token, so it never sees the real session.
func (s *Store) NewGateSession(appID int64, sessionHash string) (string, error) {
	token, hash := Token()
	_, err := s.db.Exec(`INSERT INTO gate_sessions VALUES(?,?,?)`, hash, sessionHash, appID)
	return token, err
}

// GateSession finds who holds a token for this app, if they're still signed in here.
func (s *Store) GateSession(appID int64, token string) (*User, error) {
	var hash string
	err := s.db.QueryRow(`SELECT session_hash FROM gate_sessions WHERE token_hash=? AND app_id=?`, hashToken(token), appID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	_, u, err := s.sessionBy(hash)
	return u, err
}

// RemoveSSO turns off whichever kind an app has.
func (s *Store) RemoveSSO(appID int64) error {
	return s.tx(func(tx *sql.Tx) error {
		for _, t := range []string{"clients", "saml", "gates"} {
			if _, err := tx.Exec(`DELETE FROM `+t+` WHERE app_id=?`, appID); err != nil {
				return err
			}
		}
		return nil
	})
}
