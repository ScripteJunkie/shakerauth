package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

var (
	ErrTaken     = errors.New("that username is taken")
	ErrLastAdmin = errors.New("there must be an admin who can sign in")
	ErrOff       = errors.New("that account is turned off")
	ErrChanged   = errors.New("that account changed in the meantime")
)

const InviteTTL = 3 * 24 * time.Hour

// Person is one row of the admin's list.
type Person struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	Name         string  `json:"name"` // the first and last name together
	First        string  `json:"first"`
	Last         string  `json:"last"`
	Nickname     string  `json:"nickname"`
	Email        string  `json:"email"`
	EmailOK      bool    `json:"emailVerified"`
	Phone        string  `json:"phone"`
	PhoneOK      bool    `json:"phoneVerified"`
	Role         string  `json:"role"`
	Disabled     bool    `json:"disabled"`
	RequireCode  bool    `json:"requireCode"`
	Passkeys     int     `json:"passkeys"`
	Password     bool    `json:"password"`
	Code         bool    `json:"code"`
	LastLogin    int64   `json:"lastLogin"`
	InviteExpiry int64   `json:"inviteExpiry"`
	Groups       []int64 `json:"groups"` // custom ones
	Apps         []int64 `json:"apps"`   // assigned straight to them
}

func (s *Store) People() ([]Person, error) {
	groups, err := pairs(s.db, `SELECT user_id,group_id FROM group_people ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	apps, err := pairs(s.db, `SELECT user_id,app_id FROM app_people ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id,username,name,first_name,last_name,nickname,email,email_state=2,phone,phone_state=2,role,disabled,require_code,
		(SELECT count(*) FROM passkeys WHERE user_id=users.id),password_hash<>'',totp_secret<>'' OR `+emailCodes+` OR `+phoneCodes+`,last_login,
		coalesce((SELECT max(expires) FROM recovery WHERE user_id=users.id AND kind='' AND expires>?),0)
		FROM users ORDER BY name COLLATE NOCASE`, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		if err := rows.Scan(&p.ID, &p.Username, &p.Name, &p.First, &p.Last, &p.Nickname, &p.Email, &p.EmailOK, &p.Phone, &p.PhoneOK, &p.Role, &p.Disabled, &p.RequireCode, &p.Passkeys, &p.Password, &p.Code, &p.LastLogin, &p.InviteExpiry); err != nil {
			return nil, err
		}
		p.Groups, p.Apps = list(groups[p.ID]), list(apps[p.ID])
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AddPerson(username string, name FullName, role string, requireCode bool, groups []int64) (id int64, err error) {
	handle := make([]byte, 64)
	rand.Read(handle)
	err = s.tx(func(tx *sql.Tx) error {
		var taken bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE username=?)`, username).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrTaken
		}
		r, err := tx.Exec(`INSERT INTO users(handle,username,name,first_name,last_name,role,require_code,created) VALUES(?,?,?,?,?,?,?,?)`, handle, username, name.String(), name.First, name.Last, role, requireCode, now())
		if err != nil {
			return err
		}
		if id, err = r.LastInsertId(); err != nil {
			return err
		}
		return personGroups(tx, id, groups)
	})
	return
}

// changing runs an update, then undoes it if nobody could run the place any more.
func (s *Store) changing(fn func(*sql.Tx) error) error {
	return s.tx(func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM users u WHERE role='admin' AND disabled=0 AND (password_hash<>'' OR EXISTS(SELECT 1 FROM passkeys WHERE user_id=u.id)))`).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrLastAdmin
		}
		return nil
	})
}

// SavePerson also signs someone out when it turns their account off. That cancels their links, and so does a new role:
// whoever made a link for a member mustn't be able to use it on an admin. For the same reason someone who gets a role has to
// verify their email and phone again, because a people manager could have chosen them. They're signed out too, and if a people
// manager ever handled their account, start has them join again: a password, passkey or connected account could be the manager's.
func (s *Store) SavePerson(id int64, name FullName, role string, disabled, requireCode, start bool) (again bool, err error) {
	return again, s.changing(func(tx *sql.Tx) error {
		if role != Member {
			if err := tx.QueryRow(`SELECT count(*)>0 FROM users WHERE id=? AND role='member' AND handled=1`, id).Scan(&again); err != nil {
				return err
			}
			if again = again && start; again {
				for _, q := range []string{`DELETE FROM passkeys WHERE user_id=?`, `DELETE FROM links WHERE user_id=?`, `DELETE FROM backup_codes WHERE user_id=?`,
					`UPDATE users SET password_hash='',totp_secret='',totp_last=0,handled=0 WHERE id=?`} {
					if _, err := tx.Exec(q, id); err != nil {
						return err
					}
				}
			}
			if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id=?1 AND (SELECT role FROM users WHERE id=?1)='member'`, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM recovery WHERE user_id=?1 AND (?2 OR (SELECT role FROM users WHERE id=?1)<>?3)`, id, disabled, role); err != nil {
			return err
		}
		if role != Member {
			if _, err := tx.Exec(`UPDATE users SET email_state=min(email_state,1),email_codes=0,phone_state=min(phone_state,1),phone_codes=0 WHERE id=? AND role='member'`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM backup_codes WHERE user_id=?1 AND (SELECT totp_secret FROM users WHERE id=?1)=''`, id); err != nil {
				return err
			}
		}
		if err := one(tx.Exec(`UPDATE users SET name=?,first_name=?,last_name=?,role=?,disabled=?,require_code=? WHERE id=?`, name.String(), name.First, name.Last, role, disabled, requireCode, id)); err != nil {
			return err
		}
		if !disabled {
			return nil
		}
		_, err := tx.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		return err
	})
}

// SetPersonApps chooses the apps assigned straight to someone. Apps they get from groups aren't affected.
func (s *Store) SetPersonApps(userID int64, apps []int64) error {
	return s.tx(func(tx *sql.Tx) error {
		return replace(tx, `DELETE FROM app_people WHERE user_id=?`, `INSERT OR IGNORE INTO app_people SELECT id,?1 FROM apps WHERE id=?2 AND owner IS NULL`, userID, apps)
	})
}

func (s *Store) RemovePerson(id int64) error {
	return s.changing(func(tx *sql.Tx) error { return one(tx.Exec(`DELETE FROM users WHERE id=?`, id)) })
}

// Handled notes that someone who isn't an admin is about to get a link to this account, or chose how it starts.
func (s *Store) Handled(id int64) error {
	return one(s.db.Exec(`UPDATE users SET handled=1 WHERE id=?`, id))
}

func (s *Store) WasHandled(id int64) (was bool, err error) {
	err = s.db.QueryRow(`SELECT handled=1 AND role='member' FROM users WHERE id=?`, id).Scan(&was)
	return
}

// unchanged makes sure someone is still who a decision was made about. A member who has just become an admin isn't.
func unchanged(tx *sql.Tx, u *User) error {
	var ok bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND role=? AND disabled=0)`, u.ID, u.Role).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrChanged
	}
	return nil
}

// NewLink makes a one-time sign-in link, replacing any earlier one.
func (s *Store) NewLink(u *User, ttl time.Duration) (string, error) {
	if u.Disabled {
		return "", ErrOff
	}
	token, hash := Token()
	return token, s.tx(func(tx *sql.Tx) error {
		if err := unchanged(tx, u); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM recovery WHERE user_id=? AND kind=''`, u.ID); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO recovery(token_hash,user_id,expires) VALUES(?,?,?)`, hash, u.ID, time.Now().Add(ttl).Unix())
		return err
	})
}

func (s *Store) SignedIn(userID int64) error {
	_, err := s.db.Exec(`UPDATE users SET last_login=? WHERE id=?`, now(), userID)
	return err
}

// ---- settings

func (s *Store) CodeForAll() (on bool, err error) {
	err = s.db.QueryRow(codeForAll).Scan(&on)
	return
}

func (s *Store) SetCodeForAll(on bool) error {
	_, err := s.db.Exec(`INSERT INTO settings VALUES('require_code',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, on)
	return err
}

// URL is the address the server last ran at, so commands can print working links.
func (s *Store) URL() (u string, err error) {
	err = s.db.QueryRow(`SELECT value FROM settings WHERE key='url'`).Scan(&u)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func (s *Store) SetURL(u string) error {
	_, err := s.db.Exec(`INSERT INTO settings VALUES('url',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, u)
	return err
}

// ---- pictures for apps, named by their contents

func (s *Store) AddImage(b []byte) (string, error) {
	h := sha256.Sum256(b)
	id := hex.EncodeToString(h[:16])
	_, err := s.db.Exec(`INSERT INTO images VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET created=excluded.created`, id, b, now())
	return id, err
}

func (s *Store) Image(id string) (b []byte, err error) {
	err = s.db.QueryRow(`SELECT data FROM images WHERE id=?`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func (s *Store) HasImage(id string) (ok bool, err error) {
	err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM images WHERE id=?)`, id).Scan(&ok)
	return
}
