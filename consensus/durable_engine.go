package consensus

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// DurableRoundEngine applies consensus transitions to a private copy, persists
// the complete resulting state, and only then publishes that state in memory.
// It is a local crash-recovery layer, not a proven BFT protocol.
type DurableRoundEngine struct {
	mu sync.Mutex
	path string
	engine *RoundEngine
	persist func(string, durableEngineState) error
	poisoned bool
}

type durableEngineState struct {
	Version int
	ChainID string
	Height uint64
	Round uint64
	ValidatorSet string
	Proposal *Proposal
	LockedHash string
	LockedRound uint64
	CommittedHash string
	Prevotes map[uint64][]Vote
	Precommits map[uint64][]Vote
	Seen map[string]Vote
	Evidence []EquivocationEvidence
	ProposalEvidence []ProposalEquivocationEvidence
	Timeouts map[uint64][]TimeoutMessage
	TimeoutCertificates map[uint64]TimeoutCertificate
	TimeoutEvidence []TimeoutEquivocationEvidence
}

type durableEnvelope struct {
	Payload json.RawMessage
	SHA256 string
}

const durableEngineVersion = 6

var (
	ErrDurableState = errors.New("invalid durable consensus state")
	ErrDurableUnavailable = errors.New("durable consensus engine requires restart after persistence failure")
	ErrCommitMismatch = errors.New("canonical ledger does not match durable consensus commit")
	ErrCommitCertificateUnavailable = errors.New("durable engine has no complete commit certificate")
)

func cloneProposal(p *Proposal) *Proposal {
	if p == nil { return nil }
	out := cloneProposalValue(*p)
	return &out
}

func cloneTimeoutMessage(m TimeoutMessage) TimeoutMessage { proof := m.LockProof; m.ValidatorPublicKey = append([]byte(nil), m.ValidatorPublicKey...); m.Signature = append([]byte(nil), m.Signature...); m.LockProof = make([]Vote, len(proof)); for i, vote := range proof { m.LockProof[i] = cloneVote(vote) }; return m }

func cloneVoteMap(src map[uint64][]Vote) map[uint64][]Vote {
	out := make(map[uint64][]Vote, len(src))
	for round, votes := range src {
		out[round] = make([]Vote, len(votes))
		for i, v := range votes { out[round][i] = cloneVote(v) }
	}
	return out
}

func cloneRoundEngine(e *RoundEngine) *RoundEngine {
	out := *e
	out.proposal = cloneProposal(e.proposal)
	out.prevotes = cloneVoteMap(e.prevotes)
	out.precommits = cloneVoteMap(e.precommits)
	out.seen = make(map[string]Vote, len(e.seen))
	for k, v := range e.seen { out.seen[k] = cloneVote(v) }
	out.evidence = make([]EquivocationEvidence, len(e.evidence))
	out.proposalEvidence = e.ProposalEvidence()
	out.timeouts = make(map[uint64][]TimeoutMessage, len(e.timeouts))
	out.timeoutCertificates = make(map[uint64]TimeoutCertificate, len(e.timeoutCertificates))
	for round, messages := range e.timeouts {
		out.timeouts[round] = make([]TimeoutMessage, len(messages))
		for i, m := range messages { out.timeouts[round][i] = cloneTimeoutMessage(m) }
	}
	for round, cert := range e.timeoutCertificates { out.timeoutCertificates[round] = cloneTimeoutCertificate(cert) }
	out.timeoutEvidence = e.TimeoutEvidence()
	for i, item := range e.evidence {
		out.evidence[i] = EquivocationEvidence{First: cloneVote(item.First), Second: cloneVote(item.Second)}
	}
	return &out
}

func stateFromEngine(e *RoundEngine) durableEngineState {
	state := durableEngineState{
		Version: durableEngineVersion, ChainID: e.chainID, Height: e.height,
		Round: e.round, ValidatorSet: e.set.Fingerprint(), Proposal: cloneProposal(e.proposal),
		LockedHash: e.lockedHash, LockedRound: e.lockedRound, CommittedHash: e.committedHash,
		Prevotes: cloneVoteMap(e.prevotes), Precommits: cloneVoteMap(e.precommits),
		Seen: make(map[string]Vote, len(e.seen)), Evidence: make([]EquivocationEvidence, len(e.evidence)), ProposalEvidence: e.ProposalEvidence(),
		Timeouts: make(map[uint64][]TimeoutMessage, len(e.timeouts)), TimeoutCertificates: make(map[uint64]TimeoutCertificate, len(e.timeoutCertificates)),
		TimeoutEvidence: e.TimeoutEvidence(),
	}
	for k, v := range e.seen { state.Seen[k] = cloneVote(v) }
	for round, messages := range e.timeouts { state.Timeouts[round] = make([]TimeoutMessage, len(messages)); for i, m := range messages { state.Timeouts[round][i] = cloneTimeoutMessage(m) } }
	for round, cert := range e.timeoutCertificates { state.TimeoutCertificates[round] = cloneTimeoutCertificate(cert) }
	for i, item := range e.evidence {
		state.Evidence[i] = EquivocationEvidence{First: cloneVote(item.First), Second: cloneVote(item.Second)}
	}
	return state
}

func persistDurableState(path string, state durableEngineState) error {
	payload, err := json.Marshal(state)
	if err != nil { return err }
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(durableEnvelope{Payload: payload, SHA256: hex.EncodeToString(sum[:])})
	if err != nil { return err }
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil { return err }
	tmp, err := os.CreateTemp(dir, ".genesis-engine-*")
	if err != nil { return err }
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err != nil { _ = tmp.Close(); return err }
	if _, err = tmp.Write(data); err != nil { _ = tmp.Close(); return err }
	if err = tmp.Sync(); err != nil { _ = tmp.Close(); return err }
	if err = tmp.Close(); err != nil { return err }
	if err = os.Rename(name, path); err != nil { return err }
	d, err := os.Open(dir)
	if err != nil { return err }
	defer d.Close()
	return d.Sync()
}

func recoverDurableState(path string, set *ValidatorSet) (*RoundEngine, error) {
	data, err := os.ReadFile(path)
	if err != nil { return nil, err }
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var env durableEnvelope
	if err = dec.Decode(&env); err != nil { return nil, fmt.Errorf("%w: %v", ErrDurableState, err) }
	if err = dec.Decode(new(any)); err != io.EOF { return nil, ErrDurableState }
	sum := sha256.Sum256(env.Payload)
	if env.SHA256 != hex.EncodeToString(sum[:]) { return nil, ErrDurableState }
	pd := json.NewDecoder(bytes.NewReader(env.Payload))
	pd.DisallowUnknownFields()
	var s durableEngineState
	if err = pd.Decode(&s); err != nil { return nil, fmt.Errorf("%w: %v", ErrDurableState, err) }
	if err = pd.Decode(new(any)); err != io.EOF { return nil, ErrDurableState }
	if s.Version != durableEngineVersion || s.ChainID == "" || s.Height == 0 ||
		s.ValidatorSet != set.Fingerprint() || s.LockedRound > s.Round ||
		(s.LockedHash == "" && s.LockedRound != 0) ||
		(s.CommittedHash != "" && s.CommittedHash != s.LockedHash) {
		return nil, fmt.Errorf("%w: header invariants", ErrDurableState)
	}
	e, err := NewRoundEngine(s.ChainID, s.Height, set)
	if err != nil { return nil, err }
	e.round, e.lockedHash, e.lockedRound, e.committedHash = s.Round, s.LockedHash, s.LockedRound, s.CommittedHash
	e.proposal = cloneProposal(s.Proposal)
	if e.proposal != nil {
		if e.proposal.Round != e.round || e.proposal.Verify(set, e.chainID, e.height) != nil { return nil, fmt.Errorf("%w: recovered proposal", ErrDurableState) }
	}
	e.proposalEvidence = make([]ProposalEquivocationEvidence, len(s.ProposalEvidence))
	for i, item := range s.ProposalEvidence {
		a, b := item.First, item.Second
		if a.Verify(set, e.chainID, e.height) != nil || b.Verify(set, e.chainID, e.height) != nil ||
			a.Round != b.Round || string(a.ProposerPublicKey) != string(b.ProposerPublicKey) ||
			a.BlockHash == b.BlockHash || a.Round > s.Round {
			return nil, fmt.Errorf("%w: proposal evidence", ErrDurableState)
		}
		e.proposalEvidence[i] = ProposalEquivocationEvidence{First: cloneProposalValue(a), Second: cloneProposalValue(b)}
	}
	e.seen = make(map[string]Vote, len(s.Seen))
	for k, v := range s.Seen {
		if k != voteKey(v) || v.ChainID != e.chainID || v.Height != e.height || v.Verify(set) != nil { return nil, fmt.Errorf("%w: seen vote", ErrDurableState) }
		e.seen[k] = cloneVote(v)
	}
	indexed := make(map[string]struct{})
	for round, votes := range s.Prevotes {
		for _, v := range votes {
			k := voteKey(v)
			stored, ok := e.seen[k]
			_, alreadyIndexed := indexed[k]
			if round != v.Round || v.Step != Prevote || v.ChainID != e.chainID || v.Height != e.height ||
				v.Verify(set) != nil || !ok || stored.BlockHash != v.BlockHash || alreadyIndexed {
				return nil, fmt.Errorf("%w: prevote index", ErrDurableState)
			}
			indexed[k] = struct{}{}
		}
	}
	for round, votes := range s.Precommits {
		for _, v := range votes {
			k := voteKey(v)
			stored, ok := e.seen[k]
			_, alreadyIndexed := indexed[k]
			if round != v.Round || v.Step != Precommit || v.ChainID != e.chainID || v.Height != e.height ||
				v.Verify(set) != nil || !ok || stored.BlockHash != v.BlockHash || alreadyIndexed {
				return nil, fmt.Errorf("%w: precommit index round %d", ErrDurableState, round)
			}
			indexed[k] = struct{}{}
		}
	}
	for k := range e.seen {
		if _, ok := indexed[k]; !ok { return nil, fmt.Errorf("%w: unindexed seen vote", ErrDurableState) }
	}
	e.prevotes, e.precommits = cloneVoteMap(s.Prevotes), cloneVoteMap(s.Precommits)
	e.timeouts = make(map[uint64][]TimeoutMessage, len(s.Timeouts))
	e.timeoutCertificates = make(map[uint64]TimeoutCertificate, len(s.TimeoutCertificates))
	for round, messages := range s.Timeouts {
		if round > s.Round { return nil, fmt.Errorf("%w: timeout round beyond current", ErrDurableState) }
		seenTimeout := make(map[string]struct{})
		for _, m := range messages {
			if m.Round != round || m.Verify(set, s.ChainID, s.Height) != nil { return nil, fmt.Errorf("%w: timeout journal", ErrDurableState) }
			id := string(m.ValidatorPublicKey); if _, ok := seenTimeout[id]; ok { return nil, ErrDurableState }; seenTimeout[id] = struct{}{}
		}
		e.timeouts[round] = make([]TimeoutMessage, len(messages)); for i,m := range messages { e.timeouts[round][i] = cloneTimeoutMessage(m) }
	}
	for round, cert := range s.TimeoutCertificates {
		if round != cert.Round || cert.Verify(set, s.ChainID, s.Height) != nil || round >= s.Round { return nil, fmt.Errorf("%w: timeout certificate", ErrDurableState) }
		// A recovered certificate must be backed by the exact signed timeout
		// messages retained in the durable partial-message journal. Otherwise a
		// checksummed but internally inconsistent state could invent a round
		// transition that was never assembled from the recorded messages.
		partial := make(map[string]TimeoutMessage, len(e.timeouts[round]))
		for _, message := range e.timeouts[round] {
			partial[string(message.ValidatorPublicKey)] = message
		}
		for _, message := range cert.Messages {
			stored, ok := partial[string(message.ValidatorPublicKey)]
			if !ok || !bytes.Equal(stored.signingBytes(), message.signingBytes()) ||
				!bytes.Equal(stored.Signature, message.Signature) {
				return nil, fmt.Errorf("%w: timeout certificate journal mismatch", ErrDurableState)
			}
		}
		e.timeoutCertificates[round] = cloneTimeoutCertificate(cert)
	}
	// Validate and restore timeout equivocation evidence. The first decision
	// must be the one retained in the timeout journal; the second is preserved
	// as signed evidence but is never admitted into the certificate set.
	for _, item := range s.TimeoutEvidence {
		a, b := item.First, item.Second
		if a.Verify(set, s.ChainID, s.Height) != nil || b.Verify(set, s.ChainID, s.Height) != nil ||
			a.Round != b.Round || string(a.ValidatorPublicKey) != string(b.ValidatorPublicKey) ||
			a.LockedRound == b.LockedRound && a.LockedHash == b.LockedHash {
			return nil, ErrDurableState
		}
		found := false
		for _, stored := range e.timeouts[a.Round] {
			if string(stored.ValidatorPublicKey) == string(a.ValidatorPublicKey) &&
				bytes.Equal(stored.signingBytes(), a.signingBytes()) && bytes.Equal(stored.Signature, a.Signature) {
				found = true
				break
			}
		}
		if !found { return nil, fmt.Errorf("%w: timeout evidence missing first decision", ErrDurableState) }
		e.timeoutEvidence = append(e.timeoutEvidence, TimeoutEquivocationEvidence{
			First: cloneTimeoutMessage(a), Second: cloneTimeoutMessage(b),
		})
	}
	// Round advancement is strictly one step per verified timeout certificate.
	// Therefore every completed round below the recovered current round must
	// have exactly one durable certificate; partial messages may exist only for
	// the current round.
	if uint64(len(e.timeoutCertificates)) != s.Round {
		return nil, fmt.Errorf("%w: timeout certificate count", ErrDurableState)
	}
	for round := range e.timeouts {
		if round < s.Round {
			if _, ok := e.timeoutCertificates[round]; !ok { return nil, fmt.Errorf("%w: missing prior timeout certificate", ErrDurableState) }
		}
	}
	for _, item := range s.Evidence {
		a, b := item.First, item.Second
		first, ok := e.seen[voteKey(a)]
		if a.Verify(set) != nil || b.Verify(set) != nil || voteKey(a) != voteKey(b) || !ok ||
			first.BlockHash != a.BlockHash || a.ChainID != e.chainID || b.ChainID != e.chainID ||
			a.Height != e.height || b.Height != e.height || a.BlockHash == b.BlockHash {
			return nil, fmt.Errorf("%w: vote equivocation evidence", ErrDurableState)
		}
		e.evidence = append(e.evidence, EquivocationEvidence{First: cloneVote(a), Second: cloneVote(b)})
	}
	return e, nil
}

// OpenDurableRoundEngine loads an existing state or creates and durably stores
// a fresh engine. Existing files are never silently overwritten on corruption.
func OpenDurableRoundEngine(path, chainID string, height uint64, set *ValidatorSet) (*DurableRoundEngine, error) {
	if path == "" || set == nil || set.Len() == 0 { return nil, ErrDurableState }
	var engine *RoundEngine
	_, err := os.Stat(path)
	if err == nil {
		engine, err = recoverDurableState(path, set)
	} else if errors.Is(err, os.ErrNotExist) {
		engine, err = NewRoundEngine(chainID, height, set)
		if err == nil { err = persistDurableState(path, stateFromEngine(engine)) }
	} else { return nil, err }
	if err != nil { return nil, err }
	if engine.chainID != chainID || engine.height != height { return nil, ErrDurableState }
	return &DurableRoundEngine{path:path, engine:engine, persist: persistDurableState}, nil
}

func (d *DurableRoundEngine) persistNext(next *RoundEngine) error {
	if d.poisoned { return ErrDurableUnavailable }
	if err := d.persist(d.path, stateFromEngine(next)); err != nil {
		// A directory-sync error may occur after rename. Disk can therefore
		// contain either generation; require recovery before another transition.
		d.poisoned = true
		return err
	}
	return nil
}

// AcceptProposal persists the validated proposal before publishing it.
func (d *DurableRoundEngine) AcceptProposal(p Proposal, validateBlock func(string) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := cloneRoundEngine(d.engine)
	transitionErr := next.AcceptProposal(p, validateBlock)
	if transitionErr != nil && !errors.Is(transitionErr, ErrEquivocation) { return transitionErr }
	if err := d.persistNext(next); err != nil { return err }
	d.engine = next
	if transitionErr != nil { return transitionErr }
	return nil
}

// AddVote persists the resulting vote, lock, commit, or equivocation evidence
// before publishing the transition. An error leaves the previous engine intact.
func (d *DurableRoundEngine) AddVote(v Vote) (Action, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := cloneRoundEngine(d.engine)
	action, transitionErr := next.AddVote(v)
	if transitionErr != nil && !errors.Is(transitionErr, ErrEquivocation) { return Action{}, transitionErr }
	if err := d.persistNext(next); err != nil { return Action{}, err }
	d.engine = next
	if transitionErr != nil { return Action{}, transitionErr }
	return action, nil
}

// ApplyTimeoutCertificate durably accepts a verified quorum certificate and
// publishes the resulting one-round advancement only after persistence.
// ApplyCommitCertificate imports independently verified finality into the
// durable engine. A quorum certificate is sufficient proof to commit even when
// this process did not observe every preceding vote; the engine is persisted
// before the application is allowed to mutate canonical state.
func (d *DurableRoundEngine) ApplyCommitCertificate(cert CommitCertificate) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.poisoned { return ErrDurableUnavailable }
	if cert.ChainID != d.engine.chainID || cert.Height != d.engine.height || cert.Verify(d.engine.set) != nil {
		return ErrInvalidCommitCertificate
	}
	if d.engine.committedHash != "" {
		if d.engine.committedHash == cert.BlockHash { return nil }
		return ErrCommitMismatch
	}
	if d.engine.lockedHash != "" && cert.Round < d.engine.lockedRound {
		return ErrCommitMismatch
	}
	next := cloneRoundEngine(d.engine)
	next.lockedHash = cert.BlockHash
	next.lockedRound = next.round
	for _, vote := range cert.Votes {
		key := voteKey(vote)
		if previous, exists := next.seen[key]; exists && previous.BlockHash != vote.BlockHash {
			return ErrEquivocation
		}
		next.seen[key] = cloneVote(vote)
		found := false
		for _, existing := range next.precommits[cert.Round] {
			if string(existing.ValidatorPublicKey) == string(vote.ValidatorPublicKey) {
				if existing.BlockHash != vote.BlockHash { return ErrEquivocation }
				found = true
				break
			}
		}
		if !found { next.precommits[cert.Round] = append(next.precommits[cert.Round], cloneVote(vote)) }
	}
	next.committedHash = cert.BlockHash
	if err := d.persistNext(next); err != nil { return err }
	d.engine = next
	return nil
}

func (d *DurableRoundEngine) ApplyTimeoutCertificate(cert TimeoutCertificate) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := cloneRoundEngine(d.engine)
	if err := next.ApplyTimeoutCertificate(cert); err != nil { return err }
	if err := d.persistNext(next); err != nil { return err }
	d.engine = next
	return nil
}

// CommitCertificate reconstructs a verifiable certificate from the durable
// precommit journal for the committed block. It never fabricates signatures.
func (d *DurableRoundEngine) CommitCertificate() (CommitCertificate,error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.poisoned { return CommitCertificate{},ErrDurableUnavailable }
	if d.engine.committedHash=="" { return CommitCertificate{},ErrCommitCertificateUnavailable }
	var selectedRound uint64
	found:=false
	for round,votes:=range d.engine.precommits {
		matching:=make([]Vote,0,len(votes))
		for _,vote:=range votes { if vote.BlockHash==d.engine.committedHash { matching=append(matching,vote) } }
		_,err:=BuildCommitCertificate(matching,d.engine.set,d.engine.chainID,d.engine.height,round,d.engine.committedHash)
		if err==nil {
			if !found || round<selectedRound { selectedRound=round;found=true }
		} else if !errors.Is(err,ErrInsufficientQuorum) && !errors.Is(err,ErrInvalidCommitCertificate) {
			return CommitCertificate{},err
		}
	}
	if !found { return CommitCertificate{},ErrCommitCertificateUnavailable }
	votes:=make([]Vote,0,len(d.engine.precommits[selectedRound]))
	for _,vote:=range d.engine.precommits[selectedRound] { if vote.BlockHash==d.engine.committedHash { votes=append(votes,vote) } }
	return BuildCommitCertificate(votes,d.engine.set,d.engine.chainID,d.engine.height,selectedRound,d.engine.committedHash)
}

// PrevoteProof returns the persisted signed quorum proof for a lock.
func (d *DurableRoundEngine) PrevoteProof(round uint64, blockHash string) ([]Vote, error) {
	d.mu.Lock(); defer d.mu.Unlock(); if d.poisoned { return nil, ErrDurableUnavailable }; return d.engine.PrevoteProof(round, blockHash)
}

func (d *DurableRoundEngine) Snapshot() RoundSnapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.Snapshot()
}

func (d *DurableRoundEngine) Evidence() []EquivocationEvidence {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.Evidence()
}

func (d *DurableRoundEngine) ProposalEvidence() []ProposalEquivocationEvidence {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.ProposalEvidence()
}


// ReconcileCommittedBlock must be called by the application before resuming
// validator duties. It compares the durable consensus decision with the
// independently persisted canonical ledger tip; it never mutates either side.
func (d *DurableRoundEngine) ReconcileCommittedBlock(canonicalHeight uint64, canonicalHash string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.poisoned { return ErrDurableUnavailable }
	if d.engine.committedHash == "" || canonicalHeight != d.engine.height || canonicalHash == "" || canonicalHash != d.engine.committedHash {
		return ErrCommitMismatch
	}
	return nil
}


// AddTimeout durably stores each timeout and, once a quorum certificate is
// formed, the certificate and resulting round advancement before publication.
func (d *DurableRoundEngine) AddTimeout(m TimeoutMessage) (TimeoutCertificate, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := cloneRoundEngine(d.engine)
	cert, advanced, transitionErr := next.AddTimeout(m)
	if transitionErr != nil && !errors.Is(transitionErr, ErrEquivocation) { return TimeoutCertificate{}, false, transitionErr }
	if err := d.persistNext(next); err != nil { return TimeoutCertificate{}, false, err }
	d.engine = next
	if transitionErr != nil { return TimeoutCertificate{}, false, transitionErr }
	return cert, advanced, nil
}


// TimeoutEvidence returns defensive copies of persisted timeout equivocation evidence.
func (d *DurableRoundEngine) TimeoutEvidence() []TimeoutEquivocationEvidence {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.TimeoutEvidence()
}

// TimeoutCertificate returns a defensive copy of the verified certificate
// that advanced the engine from the specified round.
func (d *DurableRoundEngine) TimeoutCertificate(round uint64) (TimeoutCertificate, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	cert, ok := d.engine.timeoutCertificates[round]
	if !ok { return TimeoutCertificate{}, false }
	return cloneTimeoutCertificate(cert), true
}
