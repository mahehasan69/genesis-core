package p2p

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
)

func TestNewValidatorServiceWiresDurableConsensusAndFinality(t *testing.T) {
	const chainID="validator-service-adapter"
	keys:=make([]ed25519.PrivateKey,4);validators:=make([]consensus.Validator,4)
	for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	proposer:=set.Proposer(1,0)
	var proposerKey ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerKey=key;break}}
	if proposerKey==nil{t.Fatal("proposer key not found")}
	receiverIndex:=-1
	for i,key:=range keys{if string(key.Public().(ed25519.PublicKey))!=string(proposer.PublicKey){receiverIndex=i;break}}
	if receiverIndex<0{t.Fatal("receiver validator not found")}
	dir:=t.TempDir()
	driver,err:=consensus.OpenDriver(consensus.DriverConfig{
		ChainID:chainID,Height:1,ValidatorSet:set,PrivateKey:keys[receiverIndex],
		EnginePath:filepath.Join(dir,"engine.json"),SignerJournalPath:filepath.Join(dir,"signer.jsonl"),
		ValidateBlock:func(string)error{return nil},
	})
	if err!=nil{t.Fatal(err)}
	defer driver.Close()
	node,err:=NewNode(chainID,keys[receiverIndex],nil);if err!=nil{t.Fatal(err)}
	defer node.Close()
	var commitCallbacks,certificateCallbacks int
	service,err:=NewValidatorService(ValidatorServiceConfig{
		Node:node,Driver:driver,Validators:set,
		OnConsensusCommit:func(consensus.Action)error{commitCallbacks++;return nil},
		ProcessCommitCertificate:func(c consensus.CommitCertificate)error{certificateCallbacks++;return c.Verify(set)},
		ProcessVoteEvidence:func(consensus.EquivocationEvidence)error{return nil},
		ProcessProposalEvidence:func(consensus.ProposalEquivocationEvidence)error{return nil},
		ProcessTimeoutEvidence:func(consensus.TimeoutEquivocationEvidence)error{return nil},
	})
	if err!=nil{t.Fatal(err)}
	proposal:=consensus.Proposal{ChainID:chainID,Height:1,Round:0,BlockHash:strings.Repeat("a",64),ValidRound:-1}
	if err:=consensus.SignProposal(&proposal,proposerKey);err!=nil{t.Fatal(err)}
	localVote,err:=service.cfg.ProcessProposal(proposal);if err!=nil{t.Fatal(err)}
	if localVote==nil || localVote.Verify(set)!=nil{t.Fatal("adapter did not produce a valid local prevote")}
	remoteKeys:=make([]ed25519.PrivateKey,0,2)
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))!=string(proposer.PublicKey)&&string(key.Public().(ed25519.PublicKey))!=string(keys[receiverIndex].Public().(ed25519.PublicKey)){remoteKeys=append(remoteKeys,key)}}
	if len(remoteKeys)!=2{t.Fatal("expected two remote validators")}
	for _,key:=range remoteKeys{
		vote:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Prevote,BlockHash:proposal.BlockHash}
		if err:=consensus.SignVote(&vote,key);err!=nil{t.Fatal(err)}
		out,_,err:=service.cfg.ProcessVote(vote);if err!=nil{t.Fatal(err)}
		if out!=nil && out.Step!=consensus.Precommit{t.Fatal("adapter returned a non-precommit response")}
	}
	for _,key:=range remoteKeys{
		vote:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Precommit,BlockHash:proposal.BlockHash}
		if err:=consensus.SignVote(&vote,key);err!=nil{t.Fatal(err)}
		_,action,err:=service.cfg.ProcessVote(vote);if err!=nil{t.Fatal(err)}
		if action.Kind==consensus.ActionCommit{
			certificate,certErr:=service.cfg.LoadCommitCertificate(1,proposal.BlockHash)
			if certErr!=nil{t.Fatal(certErr)}
			if err:=certificate.Verify(set);err!=nil{t.Fatal(err)}
			if err:=service.cfg.ProcessCommitCertificate(certificate);err!=nil{t.Fatal(err)}
		}
	}
	if driver.Snapshot().CommittedHash!=proposal.BlockHash{t.Fatal("adapter did not reach durable commit")}
	if commitCallbacks!=0{t.Fatal("OnConsensusCommit should be called by network service handler, not direct callback invocation")}
	if certificateCallbacks!=1{t.Fatalf("certificate callback count=%d, want 1",certificateCallbacks)}
}


func TestNewValidatorServiceRejectsTransportIdentityMismatch(t *testing.T){
	const chainID="validator-service-identity"
	keys:=make([]ed25519.PrivateKey,2);validators:=make([]consensus.Validator,2)
	for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=consensus.Validator{PublicKey:pub,Power:1}}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	dir:=t.TempDir()
	driver,err:=consensus.OpenDriver(consensus.DriverConfig{ChainID:chainID,Height:1,ValidatorSet:set,PrivateKey:keys[0],EnginePath:filepath.Join(dir,"engine.json"),SignerJournalPath:filepath.Join(dir,"signer.jsonl"),ValidateBlock:func(string)error{return nil}})
	if err!=nil{t.Fatal(err)}
	defer driver.Close()
	node,err:=NewNode(chainID,keys[1],nil);if err!=nil{t.Fatal(err)}
	defer node.Close()
	if _,err:=NewValidatorService(ValidatorServiceConfig{Node:node,Driver:driver,Validators:set});err==nil{t.Fatal("validator service accepted mismatched transport identity")}
}
