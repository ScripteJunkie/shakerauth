// Package store keeps everything ShakerAuth knows in one SQLite file.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrSetupDone  = errors.New("setup is already finished")
	ErrLastMethod = errors.New("this is the only way to sign in")
)

// Each entry runs once, in order. Append only: never edit one that has shipped.
var migrations = []string{`
CREATE TABLE users (
  id INTEGER PRIMARY KEY, handle BLOB NOT NULL UNIQUE,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE, name TEXT NOT NULL,
  is_admin INTEGER NOT NULL DEFAULT 0,
  password_hash TEXT NOT NULL DEFAULT '', totp_secret TEXT NOT NULL DEFAULT '', totp_last INTEGER NOT NULL DEFAULT 0,
  prefs TEXT NOT NULL DEFAULT '{}', created INTEGER NOT NULL);
CREATE TABLE passkeys (
  id TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, data TEXT NOT NULL, created INTEGER NOT NULL, last_used INTEGER NOT NULL DEFAULT 0);
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created INTEGER NOT NULL, last_seen INTEGER NOT NULL, ip TEXT NOT NULL, agent TEXT NOT NULL);
CREATE TABLE recovery (
  token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, expires INTEGER NOT NULL);
CREATE TABLE apps (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, url TEXT NOT NULL, icon TEXT NOT NULL,
  color TEXT NOT NULL DEFAULT '', category TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL);
CREATE TABLE events (
  id INTEGER PRIMARY KEY, at INTEGER NOT NULL, who TEXT NOT NULL, ok INTEGER NOT NULL,
  method TEXT NOT NULL, detail TEXT NOT NULL, ip TEXT NOT NULL, agent TEXT NOT NULL);
CREATE INDEX events_at ON events(at);`, `
CREATE TABLE clients (
  app_id INTEGER PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE, client_id TEXT NOT NULL UNIQUE,
  secret_hash TEXT NOT NULL, redirects TEXT NOT NULL, created INTEGER NOT NULL);
CREATE TABLE signing_keys (id INTEGER PRIMARY KEY, der BLOB NOT NULL, created INTEGER NOT NULL);`, `
ALTER TABLE users ADD COLUMN require_code INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN last_login INTEGER NOT NULL DEFAULT 0;
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE images (id TEXT PRIMARY KEY, data BLOB NOT NULL, created INTEGER NOT NULL);
UPDATE apps SET icon='glyph:app-window' WHERE icon='glyph:app';
UPDATE apps SET icon='glyph:chart-line' WHERE icon='glyph:chart';
UPDATE apps SET icon='glyph:house' WHERE icon='glyph:home';`, `
ALTER TABLE apps ADD COLUMN restricted INTEGER NOT NULL DEFAULT 0;
CREATE TABLE app_people (
  app_id INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, PRIMARY KEY (app_id, user_id)) WITHOUT ROWID;`, `
ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'member';
UPDATE users SET role='admin' WHERE is_admin=1;
ALTER TABLE users DROP COLUMN is_admin;
CREATE TABLE groups (
  id INTEGER PRIMARY KEY, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL UNIQUE COLLATE NOCASE,
  description TEXT NOT NULL DEFAULT '', builtin INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
INSERT INTO groups(id,key,name,description,builtin,created) VALUES
  (1,'everyone','Everyone','All accounts',1,unixepoch()),
  (2,'admins','Admins','People with the Admin role',1,unixepoch());
CREATE TABLE group_people (
  group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, PRIMARY KEY (group_id, user_id)) WITHOUT ROWID;
CREATE INDEX group_people_user ON group_people(user_id);
CREATE TABLE app_groups (
  app_id INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
  group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE, PRIMARY KEY (app_id, group_id)) WITHOUT ROWID;
DELETE FROM app_people WHERE app_id IN (SELECT id FROM apps WHERE restricted=0);
INSERT INTO app_groups SELECT id, CASE restricted WHEN 0 THEN 1 ELSE 2 END FROM apps;
ALTER TABLE apps DROP COLUMN restricted;`, `
CREATE TABLE places (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  app_id INTEGER NOT NULL REFERENCES apps(id) ON DELETE CASCADE,
  slot INTEGER NOT NULL, spot INTEGER NOT NULL, folder TEXT NOT NULL DEFAULT '', PRIMARY KEY (user_id, app_id)) WITHOUT ROWID;
CREATE TABLE widgets (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  slot INTEGER NOT NULL, data TEXT NOT NULL, PRIMARY KEY (user_id, slot)) WITHOUT ROWID;`, `
CREATE TABLE connections (
  app_id INTEGER PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE, kind TEXT NOT NULL, address TEXT NOT NULL,
  user TEXT NOT NULL, secret TEXT NOT NULL, insecure INTEGER NOT NULL);`, `
ALTER TABLE connections ADD COLUMN auth TEXT NOT NULL DEFAULT '';
ALTER TABLE connections ADD COLUMN header TEXT NOT NULL DEFAULT '';
ALTER TABLE connections ADD COLUMN fields TEXT NOT NULL DEFAULT '[]';`, `
ALTER TABLE places ADD COLUMN at TEXT NOT NULL DEFAULT '{}';
ALTER TABLE widgets ADD COLUMN at TEXT NOT NULL DEFAULT '{}';`, `
ALTER TABLE users ADD COLUMN nickname TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '' COLLATE NOCASE;
ALTER TABLE users ADD COLUMN email_state INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN email_codes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN phone TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN phone_state INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN phone_codes INTEGER NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX users_email ON users(email) WHERE email<>'';
ALTER TABLE recovery ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE recovery ADD COLUMN channel TEXT NOT NULL DEFAULT '';
ALTER TABLE recovery ADD COLUMN address TEXT NOT NULL DEFAULT '';`, `
ALTER TABLE users ADD COLUMN first_name TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN last_name TEXT NOT NULL DEFAULT '';
UPDATE users SET name=trim(name);
UPDATE users SET first_name=substr(name,1,instr(name||' ',' ')-1),last_name=trim(substr(name,instr(name||' ',' ')+1));`, `
-- Only photos start out dimmed now. Everything else is dark enough by itself.
UPDATE users SET prefs=json_set(prefs,'$.dim',0) WHERE json_valid(prefs) AND json_extract(prefs,'$.wallpaper') IN
  ('aurora','silk','dunes','stars','rain','clouds','ribbons','glass','dots','contours','dusk','ember','lagoon','orchid','moss','slate');`, `
CREATE TABLE links (
  provider TEXT NOT NULL, subject TEXT NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, created INTEGER NOT NULL, last_used INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (provider, subject)) WITHOUT ROWID;
CREATE UNIQUE INDEX links_user ON links(user_id,provider);
CREATE TABLE backup_codes (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, hash TEXT NOT NULL, PRIMARY KEY (user_id, hash)) WITHOUT ROWID;`, `
-- Set for a link someone added for themselves. Nobody else sees it, not even admins.
ALTER TABLE apps ADD COLUMN owner INTEGER REFERENCES users(id) ON DELETE CASCADE;
CREATE INDEX apps_owner ON apps(owner) WHERE owner IS NOT NULL;`, `
CREATE TABLE saml (
  app_id INTEGER PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE, entity_id TEXT NOT NULL UNIQUE,
  addresses TEXT NOT NULL, name_id TEXT NOT NULL, created INTEGER NOT NULL);
CREATE TABLE gates (
  app_id INTEGER PRIMARY KEY REFERENCES apps(id) ON DELETE CASCADE, scheme TEXT NOT NULL, host TEXT NOT NULL UNIQUE, created INTEGER NOT NULL);
-- What an app's own address knows someone by. It lasts only as long as their session here.
CREATE TABLE gate_sessions (
  token_hash TEXT PRIMARY KEY, session_hash TEXT NOT NULL REFERENCES sessions(token_hash) ON DELETE CASCADE,
  app_id INTEGER NOT NULL REFERENCES gates(app_id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE INDEX gate_sessions_session ON gate_sessions(session_hash);
CREATE INDEX gate_sessions_app ON gate_sessions(app_id);`, `
-- Whether someone who isn't an admin ever made this person's account or a link to it, and so may have a way in.
ALTER TABLE users ADD COLUMN handled INTEGER NOT NULL DEFAULT 0;
UPDATE users SET handled=1 WHERE role='member' AND
  (EXISTS(SELECT 1 FROM users WHERE role='people') OR EXISTS(SELECT 1 FROM events WHERE detail LIKE '%People manager%'));`, `
-- The pet widget is gone.
DELETE FROM widgets WHERE json_extract(data,'$.kind') IN ('pet','fish');`}

const (
	SessionMax  = 30 * 24 * time.Hour
	SessionIdle = 7 * 24 * time.Hour
	// SessionRenew is how long an expired session still says whose it was, so they only have to enter their password.
	SessionRenew = 30 * 24 * time.Hour
	RecoveryTTL  = 15 * time.Minute
)

// Roles decide what someone can manage. They don't decide which apps they can open.
const (
	Admin         = "admin"
	AppManager    = "apps"
	PeopleManager = "people"
	Member        = "member"
)

// RoleNames is every role, with the name people see.
var RoleNames = map[string]string{Admin: "Admin", AppManager: "App manager", PeopleManager: "People manager", Member: "Member"}

type Store struct{ db *sql.DB }

// FullName is someone's name. The last name can be empty.
type FullName struct{ First, Last string }

func (n FullName) String() string { return strings.TrimSpace(n.First + " " + n.Last) }

type User struct {
	ID           int64
	Handle       []byte
	Username     string
	Name         string // the first and last name together
	FullName     FullName
	Nickname     string // empty to use their name
	Email        Contact
	Phone        Contact
	Role         string
	PasswordHash string
	TOTPSecret   string
	Disabled     bool
	CodeRequired bool // by an admin, for this person or for everyone
	Prefs        json.RawMessage
	Passkeys     []Passkey
	BackupCodes  int // how many they have left
}

type Passkey struct {
	ID       string              `json:"id"`
	Name     string              `json:"name"`
	Created  int64               `json:"created"`
	LastUsed int64               `json:"lastUsed"`
	Cred     webauthn.Credential `json:"-"`
}

func (u *User) Admin() bool       { return u.Role == Admin }
func (u *User) CanApps() bool     { return u.Role == Admin || u.Role == AppManager }
func (u *User) CanPeople() bool   { return u.Role == Admin || u.Role == PeopleManager }
func (u *User) CanSettings() bool { return u.Role == Admin }

// Enrolled reports whether the account has any way to sign in.
func (u *User) Enrolled() bool { return u.PasswordHash != "" || len(u.Passkeys) > 0 }

// NeedsCode is true when an admin wants a second step that this person hasn't set up.
// Passkeys already prove two things at once, so only passwords need a code.
func (u *User) NeedsCode() bool {
	return u.CodeRequired && u.PasswordHash != "" && !u.HasCode()
}

// Ready reports whether the account can be used for anything beyond finishing its own setup.
func (u *User) Ready() bool { return !u.Disabled && u.Enrolled() && !u.NeedsCode() }

func (u *User) WebAuthnID() []byte          { return u.Handle }
func (u *User) WebAuthnName() string        { return u.Username }
func (u *User) WebAuthnDisplayName() string { return u.Name }
func (u *User) WebAuthnCredentials() []webauthn.Credential {
	out := make([]webauthn.Credential, len(u.Passkeys))
	for i, p := range u.Passkeys {
		out[i] = p.Cred
	}
	return out
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "shakerauth.db")
	// Create it ourselves so it is private from the first byte.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()
	q := url.Values{"_txlock": {"immediate"}, "_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)"}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath(), RawQuery: q.Encode()}).String())
	if err != nil {
		return nil, err
	}
	s := &Store{db}
	if err := s.upgrade(dir); err != nil {
		db.Close()
		return nil, fmt.Errorf("prepare database: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// upgrade brings an older database up to date, keeping a copy of it from before in backups/.
func (s *Store) upgrade(dir string) error {
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v == 0 || v >= len(migrations) { // new, up to date, or refused by migrate
		return s.migrate()
	}
	dir = filepath.Join(dir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	copied := filepath.Join(dir, fmt.Sprintf("database-v%d-%s.db", v, time.Now().Format("20060102-150405.000")))
	if err := s.Backup(copied); err != nil {
		return fmt.Errorf("back up before upgrading: %w", err)
	}
	if err := s.migrate(); err != nil {
		os.Remove(copied) // nothing changed, and a restart loop shouldn't fill the disk
		return err
	}
	slog.Info("Upgraded the database", "from", v, "to", len(migrations), "backup", copied)
	return nil
}

func (s *Store) migrate() error {
	return s.tx(func(tx *sql.Tx) error {
		var v int
		if err := tx.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
			return err
		}
		if v > len(migrations) {
			return errors.New("this database was made by a newer version of ShakerAuth")
		}
		for ; v < len(migrations); v++ {
			if _, err := tx.Exec(migrations[v]); err != nil {
				return err
			}
		}
		_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v))
		return err
	})
}

func (s *Store) tx(fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Ping proves the database can be read, for health checks.
func (s *Store) Ping() error { var n int; return s.db.QueryRow(`SELECT count(*) FROM users`).Scan(&n) }

// Backup writes a consistent copy while the server keeps running.
func (s *Store) Backup(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // refuses to overwrite
	if err != nil {
		return err
	}
	f.Close()
	_, err = s.db.Exec(`VACUUM INTO ?`, path) // accepts an existing empty file
	return err
}

// Token returns a secret for the browser and the hash we keep.
func Token() (token, hash string) {
	b := make([]byte, 32)
	rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// ---- users

type querier interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

const codeForAll = `SELECT EXISTS(SELECT 1 FROM settings WHERE key='require_code' AND value='1')`

func getUser(q querier, where string, arg any) (*User, error) {
	u := &User{}
	var prefs string
	err := q.QueryRow(`SELECT id,handle,username,name,first_name,last_name,nickname,email,email_state,`+emailCodes+`,phone,phone_state,`+phoneCodes+`,role,password_hash,totp_secret,prefs,disabled,require_code OR (`+codeForAll+`),(SELECT count(*) FROM backup_codes WHERE user_id=users.id) FROM users WHERE `+where, arg).
		Scan(&u.ID, &u.Handle, &u.Username, &u.Name, &u.FullName.First, &u.FullName.Last, &u.Nickname, &u.Email.Address, &u.Email.State, &u.Email.Codes, &u.Phone.Address, &u.Phone.State, &u.Phone.Codes, &u.Role, &u.PasswordHash, &u.TOTPSecret, &prefs, &u.Disabled, &u.CodeRequired, &u.BackupCodes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	u.Prefs = json.RawMessage(prefs)
	rows, err := q.Query(`SELECT id,name,data,created,last_used FROM passkeys WHERE user_id=? ORDER BY created`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Passkey
		var data string
		if err := rows.Scan(&p.ID, &p.Name, &data, &p.Created, &p.LastUsed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &p.Cred); err != nil {
			return nil, err
		}
		u.Passkeys = append(u.Passkeys, p)
	}
	return u, rows.Err()
}

func (s *Store) UserByID(id int64) (*User, error)     { return getUser(s.db, `id=?`, id) }
func (s *Store) UserByName(n string) (*User, error)   { return getUser(s.db, `username=?`, n) }
func (s *Store) UserByHandle(h []byte) (*User, error) { return getUser(s.db, `handle=?`, h) }

const enrolledAdmin = `SELECT EXISTS(SELECT 1 FROM users u WHERE role='admin' AND (password_hash<>'' OR EXISTS(SELECT 1 FROM passkeys WHERE user_id=u.id)))`

// SetupDone is true once an admin exists who can actually sign in.
func (s *Store) SetupDone() (done bool, err error) {
	err = s.db.QueryRow(enrolledAdmin).Scan(&done)
	return
}

// CreateFirstAdmin replaces any admin left over from an abandoned setup.
func (s *Store) CreateFirstAdmin(username string, name FullName) (id int64, err error) {
	handle := make([]byte, 64)
	rand.Read(handle)
	err = s.tx(func(tx *sql.Tx) error {
		var done bool
		if err := tx.QueryRow(enrolledAdmin).Scan(&done); err != nil {
			return err
		}
		if done {
			return ErrSetupDone
		}
		if _, err := tx.Exec(`DELETE FROM users`); err != nil {
			return err
		}
		r, err := tx.Exec(`INSERT INTO users(handle,username,name,first_name,last_name,role,created) VALUES(?,?,?,?,?,'admin',?)`, handle, username, name.String(), name.First, name.Last, now())
		if err != nil {
			return err
		}
		id, err = r.LastInsertId()
		return err
	})
	return
}

func (s *Store) SetName(id int64, name FullName) error {
	_, err := s.db.Exec(`UPDATE users SET name=?,first_name=?,last_name=? WHERE id=?`, name.String(), name.First, name.Last, id)
	return err
}

// SetPrefs keeps the note that they were asked about a passkey, which another tab may not know about yet.
func (s *Store) SetPrefs(id int64, prefs []byte) error {
	_, err := s.db.Exec(`UPDATE users SET prefs=CASE WHEN json_valid(prefs) AND json_extract(prefs,'$.asked') THEN json_set(?1,'$.asked',json('true')) ELSE ?1 END WHERE id=?2`, string(prefs), id)
	return err
}

// ---- ways to sign in

func (s *Store) AddPasskey(userID int64, name string, c *webauthn.Credential) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO passkeys(id,user_id,name,data,created) VALUES(?,?,?,?,?)`,
		base64.RawURLEncoding.EncodeToString(c.ID), userID, name, string(data), now())
	return err
}

func (s *Store) HasPasskey(id string) (bool, error) {
	var has bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM passkeys WHERE id=?)`, id).Scan(&has)
	return has, err
}

func (s *Store) UsedPasskey(c *webauthn.Credential) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE passkeys SET data=?, last_used=? WHERE id=?`, string(data), now(), base64.RawURLEncoding.EncodeToString(c.ID))
	return err
}

// removing runs a delete, then undoes it if the account could no longer sign in.
func (s *Store) removing(userID int64, query string, args ...any) error {
	return s.tx(func(tx *sql.Tx) error {
		r, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		u, err := getUser(tx, `id=?`, userID)
		if err != nil {
			return err
		}
		if !u.Enrolled() {
			return ErrLastMethod
		}
		if u.PasswordHash == "" { // passkeys have no second step
			return dropBackup(tx, userID)
		}
		return nil
	})
}

func (s *Store) RemovePasskey(userID int64, id string) error {
	return s.removing(userID, `DELETE FROM passkeys WHERE id=? AND user_id=?`, id, userID)
}

func (s *Store) RemovePassword(userID int64) error {
	return s.removing(userID, `UPDATE users SET password_hash='',totp_secret='',totp_last=0,email_codes=0,phone_codes=0 WHERE id=? AND password_hash<>''`, userID)
}

// SetPassword leaves any second step in place. Reset and sign-in links that were still waiting stop working.
func (s *Store) SetPassword(userID int64, hash string) error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM recovery WHERE user_id=? AND kind<>''`, userID); err != nil {
			return err
		}
		return one(tx.Exec(`UPDATE users SET password_hash=? WHERE id=?`, hash, userID))
	})
}

// SetCode turns on the second step. Only a password can have one.
func (s *Store) SetCode(userID int64, secret string, step int64) error {
	return one(s.db.Exec(`UPDATE users SET totp_secret=?,totp_last=? WHERE id=? AND password_hash<>''`, secret, step, userID))
}

// UseCode burns a one-time code. False means it (or a later one) was already used.
func (s *Store) UseCode(userID, step int64) (bool, error) {
	r, err := s.db.Exec(`UPDATE users SET totp_last=? WHERE id=? AND totp_last<?`, step, userID, step)
	if err != nil {
		return false, err
	}
	n, err := r.RowsAffected()
	return n == 1, err
}

// ---- sessions

type Session struct {
	Hash     string `json:"-"`
	UserID   int64  `json:"-"`
	Created  int64  `json:"created"`
	LastSeen int64  `json:"lastSeen"`
	IP       string `json:"ip"`
	Agent    string `json:"agent"`
	Current  bool   `json:"current"`
}

func (s *Store) NewSession(userID int64, ip, agent string) (string, error) {
	token, hash := Token()
	_, err := s.db.Exec(`INSERT INTO sessions VALUES(?,?,?,?,?,?)`, hash, userID, now(), now(), ip, agent)
	return token, err
}

const liveSession = `created>? AND last_seen>?`

func liveArgs() []any {
	t := time.Now()
	return []any{t.Add(-SessionMax).Unix(), t.Add(-SessionIdle).Unix()}
}

func renewArgs() []any {
	t := time.Now().Add(-SessionRenew)
	return []any{t.Add(-SessionMax).Unix(), t.Add(-SessionIdle).Unix()}
}

// Expired finds whose session this was, if it ended only because of its age. Signing out, being signed out,
// and changing a password all delete sessions, so those give ErrNotFound.
func (s *Store) Expired(token string) (*User, error) {
	var id int64
	err := s.db.QueryRow(`SELECT user_id FROM sessions WHERE token_hash=? AND NOT (`+liveSession+`) AND `+liveSession,
		append(append([]any{hashToken(token)}, liveArgs()...), renewArgs()...)...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	u, err := s.UserByID(id)
	if err == nil && u.Disabled {
		return nil, ErrNotFound
	}
	return u, err
}

func (s *Store) Session(token string) (*Session, *User, error) { return s.sessionBy(hashToken(token)) }

func (s *Store) sessionBy(hash string) (*Session, *User, error) {
	x := &Session{Hash: hash}
	err := s.db.QueryRow(`SELECT user_id,created,last_seen FROM sessions WHERE token_hash=? AND `+liveSession,
		append([]any{x.Hash}, liveArgs()...)...).Scan(&x.UserID, &x.Created, &x.LastSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	} else if err != nil {
		return nil, nil, err
	}
	if now()-x.LastSeen > 60 {
		if _, err := s.db.Exec(`UPDATE sessions SET last_seen=? WHERE token_hash=?`, now(), x.Hash); err != nil {
			return nil, nil, err
		}
	}
	u, err := s.UserByID(x.UserID)
	if err == nil && u.Disabled {
		return nil, nil, ErrNotFound
	}
	return x, u, err
}

func (s *Store) Sessions(userID int64, current string) ([]Session, error) {
	rows, err := s.db.Query(`SELECT token_hash,created,last_seen,ip,agent FROM sessions WHERE user_id=? AND `+liveSession+` ORDER BY last_seen DESC`,
		append([]any{userID}, liveArgs()...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var x Session
		if err := rows.Scan(&x.Hash, &x.Created, &x.LastSeen, &x.IP, &x.Agent); err != nil {
			return nil, err
		}
		x.Current = x.Hash == current
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) EndSession(hash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash=?`, hash)
	return err
}

// Forget ends a session by its token, even one that has expired.
func (s *Store) Forget(token string) error { return s.EndSession(hashToken(token)) }

func (s *Store) EndOtherSessions(userID int64, keep string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, userID, keep)
	return err
}

// ---- recovery

func (s *Store) NewRecovery(username string) (string, error) {
	u, err := s.UserByName(username)
	if err != nil {
		return "", err
	}
	return s.NewLink(u, RecoveryTTL)
}

// UseRecovery spends a link and signs out every existing session for that person.
// An invite that was sent to an address, and so was only ever seen there, also proves the address is theirs.
func (s *Store) UseRecovery(token string) (id int64, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		var channel, address string
		err := tx.QueryRow(`DELETE FROM recovery WHERE token_hash=? AND expires>? AND kind='' AND user_id IN (SELECT id FROM users WHERE disabled=0) RETURNING user_id,channel,address`, hashToken(token), now()).Scan(&id, &channel, &address)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if channel != "" {
			u, err := getUser(tx, `id=?`, id)
			if err != nil {
				return err
			}
			if !u.Enrolled() && u.On(channel).Address == address {
				if err := setContact(tx, id, channel, address, Verified); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(`DELETE FROM recovery WHERE user_id=?`, id); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		return err
	})
	return
}

// ---- apps

type App struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Icon     string `json:"icon"`
	Color    string `json:"color"`
	Glyph    string `json:"glyph,omitempty"` // the drawing for a glyph: icon, filled in when listed
	Category string `json:"category"`
	SSO      string `json:"sso"`            // "oidc", "saml", "proxy" or nothing
	Data     string `json:"data,omitempty"` // the kind of its connection, when it has a widget of its own
	Own      bool   `json:"own,omitempty"`  // a link they added themselves
}

// AdminApp adds who an app is assigned to. Only people who manage things see it.
type AdminApp struct {
	App
	Groups []int64 `json:"groups"`
	People []int64 `json:"people"`
}

// AllApps lists every app and its assignments. People's own links aren't in it.
func (s *Store) AllApps() ([]AdminApp, error) {
	l, err := s.apps(`WHERE owner IS NULL`)
	if err != nil {
		return nil, err
	}
	groups, err := pairs(s.db, `SELECT app_id,group_id FROM app_groups ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	people, err := pairs(s.db, `SELECT app_id,user_id FROM app_people ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	out := make([]AdminApp, len(l))
	for i, a := range l {
		out[i] = AdminApp{a, list(groups[a.ID]), list(people[a.ID])}
	}
	return out, nil
}

// canOpen is the whole access rule: an app is assigned to this person (?1), or to a group they are in, or it's their own link.
const canOpen = `(owner=?1 OR EXISTS(SELECT 1 FROM app_people WHERE app_id=apps.id AND user_id=?1) OR
	EXISTS(SELECT 1 FROM app_groups ag JOIN groups g ON g.id=ag.group_id WHERE ag.app_id=apps.id AND (
		g.key='` + everyone + `' OR
		(g.key='` + admins + `' AND EXISTS(SELECT 1 FROM users WHERE id=?1 AND role='admin')) OR
		EXISTS(SELECT 1 FROM group_people WHERE group_id=g.id AND user_id=?1))))`

// AppsFor lists what this person can open, without saying who else can.
func (s *Store) AppsFor(u *User) ([]App, error) { return s.apps(`WHERE `+canOpen, u.ID) }

func (s *Store) CanOpen(u *User, appID int64) (ok bool, err error) {
	err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM apps WHERE id=?2 AND `+canOpen+`)`, u.ID, appID).Scan(&ok)
	return
}

func (s *Store) apps(where string, args ...any) ([]App, error) {
	rows, err := s.db.Query(`SELECT id,name,url,icon,color,category,CASE WHEN EXISTS(SELECT 1 FROM clients WHERE app_id=apps.id) THEN 'oidc' WHEN EXISTS(SELECT 1 FROM saml WHERE app_id=apps.id) THEN 'saml' WHEN EXISTS(SELECT 1 FROM gates WHERE app_id=apps.id) THEN 'proxy' ELSE '' END,coalesce((SELECT kind FROM connections WHERE app_id=apps.id),''),owner IS NOT NULL FROM apps `+where+` ORDER BY name COLLATE NOCASE`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		var a App
		if err := rows.Scan(&a.ID, &a.Name, &a.URL, &a.Icon, &a.Color, &a.Category, &a.SSO, &a.Data, &a.Own); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddApp also makes its first assignments.
func (s *Store) AddApp(a *AdminApp) error {
	return s.tx(func(tx *sql.Tx) error {
		r, err := tx.Exec(`INSERT INTO apps(name,url,icon,color,category,created) VALUES(?,?,?,?,?,?)`, a.Name, a.URL, a.Icon, a.Color, a.Category, now())
		if err != nil {
			return err
		}
		if a.ID, err = r.LastInsertId(); err != nil {
			return err
		}
		return appAccess(tx, a.ID, a.Groups, a.People)
	})
}

// SaveApp changes an app's details, and leaves its assignments alone.
func (s *Store) SaveApp(a *App) error {
	return one(s.db.Exec(`UPDATE apps SET name=?,url=?,icon=?,color=?,category=? WHERE id=? AND owner IS NULL`, a.Name, a.URL, a.Icon, a.Color, a.Category, a.ID))
}

func appAccess(tx *sql.Tx, id int64, groups, people []int64) error {
	if err := replace(tx, `DELETE FROM app_groups WHERE app_id=?`, `INSERT OR IGNORE INTO app_groups SELECT ?,id FROM groups WHERE id=?`, id, groups); err != nil {
		return err
	}
	return replace(tx, `DELETE FROM app_people WHERE app_id=?`, `INSERT OR IGNORE INTO app_people SELECT ?,id FROM users WHERE id=?`, id, people)
}

// SetAppAccess replaces everything an app is assigned to.
func (s *Store) SetAppAccess(id int64, groups, people []int64) error {
	return s.tx(func(tx *sql.Tx) error { return appAccess(tx, id, groups, people) })
}

// App never finds someone's own link, so nothing that manages apps can reach one.
func (s *Store) App(id int64) (*App, error) {
	l, err := s.apps(`WHERE id=? AND owner IS NULL`, id)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, ErrNotFound
	}
	return &l[0], nil
}

func (s *Store) RemoveApp(id int64) error {
	return one(s.db.Exec(`DELETE FROM apps WHERE id=? AND owner IS NULL`, id))
}

// ---- links people add for themselves. They're apps with an owner, so they can be arranged like any other.

const maxOwn = 200

var ErrTooMany = errors.New("too many links")

func (s *Store) AddOwn(userID int64, a *App) error {
	r, err := s.db.Exec(`INSERT INTO apps(name,url,icon,color,category,created,owner) SELECT ?,?,?,?,?,?,?7 WHERE (SELECT count(*) FROM apps WHERE owner=?7)<?8`,
		a.Name, a.URL, a.Icon, a.Color, a.Category, now(), userID, maxOwn)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrTooMany
	}
	a.Own = true
	a.ID, err = r.LastInsertId()
	return err
}

func (s *Store) SaveOwn(userID int64, a *App) error {
	a.Own = true
	return one(s.db.Exec(`UPDATE apps SET name=?,url=?,icon=?,color=?,category=? WHERE id=? AND owner=?`, a.Name, a.URL, a.Icon, a.Color, a.Category, a.ID, userID))
}

func (s *Store) RemoveOwn(userID, id int64) error {
	return one(s.db.Exec(`DELETE FROM apps WHERE id=? AND owner=?`, id, userID))
}

func one(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- activity

type Event struct {
	At     int64  `json:"at"`
	Who    string `json:"who"`
	OK     bool   `json:"ok"`
	Method string `json:"method"`
	Detail string `json:"detail"`
	IP     string `json:"ip"`
	Agent  string `json:"agent"`
}

func (s *Store) Log(e Event) error {
	_, err := s.db.Exec(`INSERT INTO events(at,who,ok,method,detail,ip,agent) VALUES(?,?,?,?,?,?,?)`, now(), e.Who, e.OK, e.Method, e.Detail, e.IP, e.Agent)
	return err
}

func (s *Store) Events(limit int) ([]Event, error) {
	rows, err := s.db.Query(`SELECT at,who,ok,method,detail,ip,agent FROM events ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.At, &e.Who, &e.OK, &e.Method, &e.Detail, &e.IP, &e.Agent); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Tidy drops sessions too old to renew, expired links, and activity older than 90 days.
func (s *Store) Tidy() error {
	var errs []string
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM sessions WHERE NOT (` + liveSession + `)`, renewArgs()},
		{`DELETE FROM recovery WHERE expires<=?`, []any{now()}},
		{`DELETE FROM images WHERE created<? AND NOT EXISTS(SELECT 1 FROM apps WHERE icon='image:'||images.id)`, []any{time.Now().Add(-time.Hour).Unix()}},
		{`DELETE FROM events WHERE at<?`, []any{time.Now().AddDate(0, 0, -90).Unix()}},
	} {
		if _, err := s.db.Exec(q.sql, q.args...); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if errs != nil {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func now() int64 { return time.Now().Unix() }
