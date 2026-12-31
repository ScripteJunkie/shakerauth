package server

import (
	"crypto/rand"
	"errors"
	"strings"

	"shakerauth/internal/store"
)

// Backup codes stand in for the second step when someone doesn't have their phone. Each works once.

const backupCount = 10

// newBackupCodes makes codes of 49 random bits each, without letters that are easy to confuse.
func newBackupCodes() []string {
	const letters = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	out := make([]string, backupCount)
	for i := range out {
		var b strings.Builder
		for b.Len() < 11 {
			if b.Len() == 5 {
				b.WriteByte('-')
			}
			x := make([]byte, 1)
			rand.Read(x)
			if n := int(x[0]) & 31; n < len(letters) { // 31 letters, so 31 is drawn again
				b.WriteByte(letters[n])
			}
		}
		out[i] = b.String()
	}
	return out
}

// backupCodes replaces someone's codes. This is the only time they can be seen.
func (s *Server) backupCodes(v *visit) (any, error) {
	codes := newBackupCodes()
	err := s.db.SetBackupCodes(v.user.ID, codes)
	if errors.Is(err, store.ErrNoCode) {
		return nil, bad("Set up two-factor authentication first.")
	} else if err != nil {
		return nil, err
	}
	s.log(v.Request, v.user.Name, true, "Account", "Created backup codes")
	return map[string][]string{"backup": codes}, nil
}
