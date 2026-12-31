package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/argon2"
)

// Argon2id with OWASP's 19 MiB profile, which suits a small container.
const argonTime, argonMem, argonLanes, argonLen = 2, 19 * 1024, 1, 32

// Only a few hashes run at once, so a burst of guesses cannot exhaust memory.
var argonSlots = make(chan struct{}, 4)

func argon(pw string, salt []byte, t, m uint32, p uint8) []byte {
	argonSlots <- struct{}{}
	defer func() { <-argonSlots }()
	return argon2.IDKey([]byte(pw), salt, t, m, p, argonLen)
}

// CheckNewPassword and HashPassword are also used by the command line.
func CheckNewPassword(pw string) error {
	if utf8.RuneCountInString(pw) < 12 || len(pw) > 1024 {
		return bad("Use at least 12 characters.")
	}
	return nil
}

func HashPassword(pw string) string { return hashPassword(pw) }

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	e := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", argonMem, argonTime, argonLanes, e(salt), e(argon(pw, salt, argonTime, argonMem, argonLanes)))
}

func checkPassword(pw, encoded string) bool {
	p := strings.Split(encoded, "$")
	if len(p) != 6 {
		return false
	}
	var m, t uint32
	var l uint8
	if _, err := fmt.Sscanf(p[3], "m=%d,t=%d,p=%d", &m, &t, &l); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(p[4])
	want, err2 := base64.RawStdEncoding.DecodeString(p[5])
	return err1 == nil && err2 == nil && subtle.ConstantTimeCompare(argon(pw, salt, t, m, l), want) == 1
}

// checkCode returns the 30-second step a code belongs to, allowing one step of clock drift.
func checkCode(secret, code string, at time.Time) (int64, bool) {
	code = strings.ReplaceAll(code, " ", "")
	var match int64
	for d := int64(-1); d <= 1; d++ {
		step := at.Unix()/30 + d
		want, err := totp.GenerateCode(secret, time.Unix(step*30, 0))
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			match = step
		}
	}
	return match, match != 0
}

// limiter allows max tries per key in each window.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string]*hit
}

const mostKeys = 100000

type hit struct {
	n     int
	until time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{max: max, window: window, hits: map[string]*hit{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := time.Now()
	h := l.hits[key]
	if h == nil || t.After(h.until) {
		if len(l.hits) >= mostKeys { // only in a flood. Any one will do
			for k := range l.hits {
				delete(l.hits, k)
				break
			}
		}
		h = &hit{until: t.Add(l.window)}
		l.hits[key] = h
	}
	h.n++
	return h.n <= l.max
}

// over says whether a key has used up its tries, without counting one.
func (l *limiter) over(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	h := l.hits[key]
	return h != nil && h.n >= l.max && time.Now().Before(h.until)
}

func (l *limiter) tidy() {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := time.Now()
	for k, h := range l.hits {
		if t.After(h.until) {
			delete(l.hits, k)
		}
	}
}

func (l *limiter) reset(key string) { l.mu.Lock(); delete(l.hits, key); l.mu.Unlock() }
