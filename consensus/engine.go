package consensus

import (
	"errors"
	"fmt"
)

var (
	ErrWrongRound = errors.New("message is for a different round")
	ErrNoProposal = errors.New("no accepted proposal for this block")
	ErrRoundTimeoutRequired = errors.New("round advancement requires an elapsed timeout")
	ErrRoundNotIncreasing = errors.New("new round must be greater than current round")
	ErrAlreadyCommitted = errors.New("height is already committed")
	ErrEquivocation = errors.New("validator equivocated")
)

type ActionKind uint8

const (
	ActionNone ActionKind = iota
	ActionPrecommit
	ActionCommit
)

type Action struct {
	Kind ActionKind
	Height uint64
	Round uint64
	BlockHash string
}

type EquivocationEvidence struct {
	First Vote
	Second Vote
}

// RoundEngine is a deterministic, in-memory experimental state machine.
// It is not a complete production BFT implementation or persistent consensus WAL.
type RoundEngine struct {
	chainID string
	height uint64
	round uint64
	set *ValidatorSet
	proposal *Proposal
	lockedHash string
	lockedRound uint64
	committedHash string
	prevotes map[uint64][]Vote
	precommits map[uint64][]Vote
	seen map[string]Vote
	evidence []EquivocationEvidence
}

func NewRoundEngine(chainID string, height uint64, set *ValidatorSet) (*RoundEngine, error) {
	if chainID == "" || height == 0 || set == nil || set.Len() == 0 {
		return nil, errors.New("invalid round engine configuration")
	}
	return &RoundEngine{
		chainID: chainID, height: height, set: set,
		prevotes: make(map[uint64][]Vote), precommits: make(map[uint64][]Vote),
		seen: make(map[string]Vote),
	}, nil
}

func (e *RoundEngine) Height() uint64 { return e.height }
func (e *RoundEngine) Round() uint64 { return e.round }
func (e *RoundEngine) LockedBlock() (string, uint64) { return e.lockedHash, e.lockedRound }
func (e *RoundEngine) CommittedBlock() string { return e.committedHash }
func (e *RoundEngine) Evidence() []EquivocationEvidence {
	out := make([]EquivocationEvidence, len(e.evidence))
	copy(out, e.evidence)
	return out
}

// AcceptProposal verifies proposer identity and signature, then invokes the
// caller's deterministic block-validation function before storing the proposal.
func (e *RoundEngine) AcceptProposal(p Proposal, validateBlock func(string) error) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if p.Round != e.round { return ErrWrongRound }
	if err := p.Verify(e.set, e.chainID, e.height); err != nil { return err }
	if validateBlock == nil { return ErrInvalidProposal }
	if err := validateBlock(p.BlockHash); err != nil { return fmt.Errorf("block validation failed: %w", err) }
	copyProposal := p
	copyProposal.ProposerPublicKey = append([]byte(nil), p.ProposerPublicKey...)
	copyProposal.Signature = append([]byte(nil), p.Signature...)
	e.proposal = &copyProposal
	return nil
}

func voteKey(v Vote) string {
	return fmt.Sprintf("%d/%d/%x", v.Round, v.Step, v.ValidatorPublicKey)
}

// AddVote verifies and records a vote. A quorum of prevotes locks the block
// and emits a precommit action. A later-round prevote quorum can move the lock.
// A quorum of precommits commits the block at this height.
func (e *RoundEngine) AddVote(v Vote) (Action, error) {
	if e.committedHash != "" { return Action{}, ErrAlreadyCommitted }
	if v.Height != e.height || v.ChainID != e.chainID { return Action{}, ErrInvalidVote }
	if v.Round != e.round { return Action{}, ErrWrongRound }
	if err := v.Verify(e.set); err != nil { return Action{}, err }

	key := voteKey(v)
	if old, ok := e.seen[key]; ok {
		if old.BlockHash == v.BlockHash { return Action{}, ErrDuplicateVote }
		e.evidence = append(e.evidence, EquivocationEvidence{First: old, Second: v})
		return Action{}, ErrEquivocation
	}
	e.seen[key] = v

	switch v.Step {
	case Prevote:
		e.prevotes[v.Round] = append(e.prevotes[v.Round], v)
		has, err := e.set.HasQuorum(e.prevotes[v.Round], e.chainID, e.height, v.Round, Prevote, v.BlockHash)
		if err != nil || !has { return Action{}, err }
		if e.lockedHash != "" && e.lockedHash != v.BlockHash && v.Round <= e.lockedRound {
			return Action{}, nil
		}
		e.lockedHash, e.lockedRound = v.BlockHash, v.Round
		return Action{Kind: ActionPrecommit, Height:e.height, Round:v.Round, BlockHash:v.BlockHash}, nil
	case Precommit:
		e.precommits[v.Round] = append(e.precommits[v.Round], v)
		has, err := e.set.HasQuorum(e.precommits[v.Round], e.chainID, e.height, v.Round, Precommit, v.BlockHash)
		if err != nil || !has { return Action{}, err }
		if e.lockedHash != "" && e.lockedHash != v.BlockHash { return Action{}, nil }
		e.committedHash = v.BlockHash
		return Action{Kind:ActionCommit, Height:e.height, Round:v.Round, BlockHash:v.BlockHash}, nil
	default:
		return Action{}, ErrInvalidVote
	}
}

// AdvanceRound is called by the host timer after a round deadline expires.
// It preserves the current lock. The host is responsible for scheduling the
// timeout; this method itself does not sleep or run background goroutines.
func (e *RoundEngine) AdvanceRound(nextRound uint64, timeoutElapsed bool) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if !timeoutElapsed { return ErrRoundTimeoutRequired }
	if nextRound <= e.round { return ErrRoundNotIncreasing }
	e.round = nextRound
	e.proposal = nil
	return nil
}
