package store

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/subtle"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// Client is an app that signs people in through OpenID Connect.
type Client struct {
	AppID     int64    `json:"-"`
	App       string   `json:"-"`
	Icon      string   `json:"-"`
	Color     string   `json:"-"`
	ID        string   `json:"clientId"`
	Redirects []string `json:"redirects"`
	secret    string
}

// SecretIs compares in constant time.
func (c *Client) SecretIs(s string) bool {
	return subtle.ConstantTimeCompare([]byte(hashToken(s)), []byte(c.secret)) == 1
}

func (s *Store) client(where string, arg any) (*Client, error) {
	c := &Client{}
	var list string
	err := s.db.QueryRow(`SELECT c.app_id,a.name,a.icon,a.color,c.client_id,c.secret_hash,c.redirects FROM clients c JOIN apps a ON a.id=c.app_id WHERE `+where, arg).
		Scan(&c.AppID, &c.App, &c.Icon, &c.Color, &c.ID, &c.secret, &list)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return c, json.Unmarshal([]byte(list), &c.Redirects)
}

func (s *Store) Client(clientID string) (*Client, error)   { return s.client(`c.client_id=?`, clientID) }
func (s *Store) ClientForApp(appID int64) (*Client, error) { return s.client(`c.app_id=?`, appID) }

// NewSecret starts with a letter and holds only letters and digits, so it is safe to paste into a shell.
func NewSecret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return "sk" + hex.EncodeToString(b)
}

func (s *Store) AddClient(appID int64, clientID, secret string, redirects []string) error {
	list, err := json.Marshal(redirects)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO clients VALUES(?,?,?,?,?)`, appID, clientID, hashToken(secret), string(list), now())
	return err
}

func (s *Store) SetRedirects(appID int64, redirects []string) error {
	list, err := json.Marshal(redirects)
	if err != nil {
		return err
	}
	return one(s.db.Exec(`UPDATE clients SET redirects=? WHERE app_id=?`, string(list), appID))
}

func (s *Store) SetSecret(appID int64, secret string) error {
	return one(s.db.Exec(`UPDATE clients SET secret_hash=? WHERE app_id=?`, hashToken(secret), appID))
}

// SigningKey returns the key that signs ID tokens, making it the first time.
func (s *Store) SigningKey() (*rsa.PrivateKey, error) {
	var der []byte
	err := s.db.QueryRow(`SELECT der FROM signing_keys ORDER BY id DESC LIMIT 1`).Scan(&der)
	if errors.Is(err, sql.ErrNoRows) {
		key, err := rsa.GenerateKey(rand.Reader, 3072)
		if err != nil {
			return nil, err
		}
		if der, err = x509.MarshalPKCS8PrivateKey(key); err != nil {
			return nil, err
		}
		_, err = s.db.Exec(`INSERT INTO signing_keys(der,created) VALUES(?,?)`, der, now())
		return key, err
	} else if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	r, ok := key.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("the stored signing key isn't an RSA key")
	}
	return r, nil
}
