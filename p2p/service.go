package p2p

import (
	"encoding/json"
	"crypto/sha256"
	"context"
	"time"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/mempool"
)

const (
	MessageBlockRequest = "block_request"
	MessageBlockBatch = "block_batch"
	MessageSyncStatusRequest = "sync_status_request"
	MessageSyncStatus = "sync_status"
	MessageTimeoutEvidence = "consensus_timeout_evidence"
	MessageProposalEvidence = "consensus_proposal_evidence"
	MessageVoteEvidence = "consensus_vote_evidence"
	MessageCommitCertificate = "consensus_commit_certificate"
	MessageValidatorSetTransition = "validator_set_transition"
	MessageValidatorTransitionRequest = "validator_transition_request"
	MessageValidatorTransitionBatch = "validator_transition_batch"
	MessageValidatorTransitionAck = "validator_transition_ack"
	MessageCandidateBlock = "consensus_candidate_block"
	maxValidatorTransitionBatch = 100
	maxSyncBatch = 100
	defaultSeenLimit = 10000
)

var (
	ErrDuplicateMessage = errors.New("duplicate network message")
	ErrInvalidPayload = errors.New("invalid network payload")
)

// ServiceConfig connects authenticated transport messages to application validation.
// Callbacks must validate state transitions; transport signatures alone do not make data valid.
type ServiceConfig struct {
	Node *Node
	Pool *mempool.Pool
	Validators *consensus.ValidatorSet
	ValidateTransaction func(core.Transaction) error
	AcceptBlock func(core.Block) error
	// AcceptCandidate validates and stages a candidate without mutating canonical state.
	AcceptCandidate func(core.Block) error
	HandleVote func(consensus.Vote) error
	HandleProposal func(consensus.Proposal) error
	// ProcessProposal and ProcessVote connect a local validator driver to the
	// authenticated transport. Returned local votes are broadcast by Service.
	ProcessProposal func(consensus.Proposal) (*consensus.Vote, error)
	ProcessVote func(consensus.Vote) (*consensus.Vote, consensus.Action, error)
	OnConsensusCommit func(consensus.Action) error
	ProcessTimeout func(consensus.TimeoutMessage) error
	ProcessTimeoutEvidence func(consensus.TimeoutEquivocationEvidence) error
	LoadTimeoutEvidence func() []consensus.TimeoutEquivocationEvidence
	LoadProposalEvidence func() []consensus.ProposalEquivocationEvidence
	ProcessProposalEvidence func(consensus.ProposalEquivocationEvidence) error
	LoadVoteEvidence func() []consensus.EquivocationEvidence
	ProcessVoteEvidence func(consensus.EquivocationEvidence) error
	LoadCommitCertificate func(height uint64, blockHash string) (consensus.CommitCertificate,error)
	ProcessCommitCertificate func(consensus.CommitCertificate) error
	// ValidatorSetForHeight returns the validator set that was active at a historical height.
	// It is used to verify delayed certificates and equivocation evidence after set changes.
	ValidatorSetForHeight func(height uint64) (*consensus.ValidatorSet,error)
	ProcessValidatorSetTransition func(*consensus.ValidatorSet, core.BlockHeader, consensus.CommitCertificate, consensus.ValidatorSetTransition) error
	// LoadValidatorTransitions returns committed transition records in ascending header-height order.
	LoadValidatorTransitions func(fromHeaderHeight uint64, limit int) ([]ValidatorSetTransitionRecord, error)
	// LoadValidatorSetState restores the application-persisted active set and last activation height.
	// The application must persist transitions in ProcessValidatorSetTransition before returning nil.
	LoadValidatorSetState func() (*consensus.ValidatorSet, uint64, error)
	// PersistValidatorTransitionAck durably records a peer acknowledgement before it is exposed.
	PersistValidatorTransitionAck func(peerID string, headerHeight uint64, fingerprint string) error
	// LoadValidatorTransitionAcks restores acknowledgements previously persisted by the application.
	LoadValidatorTransitionAcks func() ([]ValidatorTransitionAckRecord, error)
	BlocksFrom func(uint64, int) ([]core.Block, error)
	ApplySyncedBlock func(core.Block) error
	RequireCertifiedSync bool
	ApplyCertifiedBatch func([]CertifiedBlock) error
	// OnSyncBatchApplied runs after a validated batch has been durably applied.
	OnSyncBatchApplied func()
	// SyncAnchor returns the next expected height and its parent hash before a batch is applied.
	SyncAnchor func() (uint64, string, error)
	Ledger core.LedgerStore
	OnSyncConflict func(local, remote SyncStatus)
	SeenLimit int
}

type SyncStatus struct {
	Height uint64 `json:"height"`
	TipHash string `json:"tip_hash"`
	StateRoot string `json:"state_root"`
}

type CertifiedBlock struct {
	Block core.Block `json:"block"`
	Certificate consensus.CommitCertificate `json:"certificate"`
}

type certifiedBlockBatch struct {
	Blocks []CertifiedBlock `json:"blocks"`
}

// ValidatorSetTransitionRecord is the complete proof-carrying record needed to verify one activation.
type ValidatorSetTransitionRecord struct {
	Header core.BlockHeader `json:"header"`
	Certificate consensus.CommitCertificate `json:"certificate"`
	Transition consensus.ValidatorSetTransition `json:"transition"`
}

// ValidatorTransitionAckRecord is an application-persisted acknowledgement that can be
// restored after a service restart. The loader is trusted durable application storage.
type ValidatorTransitionAckRecord struct {
	PeerID string `json:"peer_id"`
	HeaderHeight uint64 `json:"header_height"`
	ValidatorSetFingerprint string `json:"validator_set_fingerprint"`
}

// validValidatorTransitionRecords accepts sparse but strictly increasing transition heights.
// A transition archive contains only set changes, not every committed block.
func validValidatorTransitionRecords(records []ValidatorSetTransitionRecord, fromHeaderHeight uint64) bool {
	if fromHeaderHeight == 0 { return false }
	previous := fromHeaderHeight - 1
	for _, record := range records {
		if record.Header.Height < fromHeaderHeight || record.Header.Height <= previous { return false }
		previous = record.Header.Height
	}
	return true
}

type validatorTransitionRequest struct {
	FromHeaderHeight uint64 `json:"from_header_height"`
	Limit int `json:"limit"`
}

type validatorTransitionBatch struct {
	Records []ValidatorSetTransitionRecord `json:"records"`
}

type validatorTransitionAck struct {
	HeaderHeight uint64 `json:"header_height"`
	ValidatorSetFingerprint string `json:"validator_set_fingerprint"`
}

type validatorSetTransitionMessage struct {
	Header core.BlockHeader `json:"header"`
	Certificate consensus.CommitCertificate `json:"certificate"`
	Transition consensus.ValidatorSetTransition `json:"transition"`
}

type Service struct {
	cfg ServiceConfig
	mu sync.Mutex
	validatorsMu sync.RWMutex
	transitionMu sync.Mutex
	activeValidators *consensus.ValidatorSet
	lastTransitionHeight uint64
	transitionAcks map[uint64]map[string]struct{}
	lastTransitionRequest time.Time
	lastSyncRequest time.Time
	seen map[string]struct{}
	order []string
}

func NewService(cfg ServiceConfig) (*Service, error) {
	if cfg.Node == nil { return nil, errors.New("p2p node is required") }
	if cfg.SeenLimit <= 0 { cfg.SeenLimit = defaultSeenLimit }
	activeValidators := cfg.Validators
	var lastTransitionHeight uint64
	if cfg.LoadValidatorSetState != nil {
		loaded, height, err := cfg.LoadValidatorSetState()
		if err != nil { return nil, fmt.Errorf("load validator set state: %w", err) }
		if loaded == nil { return nil, errors.New("loaded validator set is nil") }
		activeValidators, lastTransitionHeight = loaded, height
	}
	s := &Service{cfg:cfg, seen:make(map[string]struct{}), order:make([]string,0,cfg.SeenLimit), activeValidators:activeValidators, lastTransitionHeight:lastTransitionHeight, transitionAcks:make(map[uint64]map[string]struct{})}
	if cfg.LoadValidatorTransitionAcks != nil {
		records, err := cfg.LoadValidatorTransitionAcks()
		if err != nil { return nil, fmt.Errorf("load validator transition acknowledgements: %w", err) }
		for _, record := range records {
			if record.PeerID == "" || record.HeaderHeight == 0 || record.ValidatorSetFingerprint == "" {
				return nil, errors.New("loaded validator transition acknowledgement is invalid")
			}
			if s.transitionAcks[record.HeaderHeight] == nil { s.transitionAcks[record.HeaderHeight] = make(map[string]struct{}) }
			s.transitionAcks[record.HeaderHeight][record.PeerID] = struct{}{}
		}
	}
	// Replace the node's application handler before it is started or connected.
	cfg.Node.mu.Lock()
	if cfg.Node.listener != nil || len(cfg.Node.peers) != 0 {
		cfg.Node.mu.Unlock()
		return nil, errors.New("service must be attached before node starts or connects")
	}
	cfg.Node.handler = s.handle
	cfg.Node.mu.Unlock()
	return s,nil
}

// Bootstrap connects to configured seed addresses. At least one successful connection is
// required when addresses are supplied; individual failures are returned to the caller.
func (s *Service) Bootstrap(addresses []string) error {
	var failures []error
	connected := 0
	for _, address := range addresses {
		if address == "" { continue }
		if err := s.cfg.Node.Connect(address); err != nil { failures = append(failures, fmt.Errorf("%s: %w",address,err)); continue }
		connected++
	}
	if len(addresses)>0 && connected==0 { return errors.Join(failures...) }
	return errors.Join(failures...)
}

func (s *Service) validatorSet() *consensus.ValidatorSet { s.validatorsMu.RLock(); defer s.validatorsMu.RUnlock(); return s.activeValidators }

func (s *Service) validatorSetForHeight(height uint64) *consensus.ValidatorSet {
	if s.cfg.ValidatorSetForHeight != nil {
		set, err := s.cfg.ValidatorSetForHeight(height)
		if err != nil { return nil }
		return set
	}
	return s.validatorSet()
}

// ActiveValidatorSet returns the currently activated validator set.
func (s *Service) ActiveValidatorSet() *consensus.ValidatorSet { return s.validatorSet() }

// LastValidatorTransitionHeight reports the last successfully persisted activation height.
func (s *Service) LastValidatorTransitionHeight() uint64 {
	s.transitionMu.Lock()
	defer s.transitionMu.Unlock()
	return s.lastTransitionHeight
}

func (s *Service) remember(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _,ok:=s.seen[id];ok{return false}
	s.seen[id]=struct{}{}
	s.order=append(s.order,id)
	if len(s.order)>s.cfg.SeenLimit {
		oldest:=s.order[0]
		s.order=s.order[1:]
		delete(s.seen,oldest)
	}
	return true
}

func payloadID(kind string, raw json.RawMessage) string {
	// Include message kind so identical JSON for different message classes cannot collide.
	sum := sha256.Sum256(append(append([]byte(kind),0),raw...))
	return hex.EncodeToString(sum[:])
}

func (s *Service) handle(m Message) {
	if m.Type==MessageTransaction || m.Type==MessageBlock || m.Type==MessageCandidateBlock || m.Type==MessageProposal || m.Type==MessageVote || m.Type==MessageTimeout || m.Type==MessageTimeoutEvidence || m.Type==MessageProposalEvidence || m.Type==MessageVoteEvidence || m.Type==MessageCommitCertificate {
		id:=payloadID(m.Type,m.Payload)
		if !s.remember(id) { return }
	}
	switch m.Type {
	case MessageTransaction:
		var tx core.Transaction
		if json.Unmarshal(m.Payload,&tx)!=nil || tx.Verify()!=nil { return }
		if s.cfg.Pool!=nil { if s.cfg.Pool.Add(tx)!=nil { return } } else if s.cfg.ValidateTransaction!=nil && s.cfg.ValidateTransaction(tx)!=nil { return }
		_ = s.cfg.Node.Broadcast(m.Type,tx)
	case MessageCandidateBlock:
		var block core.Block
		if json.Unmarshal(m.Payload,&block)!=nil || !block.VerifyHash() || s.cfg.AcceptCandidate==nil { return }
		if s.cfg.AcceptCandidate(block)!=nil { return }
		_ = s.cfg.Node.Broadcast(m.Type,block)
	case MessageBlock:
		var block core.Block
		if json.Unmarshal(m.Payload,&block)!=nil || !block.VerifyHash() || s.cfg.AcceptBlock==nil { return }
		if s.cfg.AcceptBlock(block)!=nil { return }
		_ = s.cfg.Node.Broadcast(m.Type,block)
	case MessageProposal:
		var proposal consensus.Proposal
		if json.Unmarshal(m.Payload,&proposal)!=nil || proposal.Verify(s.validatorSet(),s.cfg.Node.chainID,proposal.Height)!=nil { return }
 		// The envelope's From is the immediate relay peer. The signed
		// consensus payload independently authenticates its original author.
		if s.cfg.ProcessProposal != nil {
			vote, err := s.cfg.ProcessProposal(proposal)
			if err != nil {
				if errors.Is(err, consensus.ErrEquivocation) && s.cfg.LoadProposalEvidence != nil {
					evidence := s.cfg.LoadProposalEvidence()
					if len(evidence) > 0 { go s.BroadcastProposalEvidence(evidence[len(evidence)-1]) }
				}
				return
			}
			go func() {
				_ = s.cfg.Node.Broadcast(m.Type, proposal)
				if vote != nil { _ = s.BroadcastVote(*vote) }
			}()
			return
		}
		if s.cfg.HandleProposal!=nil && s.cfg.HandleProposal(proposal)!=nil { return }
		_ = s.cfg.Node.Broadcast(m.Type,proposal)
	case MessageValidatorTransitionAck:
		var ack validatorTransitionAck
		if json.Unmarshal(m.Payload, &ack) != nil || ack.HeaderHeight == 0 { return }
		s.transitionMu.Lock()
		active := s.validatorSet()
		if active != nil && ack.HeaderHeight == s.lastTransitionHeight && ack.ValidatorSetFingerprint == active.Fingerprint() {
			if s.transitionAcks[ack.HeaderHeight] == nil { s.transitionAcks[ack.HeaderHeight] = make(map[string]struct{}) }
			if _, alreadyRecorded := s.transitionAcks[ack.HeaderHeight][m.From]; !alreadyRecorded {
				persisted := s.cfg.PersistValidatorTransitionAck == nil || s.cfg.PersistValidatorTransitionAck(m.From, ack.HeaderHeight, ack.ValidatorSetFingerprint) == nil
				if persisted { s.transitionAcks[ack.HeaderHeight][m.From] = struct{}{} }
			}
		}
		s.transitionMu.Unlock()
	case MessageValidatorTransitionRequest:
		var request validatorTransitionRequest
		if json.Unmarshal(m.Payload, &request) != nil || request.FromHeaderHeight == 0 || request.Limit <= 0 || request.Limit > maxValidatorTransitionBatch || s.cfg.LoadValidatorTransitions == nil { return }
		records, err := s.cfg.LoadValidatorTransitions(request.FromHeaderHeight, request.Limit)
		if err != nil || len(records) == 0 || len(records) > request.Limit || !validValidatorTransitionRecords(records, request.FromHeaderHeight) { return }
		_ = s.cfg.Node.SendToPeer(m.From, MessageValidatorTransitionBatch, validatorTransitionBatch{Records: records})
	case MessageValidatorTransitionBatch:
		var batch validatorTransitionBatch
		if json.Unmarshal(m.Payload, &batch) != nil || len(batch.Records) == 0 || len(batch.Records) > maxValidatorTransitionBatch || s.cfg.ProcessValidatorSetTransition == nil { return }
		s.transitionMu.Lock()
		current := s.validatorSet()
		height := s.lastTransitionHeight
		if current == nil || !validValidatorTransitionRecords(batch.Records, height+1) { s.transitionMu.Unlock(); return }
		for _, record := range batch.Records {
			if record.Header.Height <= height { break }
			next, err := record.Transition.Verify(record.Header, record.Certificate, s.cfg.Node.chainID, current)
			if err != nil { break }
			if err = s.cfg.ProcessValidatorSetTransition(next, record.Header, record.Certificate, record.Transition); err != nil { break }
			current = next
			height = record.Header.Height
			s.validatorsMu.Lock(); s.activeValidators = current; s.validatorsMu.Unlock()
			s.lastTransitionHeight = height
		}
		ack := validatorTransitionAck{HeaderHeight: height, ValidatorSetFingerprint: current.Fingerprint()}
		s.transitionMu.Unlock()
		_ = s.cfg.Node.SendToPeer(m.From, MessageValidatorTransitionAck, ack)
		// A certified block batch may have been rejected while its historical
		// validator set was missing. Retry sync only after applying the proofs.
		go func(){ _ = s.SyncWithPeers() }()
	case MessageValidatorSetTransition:
		var message validatorSetTransitionMessage
		if json.Unmarshal(m.Payload,&message)!=nil || s.cfg.ProcessValidatorSetTransition==nil { return }
		s.transitionMu.Lock()
		current:=s.validatorSet()
		if current==nil || message.Header.Height<=s.lastTransitionHeight { s.transitionMu.Unlock(); return }
		next,err:=message.Transition.Verify(message.Header,message.Certificate,s.cfg.Node.chainID,current)
		if err!=nil { s.transitionMu.Unlock(); return }
		if err=s.cfg.ProcessValidatorSetTransition(next,message.Header,message.Certificate,message.Transition);err!=nil { s.transitionMu.Unlock(); return }
		s.validatorsMu.Lock(); s.activeValidators=next; s.validatorsMu.Unlock()
		s.lastTransitionHeight=message.Header.Height
		ack := validatorTransitionAck{HeaderHeight: message.Header.Height, ValidatorSetFingerprint: next.Fingerprint()}
		s.transitionMu.Unlock()
		_ = s.cfg.Node.SendToPeer(m.From, MessageValidatorTransitionAck, ack)
		go func(){ _ = s.cfg.Node.Broadcast(m.Type,message) }()
	case MessageVoteEvidence:
		var evidence consensus.EquivocationEvidence
		if json.Unmarshal(m.Payload, &evidence) != nil || evidence.Verify(s.validatorSetForHeight(evidence.First.Height), s.cfg.Node.chainID, evidence.First.Height) != nil { return }
		if s.cfg.ProcessVoteEvidence != nil && s.cfg.ProcessVoteEvidence(evidence) != nil { return }
		go func() { _ = s.cfg.Node.Broadcast(MessageVoteEvidence, evidence) }()
	case MessageCommitCertificate:
		var certificate consensus.CommitCertificate
		if json.Unmarshal(m.Payload, &certificate) != nil { return }
		set := s.validatorSetForHeight(certificate.Height)
		if set == nil || certificate.Verify(set) != nil || certificate.ChainID != s.cfg.Node.chainID { return }
		if s.cfg.ProcessCommitCertificate != nil && s.cfg.ProcessCommitCertificate(certificate) != nil { return }
		go func() { _ = s.cfg.Node.Broadcast(MessageCommitCertificate, certificate) }()
	case MessageProposalEvidence:
		var evidence consensus.ProposalEquivocationEvidence
		if json.Unmarshal(m.Payload, &evidence) != nil || evidence.Verify(s.validatorSetForHeight(evidence.First.Height), s.cfg.Node.chainID, evidence.First.Height) != nil { return }
		if s.cfg.ProcessProposalEvidence != nil && s.cfg.ProcessProposalEvidence(evidence) != nil { return }
		go func() { _ = s.cfg.Node.Broadcast(MessageProposalEvidence, evidence) }()
	case MessageTimeoutEvidence:
		var evidence consensus.TimeoutEquivocationEvidence
		if json.Unmarshal(m.Payload, &evidence) != nil ||
			evidence.Verify(s.validatorSetForHeight(evidence.First.Height), s.cfg.Node.chainID, evidence.First.Height) != nil { return }
		// Evidence is independently verifiable; the reporter need not be the
		// accused validator. Relay valid evidence asynchronously and hand it
		// to the application for durable archival or governance processing.
		go func() { _ = s.cfg.Node.Broadcast(m.Type, evidence) }()
		if s.cfg.ProcessTimeoutEvidence != nil { _ = s.cfg.ProcessTimeoutEvidence(evidence) }
	case MessageTimeout:
		var timeout consensus.TimeoutMessage
		if json.Unmarshal(m.Payload, &timeout) != nil || timeout.Verify(s.validatorSet(), s.cfg.Node.chainID, timeout.Height) != nil { return }
 		// The envelope's From is the immediate relay peer. The signed
		// consensus payload independently authenticates its original author.
		// Process and relay outside the peer's read loop. Concurrent full-mesh
		// socket fan-out and durable fsyncs must not prevent this connection from
		// reading the other validators' timeout messages.
		go func() {
			if s.cfg.ProcessTimeout != nil {
				if processErr := s.cfg.ProcessTimeout(timeout); errors.Is(processErr, consensus.ErrEquivocation) && s.cfg.LoadTimeoutEvidence != nil {
					evidence := s.cfg.LoadTimeoutEvidence()
					if len(evidence) > 0 { _ = s.BroadcastTimeoutEvidence(evidence[len(evidence)-1]) }
				}
			}
			_ = s.cfg.Node.Broadcast(m.Type, timeout)
		}()
	case MessageVote:
		var vote consensus.Vote
		if json.Unmarshal(m.Payload,&vote)!=nil || vote.Verify(s.validatorSet())!=nil { return }
 		// The envelope's From is the immediate relay peer. The signed
		// consensus payload independently authenticates its original author.
		if s.cfg.ProcessVote != nil {
			out, action, err := s.cfg.ProcessVote(vote)
			if err != nil && !errors.Is(err, consensus.ErrEquivocation) && !errors.Is(err, consensus.ErrDuplicateVote) && !errors.Is(err, consensus.ErrAlreadyCommitted) { return }
			if errors.Is(err, consensus.ErrEquivocation) && s.cfg.LoadVoteEvidence != nil {
				evidence := s.cfg.LoadVoteEvidence()
				if len(evidence) > 0 { go s.BroadcastVoteEvidence(evidence[len(evidence)-1]) }
			}
			if action.Kind == consensus.ActionCommit {
				if s.cfg.OnConsensusCommit != nil { _ = s.cfg.OnConsensusCommit(action) }
				if s.cfg.LoadCommitCertificate != nil {
					if certificate, certErr := s.cfg.LoadCommitCertificate(action.Height, action.BlockHash); certErr == nil {
						go func() { _ = s.BroadcastCommitCertificate(certificate) }()
					}
				}
			}
			// Preserve received-vote then generated-vote relay order, without
			// blocking the socket reader while peers fan out their own votes.
			go func() {
				_ = s.cfg.Node.Broadcast(m.Type, vote)
				if out != nil { _ = s.BroadcastVote(*out) }
			}()
			return
		}
		if s.cfg.HandleVote!=nil && s.cfg.HandleVote(vote)!=nil { return }
		_ = s.cfg.Node.Broadcast(m.Type,vote)
	case MessageSyncStatusRequest:
		status,err:=s.localSyncStatus()
		if err==nil { _ = s.cfg.Node.SendToPeer(m.From,MessageSyncStatus,status) }
	case MessageSyncStatus:
		var remote SyncStatus
		if json.Unmarshal(m.Payload,&remote)!=nil || remote.TipHash=="" || remote.StateRoot=="" { return }
		local,err:=s.localSyncStatus()
		if err!=nil { return }
		if remote.Height==local.Height && (remote.TipHash!=local.TipHash || remote.StateRoot!=local.StateRoot) {
			if s.cfg.OnSyncConflict!=nil { s.cfg.OnSyncConflict(local,remote) }
			return
		}
		if remote.Height>local.Height {
			_ = s.cfg.Node.SendToPeer(m.From,MessageBlockRequest,struct { FromHeight uint64 }{local.Height+1})
		}
	case MessageBlockRequest:
		var request struct { FromHeight uint64 }
		if json.Unmarshal(m.Payload,&request)!=nil || request.FromHeight==0 { return }
		var blocks []core.Block
		var err error
		if s.cfg.Ledger!=nil {
			height:=s.cfg.Ledger.Height()
			if request.FromHeight<=height {
				to:=request.FromHeight+maxSyncBatch-1
				if to>height { to=height }
				blocks,err=s.cfg.Ledger.BlocksRange(request.FromHeight,to)
			}
		} else if s.cfg.BlocksFrom!=nil {
			blocks,err=s.cfg.BlocksFrom(request.FromHeight,maxSyncBatch)
		} else { return }
		if err!=nil || len(blocks)>maxSyncBatch { return }
		if s.cfg.RequireCertifiedSync || s.cfg.ApplyCertifiedBatch != nil {
			if s.cfg.LoadCommitCertificate == nil { return }
			batch := certifiedBlockBatch{Blocks:make([]CertifiedBlock,0,len(blocks))}
			for _, block := range blocks {
				certificate, certErr := s.cfg.LoadCommitCertificate(block.Height, block.Hash)
				if certErr != nil || certificate.Height != block.Height || certificate.BlockHash != block.Hash { return }
				batch.Blocks = append(batch.Blocks, CertifiedBlock{Block:block, Certificate:certificate})
			}
			_ = s.cfg.Node.SendToPeer(m.From,MessageBlockBatch,batch)
			return
		}
		_ = s.cfg.Node.SendToPeer(m.From,MessageBlockBatch,blocks)
	case MessageBlockBatch:
		anchor:=s.cfg.SyncAnchor
		if s.cfg.Ledger!=nil && anchor==nil { anchor=func()(uint64,string,error){h:=s.cfg.Ledger.Height();tip,e:=s.cfg.Ledger.BlockByHeight(h);return h+1,tip.Hash,e} }
		if anchor==nil { return }
		expectedHeight, parentHash, err := anchor()
		if err!=nil || expectedHeight==0 || parentHash=="" { return }
		var certified certifiedBlockBatch
		if json.Unmarshal(m.Payload,&certified)==nil && len(certified.Blocks)>0 {
			if len(certified.Blocks)>maxSyncBatch || s.cfg.ValidatorSetForHeight==nil || s.cfg.ApplyCertifiedBatch==nil { return }
			for _, item := range certified.Blocks {
				block, certificate := item.Block, item.Certificate
				if block.Height!=expectedHeight || block.PreviousHash!=parentHash || !block.VerifyHash() || certificate.Height!=block.Height || certificate.BlockHash!=block.Hash || certificate.ChainID!=s.cfg.Node.chainID { return }
				set, setErr := s.cfg.ValidatorSetForHeight(block.Height)
				if setErr!=nil || set==nil || certificate.Verify(set)!=nil { return }
				expectedHeight++; parentHash=block.Hash
			}
			if s.cfg.ApplyCertifiedBatch(certified.Blocks)!=nil { return }
			if s.cfg.OnSyncBatchApplied!=nil { s.cfg.OnSyncBatchApplied() }
			if len(certified.Blocks)==maxSyncBatch { _ = s.cfg.Node.SendToPeer(m.From,MessageBlockRequest,struct { FromHeight uint64 }{expectedHeight}) } else { _ = s.cfg.Node.SendToPeer(m.From,MessageSyncStatusRequest,struct{}{}) }
			return
		}
		if s.cfg.RequireCertifiedSync { return }
		var blocks []core.Block
		apply:=s.cfg.ApplySyncedBlock
		applyBatch:=func(batch []core.Block)error{for _,b:=range batch{if err:=apply(b);err!=nil{return err}};return nil}
		if s.cfg.Ledger!=nil { applyBatch=s.cfg.Ledger.ApplyBlocks }
		if json.Unmarshal(m.Payload,&blocks)!=nil || len(blocks)==0 || len(blocks)>maxSyncBatch || (apply==nil && s.cfg.Ledger==nil) { return }
		for _,block:=range blocks { if block.Height!=expectedHeight || block.PreviousHash!=parentHash || !block.VerifyHash() { return }; expectedHeight++; parentHash=block.Hash }
		if applyBatch(blocks)!=nil { return }
		if s.cfg.OnSyncBatchApplied!=nil { s.cfg.OnSyncBatchApplied() }
		if len(blocks)==maxSyncBatch { _ = s.cfg.Node.SendToPeer(m.From,MessageBlockRequest,struct { FromHeight uint64 }{expectedHeight}) } else { _ = s.cfg.Node.SendToPeer(m.From,MessageSyncStatusRequest,struct{}{}) }
	}
}

// RequestBlocks asks connected peers for blocks starting at the given height.
// Requests are broadcast, but each response is addressed only to the requesting peer.
func (s *Service) RequestBlocks(fromHeight uint64) error {
	return s.cfg.Node.Broadcast(MessageBlockRequest,struct { FromHeight uint64 }{FromHeight:fromHeight})
}

func (s *Service) BroadcastTransaction(tx core.Transaction) error {
	if err:=tx.Verify();err!=nil{return err}
	if s.cfg.Pool!=nil { if err:=s.cfg.Pool.Add(tx);err!=nil{return err} } else if s.cfg.ValidateTransaction!=nil { if err:=s.cfg.ValidateTransaction(tx);err!=nil{return err} }
	id:=payloadID(MessageTransaction,mustJSON(tx))
	if !s.remember(id){return ErrDuplicateMessage}
	return s.cfg.Node.BroadcastTransaction(tx)
}

func (s *Service) BroadcastCandidateBlock(block core.Block) error {
	if !block.VerifyHash() { return core.ErrInvalidBlock }
	if len(mustJSON(block)) > maxFrameBytes-(64<<10) { return ErrInvalidPayload }
	id:=payloadID(MessageCandidateBlock,mustJSON(block))
	if !s.remember(id) { return ErrDuplicateMessage }
	return s.cfg.Node.Broadcast(MessageCandidateBlock,block)
}

func (s *Service) BroadcastBlock(block core.Block) error {
	if !block.VerifyHash(){return core.ErrInvalidBlock}
	id:=payloadID(MessageBlock,mustJSON(block))
	if !s.remember(id){return ErrDuplicateMessage}
	return s.cfg.Node.BroadcastBlock(block)
}

func (s *Service) BroadcastProposal(proposal consensus.Proposal) error {
	if err:=proposal.Verify(s.validatorSet(),s.cfg.Node.chainID,proposal.Height);err!=nil{return err}
	if hex.EncodeToString(proposal.ProposerPublicKey)!=s.cfg.Node.ID(){return consensus.ErrInvalidProposal}
	id:=payloadID(MessageProposal,mustJSON(proposal))
	if !s.remember(id){return ErrDuplicateMessage}
	return s.cfg.Node.BroadcastProposal(proposal)
}

func (s *Service) BroadcastVote(vote consensus.Vote) error {
	if err:=vote.Verify(s.validatorSet());err!=nil{return err}
	if hex.EncodeToString(vote.ValidatorPublicKey)!=s.cfg.Node.ID(){return consensus.ErrUnknownValidator}
	id:=payloadID(MessageVote,mustJSON(vote))
	if !s.remember(id){return ErrDuplicateMessage}
	return s.cfg.Node.BroadcastVote(vote)
}

func mustJSON(value any) json.RawMessage {
	raw,err:=json.Marshal(value)
	if err!=nil{return nil}
	return raw
}


// RunPeerMaintenance periodically heartbeats peers, removes unresponsive connections,
// and reconnects configured bootstrap seeds. Run it in a goroutine; cancel ctx to stop.
func (s *Service) RunPeerMaintenance(ctx context.Context, seeds []string, interval, idleTimeout time.Duration) error {
	if interval <= 0 || idleTimeout <= interval {
		return errors.New("idle timeout must be greater than a positive maintenance interval")
	}
	const maxSeedBackoff = 30 * time.Second
	type seedRetry struct {
		nextAttempt time.Time
		backoff time.Duration
	}
	retries := make(map[string]seedRetry, len(seeds))
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		_ = s.cfg.Node.PingPeers()
		s.cfg.Node.PruneIdlePeers(idleTimeout)
		now := time.Now()
		for _, seed := range seeds {
			if seed == "" || s.cfg.Node.HasPeerAddress(seed) {
				delete(retries, seed)
				continue
			}
			retry := retries[seed]
			if !retry.nextAttempt.IsZero() && now.Before(retry.nextAttempt) {
				continue
			}
			if err := s.cfg.Node.Connect(seed); err == nil || errors.Is(err, ErrPeerExists) {
				delete(retries, seed)
				continue
			}
			if retry.backoff <= 0 {
				retry.backoff = interval
			} else {
				retry.backoff *= 2
			}
			if retry.backoff > maxSeedBackoff {
				retry.backoff = maxSeedBackoff
			}
			retry.nextAttempt = now.Add(retry.backoff)
			retries[seed] = retry
		}
		// Periodically ask connected peers for any missing committed transitions.
		_ = s.RetryValidatorTransitionCatchUp()
		_ = s.RetrySyncCatchUp()
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}


// localSyncStatus returns a validated local tip summary. A ledger is preferred;
// callbacks allow embedding applications to provide an equivalent source.
func (s *Service) localSyncStatus() (SyncStatus,error) {
	if s.cfg.Ledger!=nil {
		height:=s.cfg.Ledger.Height()
		tip,err:=s.cfg.Ledger.BlockByHeight(height)
		if err!=nil{return SyncStatus{},err}
		return SyncStatus{Height:height,TipHash:tip.Hash,StateRoot:s.cfg.Ledger.StateRoot()},nil
	}
	return SyncStatus{},ErrInvalidPayload
}

// RetrySyncCatchUp periodically asks connected peers for their committed tip.
// The local Bolt height is the durable resume cursor: a restarted node requests
// from height+1 after each atomically committed batch, so no volatile cursor can
// skip blocks or duplicate canonical application.
func (s *Service) RetrySyncCatchUp() error {
	if s.cfg.Ledger==nil || s.cfg.Node.PeerCount()==0 { return nil }
	s.mu.Lock()
	if !s.lastSyncRequest.IsZero() && time.Since(s.lastSyncRequest)<10*time.Second {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	if err:=s.SyncWithPeers();err!=nil{return err}
	s.mu.Lock()
	s.lastSyncRequest=time.Now()
	s.mu.Unlock()
	return nil
}

// SyncWithPeers requests authenticated chain summaries from connected peers.
// A higher peer can then serve bounded, individually addressed block batches.
func (s *Service) SyncWithPeers() error {
	if s.cfg.Ledger==nil { return errors.New("state synchronization requires a persistent ledger") }
	return s.cfg.Node.Broadcast(MessageSyncStatusRequest,struct{}{})
}


// BroadcastTimeout relays a signed timeout from the local validator identity.
func (s *Service) BroadcastTimeout(timeout consensus.TimeoutMessage) error {
	if err := timeout.Verify(s.validatorSet(), s.cfg.Node.chainID, timeout.Height); err != nil { return err }
	if hex.EncodeToString(timeout.ValidatorPublicKey) != s.cfg.Node.ID() { return consensus.ErrUnknownValidator }
	id := payloadID(MessageTimeout, mustJSON(timeout))
	if !s.remember(id) { return ErrDuplicateMessage }
	return s.cfg.Node.Broadcast(MessageTimeout, timeout)
}

 
// BroadcastTimeoutEvidence relays cryptographically verifiable timeout
// equivocation evidence. Any authenticated peer may report evidence.

func (s *Service) BroadcastVoteEvidence(evidence consensus.EquivocationEvidence) error {
	if evidence.Verify(s.validatorSetForHeight(evidence.First.Height), s.cfg.Node.chainID, evidence.First.Height) != nil { return ErrInvalidPayload }
	return s.cfg.Node.Broadcast(MessageVoteEvidence, evidence)
}

func (s *Service) BroadcastCommitCertificate(certificate consensus.CommitCertificate) error {
	set := s.validatorSetForHeight(certificate.Height)
	if set == nil || certificate.ChainID != s.cfg.Node.chainID || certificate.Verify(set) != nil { return ErrInvalidPayload }
	return s.cfg.Node.Broadcast(MessageCommitCertificate, certificate)
}

func (s *Service) BroadcastProposalEvidence(evidence consensus.ProposalEquivocationEvidence) error {
	if evidence.Verify(s.validatorSetForHeight(evidence.First.Height), s.cfg.Node.chainID, evidence.First.Height) != nil { return ErrInvalidPayload }
	return s.cfg.Node.Broadcast(MessageProposalEvidence, evidence)
}

func (s *Service) BroadcastTimeoutEvidence(evidence consensus.TimeoutEquivocationEvidence) error {
	if err := evidence.Verify(s.validatorSetForHeight(evidence.First.Height), s.cfg.Node.chainID, evidence.First.Height); err != nil { return err }
	id := payloadID(MessageTimeoutEvidence, mustJSON(evidence))
	if !s.remember(id) { return ErrDuplicateMessage }
	return s.cfg.Node.Broadcast(MessageTimeoutEvidence, evidence)
}

// TransitionAcknowledgementCount returns the number of authenticated peers that acknowledged the active set at a transition height.
func (s *Service) TransitionAcknowledgementCount(headerHeight uint64) int {
	s.transitionMu.Lock()
	defer s.transitionMu.Unlock()
	return len(s.transitionAcks[headerHeight])
}

// SendValidatorTransitionHistory retries a bounded portion of the application archive to one authenticated peer.
func (s *Service) SendValidatorTransitionHistory(peerID string, fromHeaderHeight uint64, limit int) error {
	if peerID == "" || fromHeaderHeight == 0 || limit <= 0 || limit > maxValidatorTransitionBatch { return ErrInvalidPayload }
	if s.cfg.LoadValidatorTransitions == nil { return errors.New("validator transition archive is unavailable") }
	records, err := s.cfg.LoadValidatorTransitions(fromHeaderHeight, limit)
	if err != nil { return err }
	if len(records) == 0 || len(records) > limit || !validValidatorTransitionRecords(records, fromHeaderHeight) { return ErrInvalidPayload }
	return s.cfg.Node.SendToPeer(peerID, MessageValidatorTransitionBatch, validatorTransitionBatch{Records: records})
}

// RetryValidatorTransitionCatchUp rate-limits history discovery to one request per maintenance interval.
func (s *Service) RetryValidatorTransitionCatchUp() error {
	// Do not consume the retry window when there is nobody to ask. Broadcast
	// currently treats an empty peer set as a successful no-op, so checking
	// the authenticated peer count first is essential for prompt recovery
	// after a partition or a delayed seed connection.
	if s.cfg.Node.PeerCount() == 0 {
		return nil
	}

	s.transitionMu.Lock()
	if !s.lastTransitionRequest.IsZero() && time.Since(s.lastTransitionRequest) < 10*time.Second {
		s.transitionMu.Unlock()
		return nil
	}
	s.transitionMu.Unlock()

	if err := s.RequestValidatorTransitionHistoryFromPeers(); err != nil {
		return err
	}

	// Start the cooldown only after a request was actually sent successfully.
	s.transitionMu.Lock()
	s.lastTransitionRequest = time.Now()
	s.transitionMu.Unlock()
	return nil
}

// RequestValidatorTransitionHistory asks one authenticated peer for missing committed transitions.
// The application persists each accepted record through ProcessValidatorSetTransition.
func (s *Service) RequestValidatorTransitionHistory(peerID string) error {
	if peerID == "" { return ErrInvalidPayload }
	s.transitionMu.Lock()
	from := s.lastTransitionHeight + 1
	s.transitionMu.Unlock()
	if from == 0 { return ErrInvalidPayload }
	return s.cfg.Node.SendToPeer(peerID, MessageValidatorTransitionRequest, validatorTransitionRequest{FromHeaderHeight: from, Limit: maxValidatorTransitionBatch})
}

// BroadcastValidatorTransitionHistory requests that all connected peers serve missing
// transition records to this node. Each response remains directly addressed.
func (s *Service) RequestValidatorTransitionHistoryFromPeers() error {
	s.transitionMu.Lock()
	from := s.lastTransitionHeight + 1
	s.transitionMu.Unlock()
	if from == 0 { return ErrInvalidPayload }
	return s.cfg.Node.Broadcast(MessageValidatorTransitionRequest, validatorTransitionRequest{FromHeaderHeight: from, Limit: maxValidatorTransitionBatch})
}

// BroadcastValidatorSetTransition announces a committed validator-set change.
// The receiving application callback must reconcile its canonical ledger and
// durable validator driver before the service activates the new set.
func (s *Service) BroadcastValidatorSetTransition(header core.BlockHeader,certificate consensus.CommitCertificate,transition consensus.ValidatorSetTransition) error {
	s.transitionMu.Lock()
	defer s.transitionMu.Unlock()
	if header.Height<=s.lastTransitionHeight{return ErrInvalidPayload}
	current:=s.validatorSet()
	next,err:=transition.Verify(header,certificate,s.cfg.Node.chainID,current)
	if err!=nil{return err}
	if s.cfg.ProcessValidatorSetTransition==nil{return errors.New("validator transition activation callback is required")}
	message:=validatorSetTransitionMessage{Header:header,Certificate:certificate,Transition:transition}
	id:=payloadID(MessageValidatorSetTransition,mustJSON(message))
	if err=s.cfg.ProcessValidatorSetTransition(next,header,certificate,transition);err!=nil{return err}
	s.validatorsMu.Lock();s.activeValidators=next;s.validatorsMu.Unlock()
	s.lastTransitionHeight=header.Height
	if !s.remember(id){return ErrDuplicateMessage}
	return s.cfg.Node.Broadcast(MessageValidatorSetTransition,message)
}
