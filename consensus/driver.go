package consensus

import (
	"crypto/ed25519"
	"errors"
	"sync"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
)

// ErrNotValidator indicates that the local signing key is not in the configured set.
var ErrNotValidator = errors.New("local key is not a member of the validator set")

// Driver is an application-controlled bridge between durable consensus state
// and the signer guard. Networking and timeout scheduling remain caller-owned.
type Driver struct {
	mu sync.Mutex
	engine *DurableRoundEngine
	signer *SignerGuard
	set *ValidatorSet
	chainID string
	height uint64
	validateBlock func(string) error
}

type DriverConfig struct {
	ChainID string
	Height uint64
	ValidatorSet *ValidatorSet
	PrivateKey ed25519.PrivateKey
	EnginePath string
	SignerJournalPath string
	ValidateBlock func(string) error
}

func OpenDriver(cfg DriverConfig) (*Driver, error) {
	if cfg.ChainID == "" || cfg.Height == 0 || cfg.ValidatorSet == nil ||
		len(cfg.PrivateKey) != ed25519.PrivateKeySize || cfg.EnginePath == "" ||
		cfg.SignerJournalPath == "" || cfg.ValidateBlock == nil {
		return nil, ErrDurableState
	}
	pub := cfg.PrivateKey.Public().(ed25519.PublicKey)
	if _, ok := cfg.ValidatorSet.Validator(pub); !ok { return nil, ErrNotValidator }
	engine, err := OpenDurableRoundEngine(cfg.EnginePath, cfg.ChainID, cfg.Height, cfg.ValidatorSet)
	if err != nil { return nil, err }
	signer, err := OpenSignerGuard(cfg.SignerJournalPath, cfg.ChainID, cfg.PrivateKey)
	if err != nil { return nil, err }
	return &Driver{engine:engine, signer:signer, set:cfg.ValidatorSet,
		chainID:cfg.ChainID, height:cfg.Height, validateBlock:cfg.ValidateBlock}, nil
}

// OpenDriverForHeight derives the signing and verification set from the
// authenticated durable history. This is the restart-safe entry point for a
// validator at a height that may follow one or more set transitions. A
// conflicting caller-supplied set is rejected rather than trusted.
func OpenDriverForHeight(cfg DriverConfig, history *ValidatorSetHistory) (*Driver, error) {
	if history == nil || cfg.Height == 0 {
		return nil, ErrValidatorSetHistory
	}
	authenticated, err := history.SetForHeight(cfg.Height)
	if err != nil {
		return nil, err
	}
	if cfg.ValidatorSet != nil && cfg.ValidatorSet.Fingerprint() != authenticated.Fingerprint() {
		return nil, ErrInvalidValidatorSetTransition
	}
	cfg.ValidatorSet = authenticated
	return OpenDriver(cfg)
}

// Propose creates and persists the current-round proposal if this key is the
// deterministic proposer. It then processes the proposal locally and returns
// the proposal plus this validator's first prevote.
func (d *Driver) Propose(blockHash string) (Proposal, Vote, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.proposeLocked(blockHash, -1, nil)
}

// ProposeWithValidRound creates a later-round proposal carrying the exact
// prevote certificate needed to move beyond a lock reported by the timeout
// certificate. The certificate is checked by the durable engine before voting.
func (d *Driver) ProposeWithValidRound(blockHash string, validRound int64, validRoundVotes []Vote) (Proposal, Vote, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.proposeLocked(blockHash, validRound, validRoundVotes)
}

func (d *Driver) proposeLocked(blockHash string, validRound int64, validRoundVotes []Vote) (Proposal, Vote, error) {
	snapshot := d.engine.Snapshot()
	if snapshot.CommittedHash != "" { return Proposal{}, Vote{}, ErrAlreadyCommitted }
	proposer := d.set.Proposer(d.height, snapshot.Round)
	pub := d.signer.publicKey
	if string(proposer.PublicKey) != string(pub) { return Proposal{}, Vote{}, ErrInvalidProposal }
	var timeoutCertificate *TimeoutCertificate
	if snapshot.Round > 0 {
		cert, ok := d.engine.TimeoutCertificate(snapshot.Round-1)
		if !ok { return Proposal{}, Vote{}, ErrInvalidProposal }
		timeoutCertificate = &cert
	}
	p := Proposal{ChainID:d.chainID, Height:d.height, Round:snapshot.Round,
		BlockHash:blockHash, ValidRound:validRound, ValidRoundVotes:validRoundVotes,
		TimeoutCertificate:timeoutCertificate}
	if err := d.signer.SignProposalDecision(&p); err != nil { return Proposal{}, Vote{}, err }
	if err := d.engine.AcceptProposal(p, d.validateBlock); err != nil { return Proposal{}, Vote{}, err }
	v, err := d.signer.SignVote(d.height, snapshot.Round, Prevote, blockHash)
	if err != nil { return Proposal{}, Vote{}, err }
	if _, err = d.engine.AddVote(v); err != nil { return Proposal{}, Vote{}, err }
	return p, v, nil
}

// PrevoteNil records a signed nil prevote for the current round. If this
// completes a nil-prevote quorum, the driver also durably signs and records
// the corresponding nil precommit. The caller must relay both returned votes.
func (d *Driver) PrevoteNil() (Vote, *Vote, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	snapshot := d.engine.Snapshot()
	if snapshot.CommittedHash != "" { return Vote{}, nil, ErrAlreadyCommitted }
	prevote, err := d.signer.SignVote(d.height, snapshot.Round, Prevote, "")
	if err != nil { return Vote{}, nil, err }
	action, err := d.engine.AddVote(prevote)
	if err != nil { return Vote{}, nil, err }
	if action.Kind != ActionPrecommit || action.BlockHash != "" { return prevote, nil, nil }
	precommit, err := d.signer.SignVote(d.height, snapshot.Round, Precommit, "")
	if err != nil { return Vote{}, nil, err }
	if _, err = d.engine.AddVote(precommit); err != nil && !errors.Is(err, ErrDuplicateVote) { return Vote{}, nil, err }
	return prevote, &precommit, nil
}

// HandleProposal independently validates and durably records a proposal,
// then returns the local guarded prevote. Callers relay the returned vote.
func (d *Driver) HandleProposal(p Proposal) (Vote, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p.Height != d.height { return Vote{}, ErrInvalidProposal }
	if err := d.engine.AcceptProposal(p, d.validateBlock); err != nil { return Vote{}, err }
	v, err := d.signer.SignVote(p.Height, p.Round, Prevote, p.BlockHash)
	if err != nil { return Vote{}, err }
	if _, err = d.engine.AddVote(v); err != nil { return Vote{}, err }
	return v, nil
}

// HandleVote records a verified vote. A prevote quorum produces one guarded
// precommit; a precommit quorum returns ActionCommit to the application.
// Returned votes must be broadcast by the caller.
func (d *Driver) HandleVote(v Vote) (*Vote, Action, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	// Network relays can legitimately deliver additional precommits after this
	// node has durably committed. Treat a valid matching precommit as an
	// idempotent commit notification instead of losing the application callback
	// behind ErrAlreadyCommitted.
	snapshot := d.engine.Snapshot()
	if snapshot.CommittedHash != "" {
		if v.ChainID != d.chainID || v.Height != d.height || v.Verify(d.set) != nil {
			return nil, Action{}, ErrInvalidVote
		}
		if v.Step == Precommit && v.BlockHash == snapshot.CommittedHash {
			return nil, Action{Kind: ActionCommit, Height: d.height, Round: v.Round, BlockHash: snapshot.CommittedHash}, nil
		}
		return nil, Action{}, ErrAlreadyCommitted
	}

	action, err := d.engine.AddVote(v)
	if err != nil { return nil, Action{}, err }
	if action.Kind == ActionPrecommit {
		out, signErr := d.signer.SignVote(action.Height, action.Round, Precommit, action.BlockHash)
		if signErr != nil { return nil, Action{}, signErr }
		next, addErr := d.engine.AddVote(out)
		if addErr != nil && !errors.Is(addErr, ErrDuplicateVote) { return nil, Action{}, addErr }
		if errors.Is(addErr, ErrDuplicateVote) { return &out, Action{}, nil }
		if next.Kind == ActionCommit { return &out, next, nil }
		return &out, Action{}, nil
	}
	if action.Kind == ActionCommit { return nil, action, nil }
	return nil, Action{}, nil
}

// OpenNextHeight opens a fresh durable driver under the validator set proven
// by the committed transition. The caller may omit cfg.ValidatorSet: the
// authenticated transition, not caller configuration, is authoritative.
func (d *Driver) OpenNextHeight(cfg DriverConfig,header core.BlockHeader,transition ValidatorSetTransition,certificate CommitCertificate,canonicalHeight uint64,canonicalHash string)(*Driver,error){
	d.mu.Lock()
	defer d.mu.Unlock()
	snapshot:=d.engine.Snapshot()
	if snapshot.CommittedHash=="" || snapshot.CommittedHash!=header.Hash || canonicalHeight!=d.height || canonicalHash!=header.Hash {
		return nil,ErrCommitMismatch
	}
	if err:=d.engine.ReconcileCommittedBlock(canonicalHeight,canonicalHash);err!=nil{return nil,err}
	nextSet,err:=transition.Verify(header,certificate,d.chainID,d.set)
	if err!=nil{return nil,err}
	if cfg.ChainID!=d.chainID || cfg.Height!=transition.ActivationHeight ||
		(cfg.ValidatorSet!=nil && cfg.ValidatorSet.Fingerprint()!=nextSet.Fingerprint()) ||
		cfg.EnginePath=="" || cfg.EnginePath==d.engine.path {
		return nil,ErrInvalidValidatorSetTransition
	}
	cfg.ValidatorSet=nextSet
	return OpenDriver(cfg)
}

// AcceptCommitCertificate durably imports a quorum certificate received from
// another authenticated validator. It never creates signatures.
func (d *Driver) AcceptCommitCertificate(certificate CommitCertificate) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if certificate.ChainID != d.chainID || certificate.Height != d.height || certificate.Verify(d.set) != nil {
		return ErrInvalidCommitCertificate
	}
	return d.engine.ApplyCommitCertificate(certificate)
}

// ProposalContext returns the timeout-certificate lock proof required for a
// safe proposal in the current round. A nil lock is represented by validRound -1.
func (d *Driver) ProposalContext() (int64, []Vote, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	snapshot := d.engine.Snapshot()
	if snapshot.Round == 0 { return -1, nil, nil }
	certificate, ok := d.engine.TimeoutCertificate(snapshot.Round-1)
	if !ok { return -1, nil, ErrInvalidProposal }
	hash, round, err := certificate.HighestLock()
	if err != nil { return -1, nil, err }
	if round < 0 { return -1, nil, nil }
	for _, message := range certificate.Messages {
		if message.LockedRound == round && message.LockedHash == hash {
			proof := make([]Vote, len(message.LockProof))
			for i, vote := range message.LockProof { proof[i] = cloneVote(vote) }
			return round, proof, nil
		}
	}
	return -1, nil, ErrInvalidTimeout
}

// CommitCertificate returns the durable signed precommit quorum for the
// block this driver committed, suitable for independent light-client checks.
func (d *Driver) CommitCertificate() (CommitCertificate,error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.CommitCertificate()
}

// Snapshot exposes a copy of the durable consensus safety summary.
func (d *Driver) Reconcile(canonicalHeight uint64, canonicalHash string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.ReconcileCommittedBlock(canonicalHeight, canonicalHash)
}
func (d *Driver) PublicKey() ed25519.PublicKey {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append(ed25519.PublicKey(nil), d.signer.publicKey...)
}

func (d *Driver) Snapshot() RoundSnapshot { return d.engine.Snapshot() }

func (d *Driver) ProposalEvidence() []ProposalEquivocationEvidence { return d.engine.ProposalEvidence() }
// DoubleSignReportEvidence converts durable consensus evidence into the
// chain-bound economics wire format accepted by the report-double-sign CLI.
func (d *Driver) DoubleSignReportEvidence() []economics.DoubleSignEvidence {
	evidence:=d.VoteEvidence()
	out:=make([]economics.DoubleSignEvidence,0,len(evidence))
	for _,item:=range evidence {
		convert:=func(v Vote) economics.SignedVoteEvidence {
			return economics.SignedVoteEvidence{ChainID:v.ChainID,Height:v.Height,Round:v.Round,Step:uint8(v.Step),BlockHash:v.BlockHash,ValidatorPublicKey:append([]byte(nil),v.ValidatorPublicKey...),Signature:append([]byte(nil),v.Signature...)}
		}
		entries:=make([]economics.ValidatorSetEntry,len(item.ValidatorSet))
		for i,validator:=range item.ValidatorSet{entries[i]=economics.ValidatorSetEntry{PublicKey:append([]byte(nil),validator.PublicKey...),Power:validator.Power}}
		out=append(out,economics.DoubleSignEvidence{First:convert(item.First),Second:convert(item.Second),ValidatorSet:entries,ValidatorSetFingerprint:item.ValidatorSetFingerprint})
	}
	return out
}

func (d *Driver) VoteEvidence() []EquivocationEvidence {
	out:=d.engine.Evidence()
	if d.set==nil{return out}
	fingerprint:=d.set.Fingerprint()
	for i:=range out{out[i].ValidatorSet=d.set.Validators();out[i].ValidatorSetFingerprint=fingerprint}
	return out
}

func (d *Driver) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.signer.Close()
}

// Timeout signs and durably records this validator's timeout for the current
// round. The returned message should be broadcast to peers.
func (d *Driver) Timeout() (TimeoutMessage, TimeoutCertificate, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	snapshot := d.engine.Snapshot()
	if snapshot.CommittedHash != "" { return TimeoutMessage{}, TimeoutCertificate{}, false, ErrAlreadyCommitted }
	lockedRound := int64(-1)
	if snapshot.LockedHash != "" {
		if snapshot.LockedRound > uint64(1<<63-1) { return TimeoutMessage{}, TimeoutCertificate{}, false, ErrInvalidTimeout }
		lockedRound = int64(snapshot.LockedRound)
	}
	var lockProof []Vote
	if snapshot.LockedHash != "" {
		var proofErr error
		lockProof, proofErr = d.engine.PrevoteProof(snapshot.LockedRound, snapshot.LockedHash)
		if proofErr != nil { return TimeoutMessage{}, TimeoutCertificate{}, false, proofErr }
	}
	m, err := d.signer.SignTimeoutWithProof(d.height, snapshot.Round, snapshot.LockedHash, lockedRound, lockProof, d.set)
	if err != nil { return TimeoutMessage{}, TimeoutCertificate{}, false, err }
	cert, advanced, err := d.engine.AddTimeout(m)
	if err != nil && !errors.Is(err, ErrDuplicateVote) { return TimeoutMessage{}, TimeoutCertificate{}, false, err }
	return m, cert, advanced, nil
}

// HandleTimeout verifies and durably records a peer timeout. A quorum
// certificate advances this driver's engine to the next round.
func (d *Driver) HandleTimeout(m TimeoutMessage) (TimeoutCertificate, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if m.Height != d.height { return TimeoutCertificate{}, false, ErrInvalidTimeout }
	return d.engine.AddTimeout(m)
}

// TimeoutCertificate returns the durable quorum proof that advanced the
// specified round. Proposers use its highest lock proof in later-round proposals.
func (d *Driver) TimeoutCertificate(round uint64) (TimeoutCertificate, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.TimeoutCertificate(round)
}

// TimeoutEvidence exposes defensive copies of the durable timeout equivocation
// records for operator reporting and network evidence propagation.
func (d *Driver) TimeoutEvidence() []TimeoutEquivocationEvidence {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.engine.TimeoutEvidence()
}
