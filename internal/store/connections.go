package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Connection is how the server reads an app's numbers for its widgets.
type Connection struct {
	Kind     string  `json:"kind"`
	Address  string  `json:"address"`
	User     string  `json:"user"`
	Secret   string  `json:"secret,omitempty"`
	Insecure bool    `json:"insecure"` // accept a certificate nobody vouches for, as Proxmox has by default
	Auth     string  `json:"auth"`     // custom: how the key is sent
	Header   string  `json:"header"`   // custom: the header or parameter it's sent in
	Fields   []Field `json:"fields"`   // values someone added
}

// Field is a value somebody chose from one of an app's answers.
type Field struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Pick string `json:"pick"`
	Unit string `json:"unit"`
}

func (s *Store) Connection(appID int64) (*Connection, error) {
	c, fields := &Connection{}, ""
	err := s.db.QueryRow(`SELECT kind,address,user,secret,insecure,auth,header,fields FROM connections WHERE app_id=?`, appID).
		Scan(&c.Kind, &c.Address, &c.User, &c.Secret, &c.Insecure, &c.Auth, &c.Header, &fields)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return c, json.Unmarshal([]byte(fields), &c.Fields)
}

func (s *Store) SetConnection(appID int64, c *Connection) error {
	if c.Fields == nil {
		c.Fields = []Field{}
	}
	fields, err := json.Marshal(c.Fields)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT OR REPLACE INTO connections(app_id,kind,address,user,secret,insecure,auth,header,fields) VALUES(?,?,?,?,?,?,?,?,?)`,
		appID, c.Kind, c.Address, c.User, c.Secret, c.Insecure, c.Auth, c.Header, string(fields))
	return err
}

func (s *Store) RemoveConnection(appID int64) error {
	return one(s.db.Exec(`DELETE FROM connections WHERE app_id=?`, appID))
}
