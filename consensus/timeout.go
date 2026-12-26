package consensus

import (
	"crypto/ed25519"
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"sort"
)

var ErrInvalidTimeout = errors.New("invalid timeout message or certificate")

// TimeoutStep is reserved in the signer journal; it is not a Vote step.
const TimeoutStep Step = 3

type TimeoutMessage struct {
	ChainID string
	Height uint64
	Round uint64
	LockedRound int64 // -1 means no lock.
	LockedHash string
	LockProof []Vote
	ValidatorPublicKey ed25519.PublicKey
	Signature []byte
}

func (m TimeoutMessage) signingBytes() []byte {
	out := []byte("GENESIS-CONSENSUS-TIMEOUT-v2")
	out = appendField(out, []byte(m.ChainID))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], m.Height); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], m.Round); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], uint64(m.LockedRound)); out = append(out, n[:]...)
	out = appendField(out, []byte(m.LockedHash))
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], uint32(len(m.LockProof)))
	out = append(out, count[:]...)
	for _, vote := range m.LockProof { out = appendField(out, vote.signingBytes()); out = appendField(out, vote.Signature) }
	out = appendField(out, m.ValidatorPublicKey)
	return out
}

func SignTimeout(m *TimeoutMessage, privateKey ed25519.PrivateKey) error {
	if m == nil || len(privateKey) != ed25519.PrivateKeySize { return ErrInvalidTimeout }
	m.ValidatorPublicKey = append(ed25519.PublicKey(nil), privateKey.Public().(ed25519.PublicKey)...)
	if m.ChainID == "" || m.Height == 0 || len(m.ValidatorPublicKey) != ed25519.PublicKeySize ||
		uint64(len(m.ChainID)) > math.MaxUint32 || m.LockedRound < -1 ||
		(m.LockedRound == -1 && (m.LockedHash != "" || len(m.LockProof) != 0)) ||
		(m.LockedRound >= 0 && (m.LockedHash == "" || len(m.LockProof) == 0 || uint64(m.LockedRound) > m.Round)) { return ErrInvalidTimeout }
	m.LockProof = append([]Vote(nil), m.LockProof...)
	for i := range m.LockProof { m.LockProof[i] = cloneVote(m.LockProof[i]) }
	sort.Slice(m.LockProof, func(i, j int) bool { return string(m.LockProof[i].ValidatorPublicKey) < string(m.LockProof[j].ValidatorPublicKey) })
	m.Signature = ed25519.Sign(privateKey, m.signingBytes())
	return nil
}

func (m TimeoutMessage) Verify(set *ValidatorSet, chainID string, height uint64) error {
	if m.ChainID != chainID || m.Height != height || m.Height == 0 ||
		m.LockedRound < -1 || (m.LockedRound == -1 && (m.LockedHash != "" || len(m.LockProof) != 0)) ||
		(m.LockedRound >= 0 && (m.LockedHash == "" || len(m.LockProof) == 0 || uint64(m.LockedRound) > m.Round)) ||
		len(m.ValidatorPublicKey) != ed25519.PublicKeySize ||
		len(m.Signature) != ed25519.SignatureSize { return ErrInvalidTimeout }
	if set == nil { return ErrEmptyValidatorSet }
	if _, ok := set.Validator(m.ValidatorPublicKey); !ok { return ErrUnknownValidator }
	if !ed25519.Verify(m.ValidatorPublicKey, m.signingBytes(), m.Signature) { return ErrInvalidTimeout }
	if m.LockedRound >= 0 {
		for i, vote := range m.LockProof {
			if vote.ChainID != chainID || vote.Height != height || vote.Round != uint64(m.LockedRound) || vote.Step != Prevote || vote.BlockHash != m.LockedHash || (i > 0 && string(m.LockProof[i-1].ValidatorPublicKey) >= string(vote.ValidatorPublicKey)) { return ErrInvalidTimeout }
		}
		ok, err := set.HasQuorum(m.LockProof, chainID, height, uint64(m.LockedRound), Prevote, m.LockedHash)
		if err != nil || !ok { return ErrInvalidTimeout }
	}
	return nil
}

// TimeoutEquivocationEvidence preserves two valid but conflicting timeout
// decisions from the same validator at the same height and round.
type TimeoutEquivocationEvidence struct {
	First TimeoutMessage
	Second TimeoutMessage
}

type TimeoutCertificate struct {
	ChainID string
	Height uint64
	Round uint64
	Messages []TimeoutMessage
}

func timeoutCertificatesEqual(a, b TimeoutCertificate) bool {
	if a.ChainID != b.ChainID || a.Height != b.Height || a.Round != b.Round || len(a.Messages) != len(b.Messages) { return false }
	for i := range a.Messages {
		if !bytes.Equal(a.Messages[i].signingBytes(), b.Messages[i].signingBytes()) ||
			!bytes.Equal(a.Messages[i].Signature, b.Messages[i].Signature) { return false }
	}
	return true
}

// Verify requires a canonical, duplicate-free set of signatures with strictly
// more than two-thirds of the configured voting power.
func (c TimeoutCertificate) Verify(set *ValidatorSet, chainID string, height uint64) error {
	if c.ChainID != chainID || c.Height != height || c.Height == 0 || len(c.Messages) == 0 || set == nil {
		return ErrInvalidTimeout
	}
	var power uint64
	seen := make(map[string]struct{}, len(c.Messages))
	last := []byte(nil)
	for _, m := range c.Messages {
		if m.Round != c.Round || m.Verify(set, chainID, height) != nil { return ErrInvalidTimeout }
		id := string(m.ValidatorPublicKey)
		if _, ok := seen[id]; ok { return ErrInvalidTimeout }
		if last != nil && string(last) >= id { return ErrInvalidTimeout }
		seen[id] = struct{}{}
		last = append(last[:0], m.ValidatorPublicKey...)
		v, _ := set.Validator(m.ValidatorPublicKey)
		if math.MaxUint64-power < v.Power { return ErrVotingPowerOverflow }
		power += v.Power
	}
	if power < set.QuorumPower() { return ErrInsufficientQuorum }
	if _, _, err := c.HighestLock(); err != nil { return err }
	return nil
}

// BuildTimeoutCertificate copies and sorts messages, then verifies the result.
func BuildTimeoutCertificate(messages []TimeoutMessage, set *ValidatorSet, chainID string, height, round uint64) (TimeoutCertificate, error) {
	c := TimeoutCertificate{ChainID: chainID, Height: height, Round: round, Messages: make([]TimeoutMessage, len(messages))}
	for i, m := range messages {
		c.Messages[i] = cloneTimeoutMessage(m)
	}
	sort.Slice(c.Messages, func(i, j int) bool {
		return string(c.Messages[i].ValidatorPublicKey) < string(c.Messages[j].ValidatorPublicKey)
	})
	if err := c.Verify(set, chainID, height); err != nil { return TimeoutCertificate{}, err }
	return c, nil
}


// HighestLock returns the highest lock reported by any signer. Two different
// values reported at the same highest round make the certificate unusable.
func (c TimeoutCertificate) HighestLock() (string, int64, error) {
	var hash string
	var round int64 = -1
	for _, m := range c.Messages {
		if m.LockedRound > round {
			round, hash = m.LockedRound, m.LockedHash
		} else if m.LockedRound == round && round >= 0 && hash != m.LockedHash {
			return "", -1, ErrInvalidTimeout
		}
	}
	return hash, round, nil
}

 
// Verify checks that the two signed messages prove one validator made
// conflicting lock reports for the same chain, height, and round.
func (e TimeoutEquivocationEvidence) Verify(set *ValidatorSet, chainID string, height uint64) error {
	a, b := e.First, e.Second
	if a.Verify(set, chainID, height) != nil || b.Verify(set, chainID, height) != nil ||
		a.Round != b.Round || string(a.ValidatorPublicKey) != string(b.ValidatorPublicKey) ||
		(a.LockedRound == b.LockedRound && a.LockedHash == b.LockedHash) {
		return ErrInvalidTimeout
	}
	return nil
}
