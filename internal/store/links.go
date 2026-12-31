package store

import (
	"database/sql"
	"errors"
	"strings"
)

// Accounts elsewhere that someone can sign in with, and the codes they keep for when they lose their second step.

const (
	Google = "google"
	GitHub = "github"
)

// Provider is what Google or GitHub gave the admin for this server.
type Provider struct {
	ClientID string `json:"clientId"`
	Secret   string `json:"secret,omitempty"`
}

// Provider gives ErrNotFound until it's set up. The name has to be one of the above.
func (s *Store) Provider(name string) (*Provider, error) {
	p := &Provider{}
	return p, s.setting(name, p)
}
func (s *Store) SetProvider(name string, p *Provider) error { return s.set(name, p) }
func (s *Store) RemoveProvider(name string) error           { return s.clear(name) }

// Providers lists the ones that are set up.
func (s *Store) Providers() ([]string, error) {
	out := []string{}
	rows, err := s.db.Query(`SELECT key FROM settings WHERE key IN (?,?) ORDER BY key DESC`, Google, GitHub)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) SetRememberUsername(on bool) error { return s.flag("remember_username", on) }
func (s *Store) RememberUsername() (on bool, err error) {
	err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM settings WHERE key='remember_username' AND value='1')`).Scan(&on)
	return
}

// Link is an account at a provider that belongs to someone here. Its owner has always got a password or a passkey as well.
type Link struct {
	Provider string `json:"provider"`
	Name     string `json:"name"` // only to recognize it: the provider's own id is what counts
	Created  int64  `json:"created"`
	LastUsed int64  `json:"lastUsed"`
}

// ErrLinked means the account at the provider is someone else's here.
var ErrLinked = errors.New("already linked to another account")

func (s *Store) Links(userID int64) ([]Link, error) {
	out := []Link{}
	rows, err := s.db.Query(`SELECT provider,name,created,last_used FROM links WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.Provider, &l.Name, &l.Created, &l.LastUsed); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// AddLink replaces the one they had with that provider.
func (s *Store) AddLink(userID int64, provider, subject, name string) error {
	return s.tx(func(tx *sql.Tx) error {
		var taken bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM links WHERE provider=? AND subject=? AND user_id<>?)`, provider, subject, userID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrLinked
		}
		if _, err := tx.Exec(`DELETE FROM links WHERE provider=? AND user_id=?`, provider, userID); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO links(provider,subject,user_id,name,created) VALUES(?,?,?,?,?)`, provider, subject, userID, name, now())
		return err
	})
}

func (s *Store) RemoveLink(userID int64, provider string) error {
	return s.removing(userID, `DELETE FROM links WHERE provider=? AND user_id=?`, provider, userID)
}

func (s *Store) UserByLink(provider, subject string) (*User, error) {
	var id int64
	err := s.db.QueryRow(`SELECT user_id FROM links WHERE provider=? AND subject=?`, provider, subject).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return s.UserByID(id)
}

// UsedLink notes the time, and the name in case it changed.
func (s *Store) UsedLink(provider, subject, name string) error {
	_, err := s.db.Exec(`UPDATE links SET last_used=?,name=? WHERE provider=? AND subject=?`, now(), name, provider, subject)
	return err
}

// ---- backup codes

// SetBackupCodes replaces every code they had. Only someone with a second step can have any.
func (s *Store) SetBackupCodes(userID int64, codes []string) error {
	return s.tx(func(tx *sql.Tx) error {
		u, err := getUser(tx, `id=?`, userID)
		if err != nil {
			return err
		}
		if !u.HasCode() {
			return ErrNoCode
		}
		if _, err := tx.Exec(`DELETE FROM backup_codes WHERE user_id=?`, userID); err != nil {
			return err
		}
		for _, c := range codes {
			if _, err := tx.Exec(`INSERT INTO backup_codes(user_id,hash) VALUES(?,?)`, userID, backupHash(c)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ErrNoCode means there's no second step for backup codes to stand in for.
var ErrNoCode = errors.New("no second step")

// UseBackupCode spends a code. It's gone in the same step that finds it, so two sign-ins at once can't both have it.
func (s *Store) UseBackupCode(userID int64, code string) (bool, error) {
	r, err := s.db.Exec(`DELETE FROM backup_codes WHERE user_id=? AND hash=?`, userID, backupHash(code))
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

// backupHash ignores how the code was typed: its case, and the dash or spaces in it.
func backupHash(code string) string {
	return hashToken("backup " + strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(strings.TrimSpace(code))))
}

// dropBackup removes the codes of someone who no longer has a second step.
func dropBackup(tx *sql.Tx, userID int64) error {
	_, err := tx.Exec(`DELETE FROM backup_codes WHERE user_id=?`, userID)
	return err
}

// PasskeyOffered notes that someone was asked whether they want a passkey, so they aren't asked again.
func (s *Store) PasskeyOffered(userID int64) error {
	return one(s.db.Exec(`UPDATE users SET prefs=json_set(CASE WHEN json_valid(prefs) THEN prefs ELSE '{}' END,'$.asked',json('true')) WHERE id=?`, userID))
}
