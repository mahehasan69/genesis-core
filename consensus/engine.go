package consensus

import (
	"errors"
	"fmt"
)

var (
	ErrWrongRound = errors.New("message is for a different round")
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
func cloneVote(v Vote) Vote {
	v.ValidatorPublicKey = append([]byte(nil), v.ValidatorPublicKey...)
	v.Signature = append([]byte(nil), v.Signature...)
	return v
}

func (e *RoundEngine) Evidence() []EquivocationEvidence {
	out := make([]EquivocationEvidence, len(e.evidence))
	for i, item := range e.evidence {
		out[i] = EquivocationEvidence{First:cloneVote(item.First), Second:cloneVote(item.Second)}
	}
	return out
}

func (e *RoundEngine) AcceptProposal(p Proposal, validateBlock func(string) error) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if p.Round != e.round { return ErrWrongRound }
	if err := p.Verify(e.set, e.chainID, e.height); err != nil { return err }
	if e.lockedHash != "" && e.lockedHash != p.BlockHash {
		if p.ValidRound < 0 || uint64(p.ValidRound) <= e.lockedRound { return ErrInvalidProposal }
	}
	if validateBlock == nil { return ErrInvalidProposal }
	if err := validateBlock(p.BlockHash); err != nil { return fmt.Errorf("block validation failed: %w", err) }
	copyProposal := p
	copyProposal.ProposerPublicKey = append([]byte(nil), p.ProposerPublicKey...)
	copyProposal.Signature = append([]byte(nil), p.Signature...)
	copyProposal.ValidRoundVotes = make([]Vote, len(p.ValidRoundVotes))
	for i, vote := range p.ValidRoundVotes { copyProposal.ValidRoundVotes[i] = cloneVote(vote) }
	e.proposal = &copyProposal
	return nil
}

func voteKey(v Vote) string {
	return fmt.Sprintf("%d/%d/%x", v.Round, v.Step, v.ValidatorPublicKey)
}

func votesForHash(votes []Vote, hash string) []Vote {
	filtered := make([]Vote, 0, len(votes))
	for _, vote := range votes {
		if vote.BlockHash == hash { filtered = append(filtered, vote) }
	}
	return filtered
}

// AddVote returns a precommit or commit action only after a matching quorum.
// Invalid first prevotes are rejected before indexing; conflicting signed retries are retained as evidence.
// This is an experimental simplified state machine, not a complete BFT protocol.
func (e *RoundEngine) AddVote(v Vote) (Action, error) {
	if e.committedHash != "" { return Action{}, ErrAlreadyCommitted }
	if v.Height != e.height || v.ChainID != e.chainID { return Action{}, ErrInvalidVote }
	if v.Round != e.round { return Action{}, ErrWrongRound }
	if err := v.Verify(e.set); err != nil { return Action{}, err }
	key := voteKey(v)
	if old, ok := e.seen[key]; ok {
		if old.BlockHash == v.BlockHash { return Action{}, ErrDuplicateVote }
		// A second valid signature for another block is evidence even if that
		// block is not the proposal currently being processed.
		e.evidence = append(e.evidence, EquivocationEvidence{First: cloneVote(old), Second: cloneVote(v)})
		return Action{}, ErrEquivocation
	}
	// For a first prevote, validate proposal context before reserving the vote slot.
	// Invalid traffic must never poison the per-validator equivocation index.
	if v.Step == Prevote && (e.proposal == nil || e.proposal.BlockHash != v.BlockHash) {
		return Action{}, ErrInvalidProposal
	}
	e.seen[key] = cloneVote(v)

	switch v.Step {
	case Prevote:
		e.prevotes[v.Round] = append(e.prevotes[v.Round], cloneVote(v))
		votes := votesForHash(e.prevotes[v.Round], v.BlockHash)
		has, err := e.set.HasQuorum(votes, e.chainID, e.height, v.Round, Prevote, v.BlockHash)
		if err != nil || !has { return Action{}, err }
		if e.lockedHash != "" && e.lockedHash != v.BlockHash && v.Round <= e.lockedRound {
			return Action{}, nil
		}
		e.lockedHash, e.lockedRound = v.BlockHash, v.Round
		return Action{Kind:ActionPrecommit, Height:e.height, Round:v.Round, BlockHash:v.BlockHash}, nil
	case Precommit:
		if e.lockedHash != v.BlockHash { return Action{}, nil }
		e.precommits[v.Round] = append(e.precommits[v.Round], cloneVote(v))
		votes := votesForHash(e.precommits[v.Round], v.BlockHash)
		has, err := e.set.HasQuorum(votes, e.chainID, e.height, v.Round, Precommit, v.BlockHash)
		if err != nil || !has { return Action{}, err }
		e.committedHash = v.BlockHash
		return Action{Kind:ActionCommit, Height:e.height, Round:v.Round, BlockHash:v.BlockHash}, nil
	default:
		return Action{}, ErrInvalidVote
	}
}

// The host schedules deadlines and calls AdvanceRound after a timeout.
// Locks survive round changes. This method does not create timers or goroutines.
func (e *RoundEngine) AdvanceRound(nextRound uint64, timeoutElapsed bool) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if !timeoutElapsed { return ErrRoundTimeoutRequired }
	if nextRound <= e.round { return ErrRoundNotIncreasing }
	e.round = nextRound
	e.proposal = nil
	return nil
}
