package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrEmailTaken = errors.New("that email address is taken")
	ErrOnlyCode   = errors.New("that is the only second step, and one is required")
)

// How sure we are that an address belongs to someone.
const (
	Typed    = 0 // they entered it themselves, or a people manager did
	Vouched  = 1 // an admin entered it
	Verified = 2 // they proved it's theirs
)

// Contact is an email address or a phone number.
type Contact struct {
	Address string
	State   int
	Codes   bool // they chose to get sign-in codes there, and that still works
}

const (
	Email = "email"
	Phone = "phone"
)

// On is the address for a channel.
func (u *User) On(channel string) Contact {
	if channel == Email {
		return u.Email
	}
	return u.Phone
}

// HasCode reports whether a password alone isn't enough.
func (u *User) HasCode() bool { return u.TOTPSecret != "" || u.Email.Codes || u.Phone.Codes }

// Codes by email or text only count while an admin allows them and they can be sent.
const (
	codesOn    = `EXISTS(SELECT 1 FROM settings WHERE key='message_codes' AND value='1')`
	emailCodes = `(email_codes AND email_state=2 AND ` + codesOn + ` AND EXISTS(SELECT 1 FROM settings WHERE key='mail'))`
	phoneCodes = `(phone_codes AND phone_state=2 AND ` + codesOn + ` AND EXISTS(SELECT 1 FROM settings WHERE key='texts'))`
)

// UserByEmail only finds an address its owner has verified.
func (s *Store) UserByEmail(a string) (*User, error) {
	if a == "" {
		return nil, ErrNotFound
	}
	return getUser(s.db, `email_state=2 AND email=?`, a)
}

// Someone who proves an address is theirs gets it, even if someone else had typed it in.
const heldBy = `SELECT EXISTS(SELECT 1 FROM users WHERE email=? AND email<>'' AND id<>? AND (email_state>0 OR ?<2))`

// EmailTaken reports whether someone else has an address, for a person about to have it with that state.
func (s *Store) EmailTaken(a string, by int64, state int) (taken bool, err error) {
	err = s.db.QueryRow(heldBy, a, by, state).Scan(&taken)
	return
}

// SetContact changes an address, or clears it. Links sent to the old one stop working.
func (s *Store) SetContact(userID int64, channel, address string, state int) error {
	return s.tx(func(tx *sql.Tx) error { return setContact(tx, userID, channel, address, state) })
}

func setContact(tx *sql.Tx, userID int64, channel, address string, state int) error {
	if channel != Email && channel != Phone {
		return errors.New("unknown channel " + channel)
	}
	if address == "" {
		state = Typed
	}
	if channel == Email && address != "" {
		var taken bool
		if err := tx.QueryRow(heldBy, address, userID, state).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return ErrEmailTaken
		}
		if _, err := tx.Exec(`UPDATE users SET email='',email_state=0,email_codes=0 WHERE email=? AND id<>?`, address, userID); err != nil {
			return err
		}
	}
	// Codes carry on only at an address that's just been proven.
	if err := one(tx.Exec(`UPDATE users SET `+channel+`=?2,`+channel+`_state=?3,`+channel+`_codes=CASE WHEN ?3=2 THEN `+channel+`_codes ELSE 0 END WHERE id=?1`, userID, address, state)); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM recovery WHERE user_id=? AND channel=? AND address<>? COLLATE NOCASE`, userID, channel, address)
	return err
}

// RemoveContact is someone clearing their own address, which can't take away a second step that's required.
func (s *Store) RemoveContact(userID int64, channel string) error {
	return s.keepingCode(userID, func(tx *sql.Tx) error { return setContact(tx, userID, channel, "", Typed) })
}

// SetCodes chooses whether sign-in codes can go to an address. It has to be verified, and only passwords have a second step.
func (s *Store) SetCodes(userID int64, channel string, on bool) error {
	if channel != Email && channel != Phone {
		return errors.New("unknown channel " + channel)
	}
	return s.keepingCode(userID, func(tx *sql.Tx) error {
		return one(tx.Exec(`UPDATE users SET `+channel+`_codes=?2 WHERE id=?1 AND (?2=0 OR (`+channel+`_state=2 AND password_hash<>''))`, userID, on))
	})
}

// RemoveCode turns off the authenticator app.
func (s *Store) RemoveCode(userID int64) error {
	return s.keepingCode(userID, func(tx *sql.Tx) error {
		return one(tx.Exec(`UPDATE users SET totp_secret='',totp_last=0 WHERE id=? AND totp_secret<>''`, userID))
	})
}

// keepingCode undoes a change that would leave someone without the second step they must have.
func (s *Store) keepingCode(userID int64, fn func(*sql.Tx) error) error {
	return s.tx(func(tx *sql.Tx) error {
		was, err := getUser(tx, `id=?`, userID)
		if err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			return err
		}
		u, err := getUser(tx, `id=?`, userID)
		if err != nil {
			return err
		}
		if u.NeedsCode() && !was.NeedsCode() {
			return ErrOnlyCode
		}
		if was.HasCode() && !u.HasCode() {
			return dropBackup(tx, userID)
		}
		return nil
	})
}

// ClearCodes turns off every second step, for someone who is locked out.
func (s *Store) ClearCodes(userID int64) error {
	return s.tx(func(tx *sql.Tx) error {
		if err := one(tx.Exec(`UPDATE users SET totp_secret='',totp_last=0,email_codes=0,phone_codes=0 WHERE id=?`, userID)); err != nil {
			return err
		}
		return dropBackup(tx, userID)
	})
}

// ---- links that were sent

const (
	ResetTTL  = 30 * time.Minute
	SignInTTL = 10 * time.Minute
)

// What a sent link does. The ones made by a manager have no kind.
const (
	ResetLink  = "reset"
	SignInLink = "signin"
)

// SendLink makes a link that only ever goes to one address, so using it proves that address.
func (s *Store) SendLink(u *User, kind, channel string, ttl time.Duration) (string, error) {
	if u.Disabled {
		return "", ErrOff
	}
	token, hash := Token()
	return token, s.tx(func(tx *sql.Tx) error {
		if err := unchanged(tx, u); err != nil {
			return err
		}
		if kind == "" { // a manager's link replaces the last one
			if _, err := tx.Exec(`DELETE FROM recovery WHERE user_id=? AND kind=''`, u.ID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`INSERT INTO recovery(token_hash,user_id,expires,kind,channel,address) VALUES(?,?,?,?,?,?)`, hash, u.ID, time.Now().Add(ttl).Unix(), kind, channel, u.On(channel).Address)
		return err
	})
}

// UseLink spends a link someone asked for themselves, along with any others like it.
// It has to have gone to an address that is still theirs. It signs nobody in, because they may need a second step.
func (s *Store) UseLink(token string) (id int64, kind, channel string, err error) {
	err = s.tx(func(tx *sql.Tx) error {
		err := tx.QueryRow(`DELETE FROM recovery WHERE token_hash=? AND expires>? AND kind<>'' AND EXISTS(SELECT 1 FROM users u WHERE u.id=user_id AND disabled=0 AND
			((channel='email' AND email_state=2 AND u.email=address) OR (channel='phone' AND phone_state=2 AND u.phone=address)))
			RETURNING user_id,kind,channel`, hashToken(token), now()).Scan(&id, &kind, &channel)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM recovery WHERE user_id=? AND kind=?`, id, kind)
		return err
	})
	return
}

// ---- how messages are sent

// Mail is the server that sends email.
type Mail struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Security string `json:"security"` // empty for automatic, or tls, starttls or none
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	From     string `json:"from"`
	Insecure bool   `json:"insecure"` // accept a certificate nobody vouches for
}

// Texts is the service that sends text messages.
type Texts struct {
	Kind   string `json:"kind"`   // twilio or webhook
	SID    string `json:"sid"`    // twilio
	From   string `json:"from"`   // twilio
	URL    string `json:"url"`    // webhook
	Header string `json:"header"` // webhook, optional
	Secret string `json:"secret,omitempty"`
}

func (s *Store) setting(key string, v any) error {
	var data string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return json.Unmarshal([]byte(data), v)
}

func (s *Store) set(key string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(data))
	return err
}

func (s *Store) clear(key string) error {
	_, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, key)
	return err
}

// Mail and Texts give ErrNotFound until they're set up.
func (s *Store) Mail() (*Mail, error)          { m := &Mail{}; return m, s.setting("mail", m) }
func (s *Store) SetMail(m *Mail) error         { return s.set("mail", m) }
func (s *Store) RemoveMail() error             { return s.clear("mail") }
func (s *Store) Texts() (*Texts, error)        { t := &Texts{}; return t, s.setting("texts", t) }
func (s *Store) SetTexts(t *Texts) error       { return s.set("texts", t) }
func (s *Store) RemoveTexts() error            { return s.clear("texts") }
func (s *Store) SetEmailLinks(on bool) error   { return s.flag("email_links", on) }
func (s *Store) SetMessageCodes(on bool) error { return s.flag("message_codes", on) }

func (s *Store) flag(key string, on bool) error {
	_, err := s.db.Exec(`INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, on)
	return err
}

// Sending is what can be sent, and what may be used to sign in.
type Sending struct {
	Email        bool `json:"email"`
	Texts        bool `json:"texts"`
	EmailLinks   bool `json:"emailLinks"`
	MessageCodes bool `json:"messageCodes"`
}

func (x Sending) By(channel string) bool {
	return channel == Email && x.Email || channel == Phone && x.Texts
}

func (s *Store) Sending() (x Sending, err error) {
	err = s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM settings WHERE key='mail'),EXISTS(SELECT 1 FROM settings WHERE key='texts'),
		EXISTS(SELECT 1 FROM settings WHERE key='email_links' AND value='1'),`+codesOn).Scan(&x.Email, &x.Texts, &x.EmailLinks, &x.MessageCodes)
	x.EmailLinks = x.EmailLinks && x.Email
	x.MessageCodes = x.MessageCodes && (x.Email || x.Texts)
	return
}

func (s *Store) SetNickname(id int64, n string) error {
	return one(s.db.Exec(`UPDATE users SET nickname=? WHERE id=?`, n, id))
}
