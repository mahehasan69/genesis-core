package lightclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

func lightClientFixture(t *testing.T)(*consensus.ValidatorSet,[]ed25519.PrivateKey){
	t.Helper()
	validators:=make([]consensus.Validator,4)
	keys:=make([]ed25519.PrivateKey,4)
	for i:=range validators{
		pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		validators[i]=consensus.Validator{PublicKey:pub,Power:1};keys[i]=priv
	}
	set,err:=consensus.NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	return set,keys
}

func finalizedEntry(t *testing.T,header core.BlockHeader,set *consensus.ValidatorSet,keys []ed25519.PrivateKey)FinalizedHeader{
	t.Helper()
	votes:=make([]consensus.Vote,3)
	for i:=range votes{
		votes[i]=consensus.Vote{ChainID:"genesis-light-test",Height:header.Height,Round:1,Step:consensus.Precommit,BlockHash:header.Hash}
		if err:=consensus.SignVote(&votes[i],keys[i]);err!=nil{t.Fatal(err)}
	}
	cert,err:=consensus.BuildCommitCertificate(votes,set,"genesis-light-test",header.Height,1,header.Hash)
	if err!=nil{t.Fatal(err)}
	return FinalizedHeader{Header:header,Certificate:cert}
}

func TestVerifyFinalizedHeaderChainFromTrustedAnchor(t *testing.T){
	ledger:=core.NewLedger(nil)
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	set,keys:=lightClientFixture(t)
	first:=core.NewBlock(1,genesis.Hash,nil);first.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;first.Hash=first.CalculateHash()
	second:=core.NewBlock(2,first.Hash,nil);second.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;second.Hash=second.CalculateHash()
	entries:=[]FinalizedHeader{finalizedEntry(t,first.Header(),set,keys),finalizedEntry(t,second.Header(),set,keys)}
	if err:=VerifyFinalizedHeaderChain(entries,0,genesis.Hash,"genesis-light-test",set);err!=nil{t.Fatalf("valid finalized chain rejected: %v",err)}
	a,err:=Digest(entries);if err!=nil{t.Fatal(err)}
	b,err:=Digest(entries);if err!=nil{t.Fatal(err)}
	if a!=b || len(a)!=64{t.Fatal("finalized chain digest is not deterministic")}
}

func TestVerifyFinalizedHeaderChainRejectsInvalidFinalityAndLinks(t *testing.T){
	ledger:=core.NewLedger(nil)
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	set,keys:=lightClientFixture(t)
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.Hash=block.CalculateHash()
	entry:=finalizedEntry(t,block.Header(),set,keys)
	tests:=[]struct{name string;mutate func(*FinalizedHeader)}{
		{"wrong certificate block",func(e *FinalizedHeader){e.Certificate.BlockHash=strings.Repeat("a",64)}},
		{"wrong certificate chain",func(e *FinalizedHeader){e.Certificate.ChainID="other"}},
		{"tampered signature",func(e *FinalizedHeader){e.Certificate.Votes[0].Signature[0]^=0xff}},
		{"tampered header",func(e *FinalizedHeader){e.Header.Timestamp++;e.Header.Hash=e.Header.CalculateHash()}},
	}
	for _,test:=range tests{t.Run(test.name,func(t *testing.T){changed:=entry;changed.Certificate.Votes=make([]consensus.Vote,len(entry.Certificate.Votes));for i,v:=range entry.Certificate.Votes{changed.Certificate.Votes[i]=v;changed.Certificate.Votes[i].ValidatorPublicKey=append([]byte(nil),v.ValidatorPublicKey...);changed.Certificate.Votes[i].Signature=append([]byte(nil),v.Signature...)};test.mutate(&changed);if err:=VerifyFinalizedHeaderChain([]FinalizedHeader{changed},0,genesis.Hash,"genesis-light-test",set);err==nil{t.Fatal("invalid finalized header was accepted")}})}
	otherSet,_:=lightClientFixture(t)
	if err:=VerifyFinalizedHeaderChain([]FinalizedHeader{entry},0,genesis.Hash,"genesis-light-test",otherSet);err==nil{t.Fatal("finality certificate verified under an untrusted validator set")}
	if err:=VerifyFinalizedHeaderChain([]FinalizedHeader{entry},0,strings.Repeat("0",64),"genesis-light-test",set);err==nil{t.Fatal("wrong trusted anchor was accepted")}
}

func TestVerifyFinalizedHeaderChainRequiresCertificatesForEveryHeader(t *testing.T){
	ledger:=core.NewLedger(nil);genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	set,keys:=lightClientFixture(t)
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit;block.Hash=block.CalculateHash()
	entry:=finalizedEntry(t,block.Header(),set,keys)
	entry.Certificate.Votes=nil
	if err:=VerifyFinalizedHeaderChain([]FinalizedHeader{entry},0,genesis.Hash,"genesis-light-test",set);err==nil{t.Fatal("header without a commit certificate was accepted")}
}

func TestVerifyFinalizedHeaderChainAppliesAuthorizedValidatorSetTransition(t *testing.T) {
	ledger:=core.NewLedger(nil)
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	oldSet,oldKeys:=lightClientFixture(t)
	newSet,newKeys:=lightClientFixture(t)
	newValidators:=make([]consensus.Validator,0,newSet.Len())
	for i:=0;i<newSet.Len();i++ {
		// Validator() returns defensive copies; use the canonical fixture keys.
		_ = i
	}
	// Reconstruct the next set from its signing keys.
	for _,key:=range newKeys { newValidators=append(newValidators,consensus.Validator{PublicKey:key.Public().(ed25519.PublicKey),Power:1}) }
	newSet,err=consensus.NewValidatorSet(newValidators);if err!=nil{t.Fatal(err)}
	first:=core.NewBlock(1,genesis.Hash,nil)
	first.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit
	first.NextValidatorSetFingerprint=newSet.Fingerprint()
	first.Hash=first.CalculateHash()
	firstEntry:=finalizedEntry(t,first.Header(),oldSet,oldKeys)
	firstEntry.Transition=&ValidatorSetTransition{
		ActivationHeight:2,
		PreviousValidatorSetFingerprint:oldSet.Fingerprint(),
		NextValidatorSetFingerprint:newSet.Fingerprint(),
		Validators:newValidators,
	}
	second:=core.NewBlock(2,first.Hash,nil)
	second.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit
	second.Hash=second.CalculateHash()
	secondEntry:=finalizedEntry(t,second.Header(),newSet,newKeys)
	if err:=VerifyFinalizedHeaderChainWithTransitions([]FinalizedHeader{firstEntry,secondEntry},0,genesis.Hash,"genesis-light-test",oldSet);err!=nil{
		t.Fatalf("authorized validator transition rejected: %v",err)
	}
}

func TestVerifyFinalizedHeaderChainRejectsInvalidValidatorTransitions(t *testing.T) {
	ledger:=core.NewLedger(nil);genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	oldSet,oldKeys:=lightClientFixture(t);newSet,newKeys:=lightClientFixture(t)
	newValidators:=make([]consensus.Validator,0,len(newKeys))
	for _,key:=range newKeys { newValidators=append(newValidators,consensus.Validator{PublicKey:key.Public().(ed25519.PublicKey),Power:1}) }
	newSet,err=consensus.NewValidatorSet(newValidators);if err!=nil{t.Fatal(err)}
	block:=core.NewBlock(1,genesis.Hash,nil);block.BaseFeePerUnit=core.DefaultFeePolicy().BaseFeePerUnit
	block.NextValidatorSetFingerprint=newSet.Fingerprint();block.Hash=block.CalculateHash()
	entry:=finalizedEntry(t,block.Header(),oldSet,oldKeys)
	base:=ValidatorSetTransition{ActivationHeight:2,PreviousValidatorSetFingerprint:oldSet.Fingerprint(),NextValidatorSetFingerprint:newSet.Fingerprint(),Validators:newValidators}
	tests:=[]struct{name string;change func(*FinalizedHeader)}{
		{"missing transition",func(e *FinalizedHeader){e.Transition=nil}},
		{"wrong activation height",func(e *FinalizedHeader){v:=base;v.ActivationHeight=3;e.Transition=&v}},
		{"wrong previous set",func(e *FinalizedHeader){v:=base;v.PreviousValidatorSetFingerprint=strings.Repeat("0",64);e.Transition=&v}},
		{"wrong next fingerprint",func(e *FinalizedHeader){v:=base;v.NextValidatorSetFingerprint=strings.Repeat("0",64);e.Transition=&v}},
		{"tampered validator list",func(e *FinalizedHeader){v:=base;v.Validators=append([]consensus.Validator(nil),base.Validators...);v.Validators[0].Power++;e.Transition=&v}},
		{"unexpected transition",func(e *FinalizedHeader){e.Header.NextValidatorSetFingerprint="";e.Header.Hash=e.Header.CalculateHash();v:=base;e.Transition=&v}},
	}
	for _,test:=range tests{t.Run(test.name,func(t *testing.T){changed:=entry;v:=base;v.Validators=append([]consensus.Validator(nil),base.Validators...);changed.Transition=&v;test.change(&changed);if err:=VerifyFinalizedHeaderChainWithTransitions([]FinalizedHeader{changed},0,genesis.Hash,"genesis-light-test",oldSet);err==nil{t.Fatal("invalid validator transition accepted")}})}
	_ = newKeys
}
