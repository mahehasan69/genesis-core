package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func commitFixture(t *testing.T,powers []uint64)(*ValidatorSet,[]ed25519.PrivateKey){
	t.Helper()
	validators:=make([]Validator,len(powers))
	keys:=make([]ed25519.PrivateKey,len(powers))
	for i,power:=range powers{
		pub,priv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		validators[i]=Validator{PublicKey:pub,Power:power};keys[i]=priv
	}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	return set,keys
}

func commitVotes(t *testing.T,keys []ed25519.PrivateKey,round uint64,hash string)[]Vote{
	t.Helper()
	votes:=make([]Vote,len(keys))
	for i,key:=range keys{
		votes[i]=Vote{ChainID:"genesis-test",Height:9,Round:round,Step:Precommit,BlockHash:hash}
		if err:=SignVote(&votes[i],key);err!=nil{t.Fatal(err)}
	}
	return votes
}

func TestCommitCertificateVerifiesWeightedQuorumAndCanonicalDigest(t *testing.T){
	set,keys:=commitFixture(t,[]uint64{1,1,1,1})
	hash:=strings.Repeat("a",64)
	votes:=commitVotes(t,keys[:3],2,hash)
	cert,err:=BuildCommitCertificate(votes,set,"genesis-test",9,2,hash)
	if err!=nil{t.Fatal(err)}
	if err:=cert.Verify(set);err!=nil{t.Fatalf("valid 3-of-4 commit certificate rejected: %v",err)}
	digest,err:=cert.Digest();if err!=nil{t.Fatal(err)}
	reversed:=[]Vote{votes[2],votes[1],votes[0]}
	other,err:=BuildCommitCertificate(reversed,set,"genesis-test",9,2,hash);if err!=nil{t.Fatal(err)}
	otherDigest,err:=other.Digest();if err!=nil{t.Fatal(err)}
	if digest!=otherDigest{t.Fatal("certificate digest depends on input vote order")}
}

func TestCommitCertificateUsesStrictWeightedQuorum(t *testing.T){
	set,keys:=commitFixture(t,[]uint64{1,1,1})
	hash:=strings.Repeat("b",64)
	_,err:=BuildCommitCertificate(commitVotes(t,keys[:2],0,hash),set,"genesis-test",9,0,hash)
	if !errors.Is(err,ErrInsufficientQuorum){t.Fatalf("exactly two-thirds was not rejected: %v",err)}
	weighted,weightedKeys:=commitFixture(t,[]uint64{4,3,2,1})
	weightedVotes:=commitVotes(t,weightedKeys[:2],1,hash)
	cert,err:=BuildCommitCertificate(weightedVotes,weighted,"genesis-test",9,1,hash)
	if err!=nil{t.Fatalf("7-of-10 weighted quorum rejected: %v",err)}
	if err:=cert.Verify(weighted);err!=nil{t.Fatal(err)}
}

func TestCommitCertificateRejectsContextSignatureAndCanonicalityTampering(t *testing.T){
	set,keys:=commitFixture(t,[]uint64{1,1,1,1})
	hash:=strings.Repeat("c",64)
	cert,err:=BuildCommitCertificate(commitVotes(t,keys[:3],3,hash),set,"genesis-test",9,3,hash)
	if err!=nil{t.Fatal(err)}
	tests:=[]struct{name string;mutate func(*CommitCertificate,*ValidatorSet)}{
		{"wrong chain",func(c *CommitCertificate,_ *ValidatorSet){c.ChainID="other"}},
		{"wrong height",func(c *CommitCertificate,_ *ValidatorSet){c.Height++}},
		{"wrong round",func(c *CommitCertificate,_ *ValidatorSet){c.Round++}},
		{"wrong block",func(c *CommitCertificate,_ *ValidatorSet){c.BlockHash=strings.Repeat("d",64)}},
		{"wrong validator fingerprint",func(c *CommitCertificate,_ *ValidatorSet){c.ValidatorSetFingerprint=strings.Repeat("e",64)}},
		{"signature mutation",func(c *CommitCertificate,_ *ValidatorSet){c.Votes[0].Signature[0]^=0xff}},
		{"wrong vote step",func(c *CommitCertificate,_ *ValidatorSet){c.Votes[0].Step=Prevote}},
		{"duplicate signer",func(c *CommitCertificate,_ *ValidatorSet){c.Votes=append(c.Votes,cloneCertificateVote(c.Votes[0]))}},
		{"noncanonical order",func(c *CommitCertificate,_ *ValidatorSet){c.Votes[0],c.Votes[2]=c.Votes[2],c.Votes[0]}},
	}
	for _,test:=range tests{t.Run(test.name,func(t *testing.T){changed:=cert;changed.Votes=make([]Vote,len(cert.Votes));for i,v:=range cert.Votes{changed.Votes[i]=cloneCertificateVote(v)};test.mutate(&changed,set);if err:=changed.Verify(set);err==nil{t.Fatal("tampered certificate was accepted")}})}
	otherSet,_:=commitFixture(t,[]uint64{1,1,1,1})
	if err:=cert.Verify(otherSet);err==nil{t.Fatal("certificate verified against a different validator set")}
}

func TestCommitCertificateBuilderCopiesVoteData(t *testing.T){
	set,keys:=commitFixture(t,[]uint64{1,1,1,1})
	votes:=commitVotes(t,keys[:3],1,strings.Repeat("f",64))
	cert,err:=BuildCommitCertificate(votes,set,"genesis-test",9,1,strings.Repeat("f",64));if err!=nil{t.Fatal(err)}
	votes[0].Signature[0]^=0xff
	if err:=cert.Verify(set);err!=nil{t.Fatal("builder retained mutable caller vote data")}
}

func TestCommitCertificateJSONRoundTrip(t *testing.T){
	set,keys:=commitFixture(t,[]uint64{2,2,1,1})
	hash:=strings.Repeat("9",64)
	cert,err:=BuildCommitCertificate(commitVotes(t,keys[:3],4,hash),set,"genesis-test",9,4,hash);if err!=nil{t.Fatal(err)}
	data,err:=json.Marshal(cert);if err!=nil{t.Fatal(err)}
	var decoded CommitCertificate
	if err:=json.Unmarshal(data,&decoded);err!=nil{t.Fatal(err)}
	if err:=decoded.Verify(set);err!=nil{t.Fatalf("JSON round-tripped certificate invalid: %v",err)}
	before,_:=cert.Digest();after,_:=decoded.Digest()
	if before!=after{t.Fatal("JSON round trip changed certificate digest")}
}


func TestCommitCertificateRejectsNilPrecommitQuorum(t *testing.T) {
	set, keys := commitFixture(t, []uint64{1,1,1,1})
	nilVotes := commitVotes(t, keys[:3], 0, "")
	if _, err := BuildCommitCertificate(nilVotes, set, "genesis-test", 9, 0, ""); !errors.Is(err, ErrInvalidCommitCertificate) {
		t.Fatalf("nil precommits must not form a block commit certificate: %v", err)
	}
}
