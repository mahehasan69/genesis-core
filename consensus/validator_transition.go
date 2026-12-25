package consensus

import (
	"errors"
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

// Verify checks the transition against the header and certificate finalized by
// the currently active set. The returned set becomes active at header.Height+1.
func (t ValidatorSetTransition) Verify(header core.BlockHeader,certificate CommitCertificate,chainID string,current *ValidatorSet)(*ValidatorSet,error){
	if current==nil || chainID=="" || !header.VerifyHash() || header.Height==math.MaxUint64 ||
		t.ActivationHeight!=header.Height+1 || t.PreviousValidatorSetFingerprint!=current.Fingerprint() ||
		t.NextValidatorSetFingerprint=="" || t.NextValidatorSetFingerprint!=header.NextValidatorSetFingerprint ||
		certificate.ChainID!=chainID || certificate.Height!=header.Height || certificate.BlockHash!=header.Hash ||
		certificate.Verify(current)!=nil {
		return nil,ErrInvalidValidatorSetTransition
	}
	next,err:=NewValidatorSet(t.Validators)
	if err!=nil || next.Fingerprint()!=t.NextValidatorSetFingerprint{return nil,ErrInvalidValidatorSetTransition}
	return next,nil
}
