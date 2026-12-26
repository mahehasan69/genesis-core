package consensus

import (
	"errors"
	"fmt"
	"math"
	"sort"
)

var (
	ErrWrongRound = errors.New("message is for a different round")
	ErrRoundTimeoutRequired = errors.New("round advancement requires an elapsed timeout")
	ErrRoundNotIncreasing = errors.New("new round must be greater than current round")
	ErrAlreadyCommitted = errors.New("height is already committed")
	ErrEquivocation = errors.New("validator equivocated")
	ErrDuplicateProposal = errors.New("duplicate proposal for current round")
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
	First Vote `json:"first"`
	Second Vote `json:"second"`
	ValidatorSet []Validator `json:"validator_set,omitempty"`
	ValidatorSetFingerprint string `json:"validator_set_fingerprint,omitempty"`
}

type ProposalEquivocationEvidence struct {
	First Proposal
	Second Proposal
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
	proposalEvidence []ProposalEquivocationEvidence
	timeouts map[uint64][]TimeoutMessage
	timeoutCertificates map[uint64]TimeoutCertificate
	timeoutEvidence []TimeoutEquivocationEvidence
}

func NewRoundEngine(chainID string, height uint64, set *ValidatorSet) (*RoundEngine, error) {
	if chainID == "" || height == 0 || set == nil || set.Len() == 0 {
		return nil, errors.New("invalid round engine configuration")
	}
	return &RoundEngine{
		chainID: chainID, height: height, set: set,
		prevotes: make(map[uint64][]Vote), precommits: make(map[uint64][]Vote),
		seen: make(map[string]Vote), timeouts: make(map[uint64][]TimeoutMessage), timeoutCertificates: make(map[uint64]TimeoutCertificate),
	}, nil
}

func (e *RoundEngine) Height() uint64 { return e.height }
func (e *RoundEngine) Round() uint64 { return e.round }
func (e *RoundEngine) LockedBlock() (string, uint64) { return e.lockedHash, e.lockedRound }
func (e *RoundEngine) CommittedBlock() string { return e.committedHash }

// PrevoteProof returns a defensive, canonical copy of the signed quorum that established a lock.
func (e *RoundEngine) PrevoteProof(round uint64, blockHash string) ([]Vote, error) {
	if blockHash == "" { return nil, ErrInvalidVote }
	votes := votesForHash(e.prevotes[round], blockHash)
	if ok, err := e.set.HasQuorum(votes, e.chainID, e.height, round, Prevote, blockHash); err != nil || !ok { return nil, ErrInsufficientQuorum }
	out := make([]Vote, len(votes)); for i, vote := range votes { out[i] = cloneVote(vote) }
	sort.Slice(out, func(i,j int) bool { return string(out[i].ValidatorPublicKey) < string(out[j].ValidatorPublicKey) })
	return out, nil
}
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

func (e *RoundEngine) ProposalEvidence() []ProposalEquivocationEvidence {
	out := make([]ProposalEquivocationEvidence, len(e.proposalEvidence))
	for i, item := range e.proposalEvidence {
		out[i] = ProposalEquivocationEvidence{First:cloneProposalValue(item.First), Second:cloneProposalValue(item.Second)}
	}
	return out
}

func (e *RoundEngine) AcceptProposal(p Proposal, validateBlock func(string) error) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if p.Round != e.round { return ErrWrongRound }
	if err := p.Verify(e.set, e.chainID, e.height); err != nil { return err }
	if e.proposal != nil {
		if p.BlockHash == e.proposal.BlockHash { return ErrDuplicateProposal }
		e.proposalEvidence = append(e.proposalEvidence, ProposalEquivocationEvidence{
			First: cloneProposalValue(*e.proposal), Second: cloneProposalValue(p),
		})
		return ErrEquivocation
	}
	if p.Round > 0 {
		// Different validators may form different valid timeout quorum subsets.
		// Require that this node advanced with a certificate, but do not require
		// byte-identical certificates; the local lock and the proposal's own
		// verified certificate enforce the safety rules.
		if _, ok := e.timeoutCertificates[p.Round-1]; !ok || p.TimeoutCertificate == nil { return ErrInvalidProposal }
	}
	if e.lockedHash != "" && e.lockedHash != p.BlockHash {
		if p.ValidRound < 0 || uint64(p.ValidRound) <= e.lockedRound { return ErrInvalidProposal }
	}
	if validateBlock == nil { return ErrInvalidProposal }
	if err := validateBlock(p.BlockHash); err != nil { return fmt.Errorf("block validation failed: %w", err) }
	copyProposal := cloneProposalValue(p)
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
	if v.Step == Prevote && v.BlockHash != "" && (e.proposal == nil || e.proposal.BlockHash != v.BlockHash) {
		return Action{}, ErrInvalidProposal
	}
	e.seen[key] = cloneVote(v)

	switch v.Step {
	case Prevote:
		e.prevotes[v.Round] = append(e.prevotes[v.Round], cloneVote(v))
		votes := votesForHash(e.prevotes[v.Round], v.BlockHash)
		has, err := e.set.HasQuorum(votes, e.chainID, e.height, v.Round, Prevote, v.BlockHash)
		if err != nil || !has { return Action{}, err }
		// A nil prevote quorum produces a nil precommit but never creates or changes a safety lock.
		if v.BlockHash == "" { return Action{Kind:ActionPrecommit, Height:e.height, Round:v.Round}, nil }
		if e.lockedHash != "" && e.lockedHash != v.BlockHash && v.Round <= e.lockedRound {
			return Action{}, nil
		}
		e.lockedHash, e.lockedRound = v.BlockHash, v.Round
		// Precommits may arrive before this node has processed its prevote
		// quorum. They are retained as authenticated pending votes, then
		// counted only after the matching lock is established.
		pending := votesForHash(e.precommits[v.Round], v.BlockHash)
		hasPrecommit, precommitErr := e.set.HasQuorum(pending, e.chainID, e.height, v.Round, Precommit, v.BlockHash)
		if precommitErr != nil { return Action{}, precommitErr }
		if hasPrecommit {
			e.committedHash = v.BlockHash
			return Action{Kind:ActionCommit, Height:e.height, Round:v.Round, BlockHash:v.BlockHash}, nil
		}
		return Action{Kind:ActionPrecommit, Height:e.height, Round:v.Round, BlockHash:v.BlockHash}, nil
	case Precommit:
		e.precommits[v.Round] = append(e.precommits[v.Round], cloneVote(v))
		// Nil precommits are valid round messages, not block commits.
		if v.BlockHash == "" || e.lockedHash != v.BlockHash { return Action{}, nil }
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
func (e *RoundEngine) advanceRound(nextRound uint64, timeoutElapsed bool) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if !timeoutElapsed { return ErrRoundTimeoutRequired }
	if nextRound <= e.round { return ErrRoundNotIncreasing }
	e.round = nextRound
	e.proposal = nil
	return nil
}


// AddTimeout records one authenticated validator timeout. Once strictly more
// than two-thirds voting power has timed out in this round, it constructs and
// stores a canonical certificate and advances exactly one round.
func (e *RoundEngine) AddTimeout(m TimeoutMessage) (TimeoutCertificate, bool, error) {
	if e.committedHash != "" { return TimeoutCertificate{}, false, ErrAlreadyCommitted }
	// Authenticate even stale-round retries before returning an already-known
	// certificate. Otherwise malformed or foreign messages could be reported
	// to callers as if they had participated in a valid round transition.
	if err := m.Verify(e.set, e.chainID, e.height); err != nil { return TimeoutCertificate{}, false, err }
	if m.Round < e.round {
		if cert, ok := e.timeoutCertificates[m.Round]; ok { return cloneTimeoutCertificate(cert), true, nil }
		return TimeoutCertificate{}, false, ErrWrongRound
	}
	if m.Round != e.round { return TimeoutCertificate{}, false, ErrWrongRound }
	if cert, ok := e.timeoutCertificates[m.Round]; ok { return cloneTimeoutCertificate(cert), true, nil }
	for _, old := range e.timeouts[m.Round] {
		if string(old.ValidatorPublicKey) == string(m.ValidatorPublicKey) {
			// Different proof encodings for the same lock report are retries,
			// not equivocation. Only a conflicting lock decision is evidence.
			if old.LockedRound == m.LockedRound && old.LockedHash == m.LockedHash {
				return TimeoutCertificate{}, false, ErrDuplicateVote
			}
			e.timeoutEvidence = append(e.timeoutEvidence, TimeoutEquivocationEvidence{
				First: cloneTimeoutMessage(old), Second: cloneTimeoutMessage(m),
			})
			return TimeoutCertificate{}, false, ErrEquivocation
		}
	}
	if e.round == math.MaxUint64 { return TimeoutCertificate{}, false, ErrRoundNotIncreasing }
	m = cloneTimeoutMessage(m)
	candidate := make([]TimeoutMessage, len(e.timeouts[m.Round]), len(e.timeouts[m.Round])+1)
	for i, old := range e.timeouts[m.Round] { candidate[i] = cloneTimeoutMessage(old) }
	candidate = append(candidate, m)
	cert, err := BuildTimeoutCertificate(candidate, e.set, e.chainID, e.height, m.Round)
	if err != nil {
		if errors.Is(err, ErrInsufficientQuorum) {
			e.timeouts[m.Round] = candidate
			return TimeoutCertificate{}, false, nil
		}
		return TimeoutCertificate{}, false, err
	}
	if err := e.ApplyTimeoutCertificate(cert); err != nil { return TimeoutCertificate{}, false, err }
	return cloneTimeoutCertificate(cert), true, nil
}

func cloneTimeoutCertificate(c TimeoutCertificate) TimeoutCertificate {
	out := TimeoutCertificate{ChainID:c.ChainID, Height:c.Height, Round:c.Round, Messages:make([]TimeoutMessage,len(c.Messages))}
	for i,m := range c.Messages {
		out.Messages[i] = cloneTimeoutMessage(m)
	}
	return out
}


// ApplyTimeoutCertificate accepts only a valid certificate for the current
// round. It merges its signed messages into the local timeout set and advances
// exactly one round while preserving the existing lock.
func (e *RoundEngine) ApplyTimeoutCertificate(cert TimeoutCertificate) error {
	if e.committedHash != "" { return ErrAlreadyCommitted }
	if cert.Round != e.round || cert.Verify(e.set, e.chainID, e.height) != nil { return ErrInvalidTimeout }
	if e.round == math.MaxUint64 { return ErrRoundNotIncreasing }
	candidate := make([]TimeoutMessage, len(e.timeouts[cert.Round]), len(e.timeouts[cert.Round])+len(cert.Messages))
	for i, old := range e.timeouts[cert.Round] { candidate[i] = cloneTimeoutMessage(old) }
	for _, message := range cert.Messages {
		found := false
		for _, old := range candidate {
			if string(old.ValidatorPublicKey) != string(message.ValidatorPublicKey) { continue }
			if old.LockedRound != message.LockedRound || old.LockedHash != message.LockedHash { return ErrEquivocation }
			found = true
			break
		}
		if !found { candidate = append(candidate, cloneTimeoutMessage(message)) }
	}
	e.timeouts[cert.Round] = candidate
	e.timeoutCertificates[cert.Round] = cloneTimeoutCertificate(cert)
	return e.advanceRound(e.round+1, true)
}

 
// TimeoutEvidence returns defensive copies of all retained timeout equivocations.
func (e *RoundEngine) TimeoutEvidence() []TimeoutEquivocationEvidence {
	out := make([]TimeoutEquivocationEvidence, len(e.timeoutEvidence))
	for i, item := range e.timeoutEvidence {
		out[i] = TimeoutEquivocationEvidence{First: cloneTimeoutMessage(item.First), Second: cloneTimeoutMessage(item.Second)}
	}
	return out
}
