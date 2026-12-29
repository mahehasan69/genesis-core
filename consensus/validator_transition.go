package consensus

import (
	"errors"
	"crypto/ed25519"
	"math"

	"github.com/mahehasan69/genesis-core/core"
)

var ErrInvalidValidatorSetTransition = errors.New("invalid validator-set transition")

// ValidatorSetTransition describes a complete next validator set committed by
// a finalized header. The current set's certificate authorizes that commitment.
type ValidatorSetTransition struct {
	ActivationHeight uint64 `json:"activation_height"`
	PreviousValidatorSetFingerprint string `json:"previous_validator_set_fingerprint"`
	NextValidatorSetFingerprint string `json:"next_validator_set_fingerprint"`
	Validators []Validator `json:"validators"`
}

// NewValidatorSetAddition builds a candidate transition that retains every
// current validator and adds one or more new validators. The transition is not
// authorized until its fingerprint is committed in a block and that block is
// finalized by the current validator set. Verify enforces that proof.
func NewValidatorSetAddition(current *ValidatorSet, activationHeight uint64, additions []Validator) (ValidatorSetTransition, *ValidatorSet, error) {
	if current == nil || current.Len() == 0 || activationHeight == 0 || len(additions) == 0 {
		return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
	}
	validators := current.Validators()
	for _, validator := range additions {
		validators = append(validators, Validator{
			PublicKey: append([]byte(nil), validator.PublicKey...),
			Power: validator.Power,
		})
	}
	next, err := NewValidatorSet(validators)
	if err != nil {
		return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
	}
	transition := ValidatorSetTransition{
		ActivationHeight: activationHeight,
		PreviousValidatorSetFingerprint: current.Fingerprint(),
		NextValidatorSetFingerprint: next.Fingerprint(),
		Validators: next.Validators(),
	}
	return transition, next, nil
}

// Verify checks the transition against the header and certificate finalized by
// the currently active set. The returned set becomes active at header.Height+1.
func (t ValidatorSetTransition) Verify(header core.BlockHeader, certificate CommitCertificate, chainID string, current *ValidatorSet) (*ValidatorSet, error) {
	if current == nil || chainID == "" || !header.VerifyHash() || header.Height == math.MaxUint64 ||
		t.ActivationHeight != header.Height+1 || t.PreviousValidatorSetFingerprint != current.Fingerprint() ||
		t.NextValidatorSetFingerprint == "" || t.NextValidatorSetFingerprint != header.NextValidatorSetFingerprint ||
		certificate.ChainID != chainID || certificate.Height != header.Height || certificate.BlockHash != header.Hash ||
		certificate.Verify(current) != nil {
		return nil, ErrInvalidValidatorSetTransition
	}
	next, err := NewValidatorSet(t.Validators)
	if err != nil || next.Fingerprint() != t.NextValidatorSetFingerprint {
		return nil, ErrInvalidValidatorSetTransition
	}
	return next, nil
}


// NewValidatorSetRemoval builds a candidate transition that removes the named
// validators while retaining every other validator and its voting power. A
// transition may not produce an empty validator set.
func NewValidatorSetRemoval(current *ValidatorSet, activationHeight uint64, removals [][]byte) (ValidatorSetTransition, *ValidatorSet, error) {
	if current == nil || current.Len() == 0 || activationHeight == 0 || len(removals) == 0 {
		return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
	}
	remove := make(map[string]struct{}, len(removals))
	for _, key := range removals {
		if len(key) != ed25519.PublicKeySize {
			return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
		}
		id := string(key)
		if _, exists := remove[id]; exists {
			return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
		}
		if _, exists := current.Validator(key); !exists {
			return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
		}
		remove[id] = struct{}{}
	}
	validators := make([]Validator, 0, current.Len()-len(remove))
	for _, validator := range current.Validators() {
		if _, removed := remove[string(validator.PublicKey)]; !removed {
			validators = append(validators, validator)
		}
	}
	return buildValidatorSetTransition(current, activationHeight, validators)
}

// NewValidatorSetReplacement atomically removes the specified validators and
// admits replacements in one activation. The resulting set must remain nonempty.
func NewValidatorSetReplacement(current *ValidatorSet, activationHeight uint64, removals [][]byte, replacements []Validator) (ValidatorSetTransition, *ValidatorSet, error) {
	if current == nil || current.Len() == 0 || activationHeight == 0 || len(removals) == 0 || len(replacements) == 0 {
		return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
	}
	remove := make(map[string]struct{}, len(removals))
	for _, key := range removals {
		if len(key) != ed25519.PublicKeySize {
			return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
		}
		id := string(key)
		if _, exists := remove[id]; exists {
			return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
		}
		if _, exists := current.Validator(key); !exists {
			return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
		}
		remove[id] = struct{}{}
	}
	validators := make([]Validator, 0, current.Len()-len(remove)+len(replacements))
	for _, validator := range current.Validators() {
		if _, removed := remove[string(validator.PublicKey)]; !removed {
			validators = append(validators, validator)
		}
	}
	for _, validator := range replacements {
		validators = append(validators, Validator{PublicKey: append([]byte(nil), validator.PublicKey...), Power: validator.Power})
	}
	return buildValidatorSetTransition(current, activationHeight, validators)
}

func buildValidatorSetTransition(current *ValidatorSet, activationHeight uint64, validators []Validator) (ValidatorSetTransition, *ValidatorSet, error) {
	if current == nil || activationHeight == 0 {
		return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
	}
	next, err := NewValidatorSet(validators)
	if err != nil {
		return ValidatorSetTransition{}, nil, ErrInvalidValidatorSetTransition
	}
	transition := ValidatorSetTransition{
		ActivationHeight: activationHeight,
		PreviousValidatorSetFingerprint: current.Fingerprint(),
		NextValidatorSetFingerprint: next.Fingerprint(),
		Validators: next.Validators(),
	}
	return transition, next, nil
}
