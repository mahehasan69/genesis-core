// Package consensus contains deterministic consensus primitives for Genesis Core.
// These primitives are not, by themselves, a complete BFT consensus protocol.
package consensus

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"math"
	"sort"
)

var (
	ErrInvalidValidator = errors.New("invalid validator")
	ErrDuplicateValidator = errors.New("duplicate validator")
	ErrVotingPowerOverflow = errors.New("total voting power overflow")
	ErrEmptyValidatorSet = errors.New("empty validator set")
)

type Validator struct {
	PublicKey ed25519.PublicKey
	Power uint64
}

type ValidatorSet struct {
	validators []Validator
	byID map[string]Validator
	totalPower uint64
}

func NewValidatorSet(validators []Validator) (*ValidatorSet, error) {
	if len(validators) == 0 { return nil, ErrEmptyValidatorSet }
	set := &ValidatorSet{validators: make([]Validator, 0, len(validators)), byID: make(map[string]Validator)}
	for _, v := range validators {
		if len(v.PublicKey) != ed25519.PublicKeySize || v.Power == 0 { return nil, ErrInvalidValidator }
		id := hex.EncodeToString(v.PublicKey)
		if _, exists := set.byID[id]; exists { return nil, ErrDuplicateValidator }
		if math.MaxUint64-set.totalPower < v.Power { return nil, ErrVotingPowerOverflow }
		copyKey := append(ed25519.PublicKey(nil), v.PublicKey...)
		copyValidator := Validator{PublicKey: copyKey, Power: v.Power}
		set.validators = append(set.validators, copyValidator)
		set.byID[id] = copyValidator
		set.totalPower += v.Power
	}
	sort.Slice(set.validators, func(i, j int) bool {
		return bytes.Compare(set.validators[i].PublicKey, set.validators[j].PublicKey) < 0
	})
	return set, nil
}

func (s *ValidatorSet) TotalPower() uint64 { return s.totalPower }

// Validators returns a defensive copy in canonical public-key order.
func (s *ValidatorSet) Validators() []Validator {
	if s==nil{return nil};out:=make([]Validator,len(s.validators));for i,v:=range s.validators{out[i]=Validator{PublicKey:append(ed25519.PublicKey(nil),v.PublicKey...),Power:v.Power}};return out
}
func (s *ValidatorSet) Len() int { return len(s.validators) }

func (s *ValidatorSet) Validator(publicKey []byte) (Validator, bool) {
	v, ok := s.byID[hex.EncodeToString(publicKey)]
	if !ok { return Validator{}, false }
	v.PublicKey = append(ed25519.PublicKey(nil), v.PublicKey...)
	return v, true
}

// Proposer selects a validator by weighted round-robin over the canonical
// public-key ordering. Every node must use the same validator-set snapshot.
func (s *ValidatorSet) Proposer(height, round uint64) Validator {
	a, b := height%s.totalPower, round%s.totalPower
	slot := a + b
	if slot < a || slot >= s.totalPower {
		slot = a - (s.totalPower - b)
	}
	for _, v := range s.validators {
		if slot < v.Power {
			v.PublicKey = append(ed25519.PublicKey(nil), v.PublicKey...)
			return v
		}
		slot -= v.Power
	}
	panic("unreachable: validator power accounting is inconsistent")
}
