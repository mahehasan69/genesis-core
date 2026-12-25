package consensus

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// Fingerprint returns a stable identifier for this canonical validator set.
func (s *ValidatorSet) Fingerprint() string {
	h := sha256.New()
	var n [8]byte
	for _, v := range s.validators {
		h.Write(v.PublicKey)
		binary.BigEndian.PutUint64(n[:], v.Power)
		h.Write(n[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}
