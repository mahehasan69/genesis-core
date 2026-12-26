package consensus

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"math"
)

var (
	ErrInvalidVote = errors.New("invalid vote")
	ErrUnknownValidator = errors.New("vote from unknown validator")
	ErrDuplicateVote = errors.New("duplicate validator vote")
	ErrInsufficientQuorum = errors.New("insufficient voting power for quorum")
)

type Step uint8

const (
	Prevote Step = 1
	Precommit Step = 2
)

type Vote struct {
	ChainID string
	Height uint64
	Round uint64
	Step Step
	BlockHash string
	ValidatorPublicKey ed25519.PublicKey
	Signature []byte
}

// IsNil reports whether this vote is a signed nil prevote or nil precommit.
func (v Vote) IsNil() bool { return v.BlockHash == "" }

func appendField(dst []byte, value []byte) []byte {
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(value)))
	dst = append(dst, n[:]...)
	return append(dst, value...)
}

func (v Vote) signingBytes() []byte {
	out := []byte("GENESIS-CONSENSUS-VOTE-v0.3")
	out = appendField(out, []byte(v.ChainID))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], v.Height); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], v.Round); out = append(out, n[:]...)
	out = append(out, byte(v.Step))
	out = appendField(out, []byte(v.BlockHash))
	out = appendField(out, v.ValidatorPublicKey)
	return out
}

func SignVote(v *Vote, privateKey ed25519.PrivateKey) error {
	if v == nil || len(privateKey) != ed25519.PrivateKeySize { return ErrInvalidVote }
	v.ValidatorPublicKey = append(ed25519.PublicKey(nil), privateKey.Public().(ed25519.PublicKey)...)
	if err := v.validateFields(); err != nil { return err }
	v.Signature = ed25519.Sign(privateKey, v.signingBytes())
	return nil
}

func (v Vote) validateFields() error {
	if v.ChainID == "" || v.Height == 0 || (v.Step != Prevote && v.Step != Precommit) || len(v.ValidatorPublicKey) != ed25519.PublicKeySize {
		return ErrInvalidVote
	}
	if len(v.ChainID) > math.MaxUint32 || len(v.BlockHash) > math.MaxUint32 { return ErrInvalidVote }
	return nil
}

func (v Vote) Verify(set *ValidatorSet) error {
	if err := v.validateFields(); err != nil { return err }
	if set == nil { return ErrEmptyValidatorSet }
	if _, ok := set.Validator(v.ValidatorPublicKey); !ok { return ErrUnknownValidator }
	if len(v.Signature) != ed25519.SignatureSize || !ed25519.Verify(v.ValidatorPublicKey, v.signingBytes(), v.Signature) { return ErrInvalidVote }
	return nil
}

// QuorumPower returns the minimum power strictly greater than two-thirds.
func (s *ValidatorSet) QuorumPower() uint64 {
	return (s.totalPower/3)*2 + ((s.totalPower%3)*2)/3 + 1
}

// HasQuorum verifies all signatures and counts each validator at most once.
// Votes for different blocks, heights, rounds, or steps cannot be combined.
func (s *ValidatorSet) HasQuorum(votes []Vote, chainID string, height, round uint64, step Step, blockHash string) (bool, error) {
	seen := make(map[string]struct{}, len(votes))
	var power uint64
	for _, vote := range votes {
		if err := vote.Verify(s); err != nil { return false, err }
		if vote.ChainID != chainID || vote.Height != height || vote.Round != round || vote.Step != step || vote.BlockHash != blockHash { return false, ErrInvalidVote }
		id := string(vote.ValidatorPublicKey)
		if _, ok := seen[id]; ok { return false, ErrDuplicateVote }
		seen[id] = struct{}{}
		validator, _ := s.Validator(vote.ValidatorPublicKey)
		if math.MaxUint64-power < validator.Power { return false, ErrVotingPowerOverflow }
		power += validator.Power
	}
	return power >= s.QuorumPower(), nil
}

func (e EquivocationEvidence) Verify(set *ValidatorSet, chainID string, height uint64) error {
	a, b := e.First, e.Second
	if set==nil{return ErrInvalidVote}
	if len(e.ValidatorSet)>0 {
		snapshot,err:=NewValidatorSet(e.ValidatorSet)
		if err!=nil||snapshot.Fingerprint()!=set.Fingerprint()||e.ValidatorSetFingerprint!=set.Fingerprint(){return ErrInvalidVote}
	}
	if set == nil || a.Verify(set) != nil || b.Verify(set) != nil ||
		a.ChainID != chainID || b.ChainID != chainID ||
		a.Height != height || b.Height != height ||
		a.Round != b.Round || a.Step != b.Step ||
		string(a.ValidatorPublicKey) != string(b.ValidatorPublicKey) ||
		a.BlockHash == b.BlockHash {
		return ErrInvalidVote
	}
	return nil
}
