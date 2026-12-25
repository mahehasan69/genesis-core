// Package lightclient verifies block-header continuity together with validator
// commit certificates. It intentionally requires a trusted validator set.
package lightclient

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

var ErrInvalidFinalizedChain = errors.New("invalid finalized header chain")

type ValidatorSetTransition struct {
	ActivationHeight uint64 `json:"activation_height"`
	PreviousValidatorSetFingerprint string `json:"previous_validator_set_fingerprint"`
	NextValidatorSetFingerprint string `json:"next_validator_set_fingerprint"`
	Validators []consensus.Validator `json:"validators"`
}

type FinalizedHeader struct {
	Header core.BlockHeader `json:"header"`
	Certificate consensus.CommitCertificate `json:"certificate"`
	Transition *ValidatorSetTransition `json:"transition,omitempty"`
}

// VerifyFinalizedHeaderChain checks structural header continuity from a trusted
// anchor and verifies a strict weighted precommit quorum for every header.
// The same validator set is used throughout; validator-set transitions are
// deliberately not inferred or accepted by this version.
func VerifyFinalizedHeaderChain(entries []FinalizedHeader,trustedHeight uint64,trustedHash,chainID string,set *consensus.ValidatorSet)error {
	return VerifyFinalizedHeaderChainWithTransitions(entries,trustedHeight,trustedHash,chainID,set)
}

// VerifyFinalizedHeaderChainWithTransitions verifies each header using the
// validator set active at that height. A transition is authorized by the
// current set's commit certificate for a header that commits the next-set
// fingerprint; the new set activates exactly at the following height.
func VerifyFinalizedHeaderChainWithTransitions(entries []FinalizedHeader,trustedHeight uint64,trustedHash,chainID string,initialSet *consensus.ValidatorSet)error {
	if len(entries)==0 || chainID=="" || initialSet==nil{return ErrInvalidFinalizedChain}
	headers:=make([]core.BlockHeader,len(entries))
	currentSet:=initialSet
	for i,entry:=range entries {
		header,cert:=entry.Header,entry.Certificate
		if !header.VerifyHash() || cert.ChainID!=chainID || cert.Height!=header.Height || cert.BlockHash!=header.Hash {
			return fmt.Errorf("%w: certificate/header mismatch at height %d",ErrInvalidFinalizedChain,header.Height)
		}
		if err:=cert.Verify(currentSet);err!=nil{return fmt.Errorf("%w: certificate at height %d: %v",ErrInvalidFinalizedChain,header.Height,err)}
		if header.NextValidatorSetFingerprint=="" {
			if entry.Transition!=nil{return fmt.Errorf("%w: unexpected transition data at height %d",ErrInvalidFinalizedChain,header.Height)}
		} else {
			transition:=entry.Transition
			if transition==nil || header.Height==^uint64(0) || transition.ActivationHeight!=header.Height+1 ||
				transition.PreviousValidatorSetFingerprint!=currentSet.Fingerprint() ||
				transition.NextValidatorSetFingerprint!=header.NextValidatorSetFingerprint {
				return fmt.Errorf("%w: invalid validator-set transition at height %d",ErrInvalidFinalizedChain,header.Height)
			}
			nextSet,err:=consensus.NewValidatorSet(transition.Validators)
			if err!=nil || nextSet.Fingerprint()!=header.NextValidatorSetFingerprint {
				return fmt.Errorf("%w: next validator set does not match header commitment at height %d",ErrInvalidFinalizedChain,header.Height)
			}
			currentSet=nextSet
		}
		headers[i]=header
	}
	if err:=core.VerifyHeaderChain(headers,trustedHeight,trustedHash);err!=nil{return fmt.Errorf("%w: %v",ErrInvalidFinalizedChain,err)}
	return nil
}

// Digest commits to the ordered header hashes and their canonical certificate
// digests. It is an identifier, not a substitute for VerifyFinalizedHeaderChain.
func Digest(entries []FinalizedHeader)(string,error){
	if len(entries)==0{return "",ErrInvalidFinalizedChain}
	data:=append([]byte("GENESIS-FINALIZED-HEADER-CHAIN-v1"),0)
	for _,entry:=range entries{
		certDigest,err:=entry.Certificate.Digest();if err!=nil{return "",err}
		data=append(data,[]byte(entry.Header.Hash)...)
		data=append(data,0)
		data=append(data,[]byte(certDigest)...)
		data=append(data,0)
	}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}
