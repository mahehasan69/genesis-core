package storage

import (
	"errors"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

var (
	ErrInvalidFinalityHistory = errors.New("invalid finalized fork history")
	ErrConflictingFinality = errors.New("conflicting certified finality detected")
)

// FinalizedHistory is a structurally validated candidate chain plus the
// commit certificates and validator sets needed to verify its finalized
// prefix. Certificates must be contiguous from height one.
type FinalizedHistory struct {
	Blocks []core.Block
	Certificates map[uint64]consensus.CommitCertificate
	ValidatorSets map[uint64]*consensus.ValidatorSet
	// ValidateBlock must execute the block against a disposable/candidate
	// parent state and reject any invalid state transition. It is called only
	// for blocks covered by a contiguous, verified commit-certificate prefix.
	ValidateBlock func(parent, block core.Block) error
}

// ForkChoiceDecision identifies a certified prefix. It deliberately does not
// mutate a ledger or select an unfinalized tip.
type ForkChoiceDecision struct {
	SelectedSource string
	FinalizedHeight uint64
	FinalizedHash string
	CommonAncestorHeight uint64
}

// ValidateFinalizedHistory returns the highest contiguous, certificate-backed
// prefix after checking its state transitions. Structurally valid but
// uncertified suffix blocks do not participate in finality validation.
func ValidateFinalizedHistory(chainID string, history FinalizedHistory) (uint64, string, error) {
	return finalizedPrefix(chainID, history)
}

func finalizedPrefix(chainID string, history FinalizedHistory) (uint64, string, error) {
	if chainID == "" || len(history.Blocks) == 0 || history.ValidateBlock == nil || len(history.Certificates) != len(history.ValidatorSets) {
		return 0, "", ErrInvalidFinalityHistory
	}
	// Validate the complete candidate's encoding and hash-linked structure,
	// but do not execute an uncertified suffix as if it were canonical.
	if err := validateHistory(history.Blocks); err != nil {
		return 0, "", err
	}
	var height uint64
	for index := 1; index < len(history.Blocks); index++ {
		block := history.Blocks[index]
		certificate, ok := history.Certificates[block.Height]
		if !ok { break }
		set := history.ValidatorSets[block.Height]
		if set == nil || certificate.ChainID != chainID ||
			certificate.Height != block.Height || certificate.BlockHash != block.Hash ||
			certificate.Verify(set) != nil {
			return 0, "", ErrInvalidFinalityHistory
		}
		height = block.Height
	}
	for certifiedHeight := range history.Certificates {
		if certifiedHeight == 0 || certifiedHeight > height {
			return 0, "", ErrInvalidFinalityHistory
		}
		if history.ValidatorSets[certifiedHeight] == nil {
			return 0, "", ErrInvalidFinalityHistory
		}
	}
	if height >= uint64(len(history.Blocks)) { return 0, "", ErrInvalidFinalityHistory }
	// State execution is required only through the certified checkpoint.
	for index := 1; index <= int(height); index++ {
		if err := history.ValidateBlock(history.Blocks[index-1], history.Blocks[index]); err != nil {
			return 0, "", ErrInvalidFinalityHistory
		}
	}
	return height, history.Blocks[height].Hash, nil
}

// SelectFinalizedFork compares two candidate histories using verified
// greater-than-two-thirds commit certificates. It never uses peer-reported
// height or an uncertified suffix to select a winner. A conflict at or below
// either history's finalized checkpoint is a hard safety error.
func SelectFinalizedFork(chainID string, local, remote FinalizedHistory) (ForkChoiceDecision, error) {
	report, err := AnalyzeFork(local.Blocks, remote.Blocks)
	if err != nil { return ForkChoiceDecision{}, err }
	localHeight, localHash, err := finalizedPrefix(chainID, local)
	if err != nil { return ForkChoiceDecision{}, err }
	remoteHeight, remoteHash, err := finalizedPrefix(chainID, remote)
	if err != nil { return ForkChoiceDecision{}, err }

	minFinalized := localHeight
	if remoteHeight < minFinalized { minFinalized = remoteHeight }
	if report.CommonAncestorHeight < minFinalized {
		return ForkChoiceDecision{}, ErrConflictingFinality
	}
	for height := uint64(1); height <= minFinalized; height++ {
		localSet, remoteSet := local.ValidatorSets[height], remote.ValidatorSets[height]
		if localSet == nil || remoteSet == nil || localSet.Fingerprint() != remoteSet.Fingerprint() {
			return ForkChoiceDecision{}, ErrConflictingFinality
		}
	}
	if localHeight == remoteHeight {
		if localHash != remoteHash { return ForkChoiceDecision{}, ErrConflictingFinality }
		return ForkChoiceDecision{SelectedSource:"local", FinalizedHeight:localHeight, FinalizedHash:localHash, CommonAncestorHeight:report.CommonAncestorHeight}, nil
	}
	if remoteHeight > localHeight {
		return ForkChoiceDecision{SelectedSource:"remote", FinalizedHeight:remoteHeight, FinalizedHash:remoteHash, CommonAncestorHeight:report.CommonAncestorHeight}, nil
	}
	return ForkChoiceDecision{SelectedSource:"local", FinalizedHeight:localHeight, FinalizedHash:localHash, CommonAncestorHeight:report.CommonAncestorHeight}, nil
}
