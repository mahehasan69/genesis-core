package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func TestDriverOpensNextHeightOnlyAfterAuthorizedTransition(t *testing.T){
	const chainID="driver-transition-test"
	makeSet:=func()(*ValidatorSet,[]ed25519.PrivateKey){
		keys:=make([]ed25519.PrivateKey,4);validators:=make([]Validator,4)
		for i:=range keys{pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};keys[i]=priv;validators[i]=Validator{PublicKey:pub,Power:1}}
		set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
		return set,keys
	}
	oldSet,oldKeys:=makeSet();nextSet,nextKeys:=makeSet()
	ledger:=core.NewLedger(nil);genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.NextValidatorSetFingerprint=nextSet.Fingerprint();block.Hash=block.CalculateHash()
	proposer:=oldSet.Proposer(1,0);var proposerIndex int
	for i,key:=range oldKeys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerIndex=i;break}}
	dir:=t.TempDir()
	old,err:=OpenDriver(DriverConfig{ChainID:chainID,Height:1,ValidatorSet:oldSet,PrivateKey:oldKeys[proposerIndex],EnginePath:filepath.Join(dir,"old-engine.json"),SignerJournalPath:filepath.Join(dir,"old-signer.jsonl"),ValidateBlock:func(hash string)error{if hash!=block.Hash{t.Fatalf("unexpected proposal hash %s",hash)};return nil}})
	if err!=nil{t.Fatal(err)}
	defer old.Close()
	_,ownPrevote,err:=old.Propose(block.Hash);if err!=nil{t.Fatal(err)}
	precommits:=make([]Vote,0,4)
	for i,key:=range oldKeys{
		if i==proposerIndex{continue}
		vote:=Vote{ChainID:chainID,Height:1,Round:0,Step:Prevote,BlockHash:block.Hash}
		if err:=SignVote(&vote,key);err!=nil{t.Fatal(err)}
		out,_,err:=old.HandleVote(vote)
		if err!=nil{t.Fatal(err)}
		if out!=nil{precommits=append(precommits,*out)}
	}
	_ = ownPrevote
	for _,key:=range oldKeys{
		vote:=Vote{ChainID:chainID,Height:1,Round:0,Step:Precommit,BlockHash:block.Hash}
		if err:=SignVote(&vote,key);err!=nil{t.Fatal(err)}
		out,action,err:=old.HandleVote(vote)
		if err!=nil && err!=ErrDuplicateVote{t.Fatal(err)}
		if out!=nil{precommits=append(precommits,*out)}
		if action.Kind==ActionCommit{break}
	}
	certificate,err:=old.CommitCertificate();if err!=nil{t.Fatal(err)}
	if err:=old.Reconcile(1,block.Hash);err!=nil{t.Fatal(err)}
	transition:=ValidatorSetTransition{ActivationHeight:2,PreviousValidatorSetFingerprint:oldSet.Fingerprint(),NextValidatorSetFingerprint:nextSet.Fingerprint(),Validators:make([]Validator,4)}
	for i,key:=range nextKeys{transition.Validators[i]=Validator{PublicKey:key.Public().(ed25519.PublicKey),Power:1}}
	newDriver,err:=old.OpenNextHeight(DriverConfig{ChainID:chainID,Height:2,PrivateKey:nextKeys[0],EnginePath:filepath.Join(dir,"new-engine.json"),SignerJournalPath:filepath.Join(dir,"new-signer.jsonl"),ValidateBlock:func(string)error{return nil}},block.Header(),transition,certificate,1,block.Hash)
	if err!=nil{t.Fatalf("valid transition handoff rejected: %v",err)}
	defer newDriver.Close()
	if newDriver.Snapshot().Height!=2{t.Fatalf("new driver opened at wrong height: %+v",newDriver.Snapshot())}
	if newDriver.set.Fingerprint()!=nextSet.Fingerprint(){t.Fatal("new driver did not use transition-authenticated validator set")}
	if _,ok:=newDriver.set.Validator(oldKeys[proposerIndex].Public().(ed25519.PublicKey));ok{t.Fatal("removed old validator remains in next driver set")}
	badCfg:=DriverConfig{ChainID:chainID,Height:3,ValidatorSet:nextSet,PrivateKey:nextKeys[0],EnginePath:filepath.Join(dir,"bad-engine.json"),SignerJournalPath:filepath.Join(dir,"bad-signer.jsonl"),ValidateBlock:func(string)error{return nil}}
	if _,err:=old.OpenNextHeight(badCfg,block.Header(),transition,certificate,1,block.Hash);err==nil{t.Fatal("wrong activation height accepted")}
	mismatched:=badCfg;mismatched.Height=2;mismatched.EnginePath=filepath.Join(dir,"mismatch-engine.json");mismatched.SignerJournalPath=filepath.Join(dir,"mismatch-signer.json")
	mismatched.ValidatorSet=oldSet
	if _,err:=old.OpenNextHeight(mismatched,block.Header(),transition,certificate,1,block.Hash);err==nil{t.Fatal("caller-supplied validator set overrode authenticated transition")}
}
