package p2p

import (
	"errors"

	"github.com/mahehasan69/genesis-core/consensus"
)

// ValidatorServiceConfig wires a durable validator driver to authenticated P2P.
// Application callbacks remain responsible for applying committed blocks and
// archiving verified finality certificates.
type ValidatorServiceConfig struct {
	Node *Node
	Driver *consensus.Driver
	Validators *consensus.ValidatorSet
	OnConsensusCommit func(consensus.Action) error
	ProcessCommitCertificate func(consensus.CommitCertificate) error
	ProcessVoteEvidence func(consensus.EquivocationEvidence) error
	ProcessProposalEvidence func(consensus.ProposalEquivocationEvidence) error
	ProcessTimeoutEvidence func(consensus.TimeoutEquivocationEvidence) error
	ValidatorSetForHeight func(uint64) (*consensus.ValidatorSet,error)
}

// NewValidatorService installs the standard proposal, vote, timeout, evidence,
// and commit-certificate handlers for a durable consensus driver.
func NewValidatorService(cfg ValidatorServiceConfig) (*Service,error) {
	if cfg.Node==nil || cfg.Driver==nil || cfg.Validators==nil { return nil,errors.New("node, durable validator driver and validator set are required") }
	return NewService(ServiceConfig{
		Node:cfg.Node,
		Validators:cfg.Validators,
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
			certificate,err:=cfg.Driver.CommitCertificate()
			if err!=nil{return consensus.CommitCertificate{},err}
			if certificate.Height!=height || certificate.BlockHash!=blockHash { return consensus.CommitCertificate{},consensus.ErrInvalidCommitCertificate }
			return certificate,nil
		},
		ProcessCommitCertificate:cfg.ProcessCommitCertificate,
		ProcessVoteEvidence:cfg.ProcessVoteEvidence,
		ProcessProposalEvidence:cfg.ProcessProposalEvidence,
		ProcessTimeoutEvidence:cfg.ProcessTimeoutEvidence,
		ValidatorSetForHeight:cfg.ValidatorSetForHeight,
	})
}
