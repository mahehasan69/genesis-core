package p2p

import (
	"errors"
	"encoding/hex"
	"crypto/ed25519"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/mempool"
)

// ValidatorServiceConfig wires a durable validator driver to authenticated P2P.
// Application callbacks remain responsible for applying committed blocks and
// archiving verified finality certificates.
type ValidatorServiceConfig struct {
	Node *Node
	Pool *mempool.Pool
	Driver *consensus.Driver
	Validators *consensus.ValidatorSet
	AcceptCandidate func(core.Block) error
	OnConsensusCommit func(consensus.Action) error
	ProcessCommitCertificate func(consensus.CommitCertificate) error
	ProcessVoteEvidence func(consensus.EquivocationEvidence) error
	ProcessProposalEvidence func(consensus.ProposalEquivocationEvidence) error
	ProcessTimeoutEvidence func(consensus.TimeoutEquivocationEvidence) error
	ValidatorSetForHeight func(uint64) (*consensus.ValidatorSet,error)
	ProcessValidatorSetTransition func(*consensus.ValidatorSet, core.BlockHeader, consensus.CommitCertificate, consensus.ValidatorSetTransition) error
	LoadValidatorTransitions func(fromHeaderHeight uint64, limit int) ([]ValidatorSetTransitionRecord,error)
	LoadValidatorSetState func() (*consensus.ValidatorSet,uint64,error)
	PersistValidatorTransitionAck func(peerID string, headerHeight uint64, fingerprint string) error
	LoadCommitCertificate func(height uint64, blockHash string) (consensus.CommitCertificate,error)
	Ledger core.LedgerStore
	RequireCertifiedSync bool
	ApplyCertifiedBatch func([]CertifiedBlock) error
	SyncAnchor func() (uint64,string,error)
}

// NewValidatorService installs the standard proposal, vote, timeout, evidence,
// and commit-certificate handlers for a durable consensus driver.
func NewValidatorService(cfg ValidatorServiceConfig) (*Service,error) {
	if cfg.Node==nil || cfg.Driver==nil || cfg.Validators==nil { return nil,errors.New("node, durable validator driver and validator set are required") }
	publicKey:=cfg.Driver.PublicKey()
	if len(publicKey)!=ed25519.PublicKeySize || hex.EncodeToString(publicKey)!=cfg.Node.ID() { return nil,errors.New("transport node key must match the consensus validator key") }
	if _,ok:=cfg.Validators.Validator(publicKey);!ok { return nil,errors.New("driver key is not in the configured validator set") }
	return NewService(ServiceConfig{
		Node:cfg.Node,
		Pool:cfg.Pool,
		Validators:cfg.Validators,
		AcceptCandidate:cfg.AcceptCandidate,
		ProcessProposal:func(proposal consensus.Proposal)(*consensus.Vote,error){
			vote,err:=cfg.Driver.HandleProposal(proposal)
			if err!=nil{return nil,err}
			return &vote,nil
		},
		ProcessVote:cfg.Driver.HandleVote,
		ProcessTimeout:func(message consensus.TimeoutMessage)error{
			_,_,err:=cfg.Driver.HandleTimeout(message)
			return err
		},
		OnConsensusCommit:cfg.OnConsensusCommit,
		LoadVoteEvidence:cfg.Driver.VoteEvidence,
		LoadProposalEvidence:cfg.Driver.ProposalEvidence,
		LoadTimeoutEvidence:cfg.Driver.TimeoutEvidence,
		LoadCommitCertificate:func(height uint64,blockHash string)(consensus.CommitCertificate,error){
			if cfg.LoadCommitCertificate!=nil{return cfg.LoadCommitCertificate(height,blockHash)}
			certificate,err:=cfg.Driver.CommitCertificate()
			if err!=nil{return consensus.CommitCertificate{},err}
			if certificate.Height!=height || certificate.BlockHash!=blockHash { return consensus.CommitCertificate{},consensus.ErrInvalidCommitCertificate }
			return certificate,nil
		},
		ProcessCommitCertificate:func(certificate consensus.CommitCertificate) error {
			if cfg.ProcessCommitCertificate!=nil{return cfg.ProcessCommitCertificate(certificate)}
			return cfg.Driver.AcceptCommitCertificate(certificate)
		},
		ProcessVoteEvidence:cfg.ProcessVoteEvidence,
		ProcessProposalEvidence:cfg.ProcessProposalEvidence,
		ProcessTimeoutEvidence:cfg.ProcessTimeoutEvidence,
		ValidatorSetForHeight:cfg.ValidatorSetForHeight,
		ProcessValidatorSetTransition:cfg.ProcessValidatorSetTransition,
		LoadValidatorTransitions:cfg.LoadValidatorTransitions,
		LoadValidatorSetState:cfg.LoadValidatorSetState,
		PersistValidatorTransitionAck:cfg.PersistValidatorTransitionAck,
		Ledger:cfg.Ledger,
		RequireCertifiedSync:cfg.RequireCertifiedSync,
		ApplyCertifiedBatch:cfg.ApplyCertifiedBatch,
		SyncAnchor:cfg.SyncAnchor,
	})
}
