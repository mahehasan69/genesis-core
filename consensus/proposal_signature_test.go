package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"path/filepath"
	"testing"
)

func proposalFixture(t *testing.T) ([]ed25519.PrivateKey, *ValidatorSet) {
	t.Helper()
	keys := make([]ed25519.PrivateKey, 4)
	validators := make([]Validator, 4)
	for i := range keys {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = priv
		validators[i] = Validator{PublicKey:pub, Power:1}
	}
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	return keys, set
}

func signedPrevote(t *testing.T, key ed25519.PrivateKey, round uint64, hash string) Vote {
	t.Helper()
	v := Vote{ChainID:"proposal-signature-test", Height:7, Round:round, Step:Prevote, BlockHash:hash}
	if err := SignVote(&v,key); err != nil { t.Fatal(err) }
	return v
}

func TestProposalSignatureBindsExactValidRoundCertificate(t *testing.T) {
	keys, set := proposalFixture(t)
	first := []Vote{
		signedPrevote(t,keys[0],1,"block-B"),
		signedPrevote(t,keys[1],1,"block-B"),
		signedPrevote(t,keys[2],1,"block-B"),
	}
	second := []Vote{
		signedPrevote(t,keys[1],1,"block-B"),
		signedPrevote(t,keys[2],1,"block-B"),
		signedPrevote(t,keys[3],1,"block-B"),
	}
	proposer := set.Proposer(7,2)
	var proposerKey ed25519.PrivateKey
	for _, key := range keys {
		if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerKey = key; break }
	}
	if proposerKey == nil { t.Fatal("deterministic proposer key not found") }
	timeoutMessages := make([]TimeoutMessage,3)
	for i:=0;i<3;i++ {
		timeoutMessages[i] = TimeoutMessage{ChainID:"proposal-signature-test",Height:7,Round:1,LockedRound:-1}
		if err := SignTimeout(&timeoutMessages[i],keys[i]); err != nil { t.Fatal(err) }
	}
	timeoutCert, err := BuildTimeoutCertificate(timeoutMessages,set,"proposal-signature-test",7,1)
	if err != nil { t.Fatal(err) }
	p := Proposal{ChainID:"proposal-signature-test",Height:7,Round:2,BlockHash:"block-B",
		ValidRound:1,ValidRoundVotes:first,TimeoutCertificate:&timeoutCert}
	if err := SignProposal(&p,proposerKey); err != nil { t.Fatal(err) }
	if err := p.Verify(set,"proposal-signature-test",7); err != nil { t.Fatalf("valid proposal rejected: %v",err) }

	// The alternate set is independently a valid >2/3 certificate for the
	// same round and block. Replacing it must still invalidate the proposal
	// signature because the proposer committed to the exact certificate.
	p.ValidRoundVotes = second
	if err := p.Verify(set,"proposal-signature-test",7); err == nil {
		t.Fatal("proposal signature did not bind exact valid-round certificate")
	}
}

func TestProposalRejectsNonCanonicalOrTamperedValidRoundVotes(t *testing.T) {
	keys, set := proposalFixture(t)
	votes := []Vote{
		signedPrevote(t,keys[0],1,"block-B"),
		signedPrevote(t,keys[1],1,"block-B"),
		signedPrevote(t,keys[2],1,"block-B"),
	}
	proposer := set.Proposer(7,2)
	var proposerKey ed25519.PrivateKey
	for _, key := range keys { if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerKey = key; break } }
	timeoutMessages := make([]TimeoutMessage,3)
	for i:=0;i<3;i++ {
		timeoutMessages[i] = TimeoutMessage{ChainID:"proposal-signature-test",Height:7,Round:1,LockedRound:-1}
		if err := SignTimeout(&timeoutMessages[i],keys[i]); err != nil { t.Fatal(err) }
	}
	timeoutCert, err := BuildTimeoutCertificate(timeoutMessages,set,"proposal-signature-test",7,1)
	if err != nil { t.Fatal(err) }
	p := Proposal{ChainID:"proposal-signature-test",Height:7,Round:2,BlockHash:"block-B",ValidRound:1,ValidRoundVotes:votes,TimeoutCertificate:&timeoutCert}
	if err := SignProposal(&p,proposerKey); err != nil { t.Fatal(err) }
	if err := p.Verify(set,"proposal-signature-test",7); err != nil { t.Fatal(err) }
	p.ValidRoundVotes[0],p.ValidRoundVotes[1] = p.ValidRoundVotes[1],p.ValidRoundVotes[0]
	if err := p.Verify(set,"proposal-signature-test",7); err == nil { t.Fatal("non-canonical certificate ordering accepted") }
	p.ValidRoundVotes[0],p.ValidRoundVotes[1] = p.ValidRoundVotes[1],p.ValidRoundVotes[0]
	p.ValidRoundVotes[0].Signature[0] ^= 0xff
	if err := p.Verify(set,"proposal-signature-test",7); err == nil { t.Fatal("tampered certificate signature accepted") }
}


func timeoutCertificateWithLock(t *testing.T, keys []ed25519.PrivateKey, set *ValidatorSet, round uint64, hash string, lockedRound int64) TimeoutCertificate {
	t.Helper()
	messages := make([]TimeoutMessage,3)
	for i:=0;i<3;i++ {
		messages[i] = TimeoutMessage{ChainID:"proposal-signature-test",Height:7,Round:round,LockedHash:hash,LockedRound:lockedRound}
		if lockedRound >= 0 {
			for j:=0;j<3;j++ {
				vote := Vote{ChainID:"proposal-signature-test",Height:7,Round:uint64(lockedRound),Step:Prevote,BlockHash:hash}
				if err := SignVote(&vote,keys[j]); err != nil { t.Fatal(err) }
				messages[i].LockProof = append(messages[i].LockProof,vote)
			}
		}
		if err := SignTimeout(&messages[i],keys[i]); err != nil { t.Fatal(err) }
	}
	cert, err := BuildTimeoutCertificate(messages,set,"proposal-signature-test",7,round)
	if err != nil { t.Fatal(err) }
	return cert
}

func TestLaterRoundProposalMustRespectHighestTimeoutLock(t *testing.T) {
	keys, set := proposalFixture(t)
	tc := timeoutCertificateWithLock(t,keys,set,1,"block-A",0)
	proposer := set.Proposer(7,2)
	var proposerKey ed25519.PrivateKey
	for _, key := range keys { if string(key.Public().(ed25519.PublicKey)) == string(proposer.PublicKey) { proposerKey = key; break } }
	if proposerKey == nil { t.Fatal("proposer key not found") }

	conflicting := Proposal{ChainID:"proposal-signature-test",Height:7,Round:2,BlockHash:"block-B",
		ValidRound:-1,TimeoutCertificate:&tc}
	if err := SignProposal(&conflicting,proposerKey); err != nil { t.Fatal(err) }
	if err := conflicting.Verify(set,"proposal-signature-test",7); err == nil {
		t.Fatal("proposal ignored highest lock reported by timeout certificate")
	}

	sameValue := Proposal{ChainID:"proposal-signature-test",Height:7,Round:2,BlockHash:"block-A",
		ValidRound:-1,TimeoutCertificate:&tc}
	if err := SignProposal(&sameValue,proposerKey); err != nil { t.Fatal(err) }
	if err := sameValue.Verify(set,"proposal-signature-test",7); err != nil {
		t.Fatalf("proposal preserving highest lock rejected: %v",err)
	}

	proof := []Vote{
		signedPrevote(t,keys[0],1,"block-B"),
		signedPrevote(t,keys[1],1,"block-B"),
		signedPrevote(t,keys[2],1,"block-B"),
	}
	unlocked := Proposal{ChainID:"proposal-signature-test",Height:7,Round:2,BlockHash:"block-B",
		ValidRound:1,ValidRoundVotes:proof,TimeoutCertificate:&tc}
	if err := SignProposal(&unlocked,proposerKey); err != nil { t.Fatal(err) }
	if err := unlocked.Verify(set,"proposal-signature-test",7); err != nil {
		t.Fatalf("later valid-round proof did not unlock newer value: %v",err)
	}
}


func proposalForRoundZero(t *testing.T, keys []ed25519.PrivateKey, set *ValidatorSet, blockHash string) Proposal {
	t.Helper()
	proposer:=set.Proposer(7,0)
	var privateKey ed25519.PrivateKey
	for _,key:=range keys{
		if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){privateKey=key;break}
	}
	if privateKey==nil{t.Fatal("round-zero proposer key not found")}
	p:=Proposal{ChainID:"proposal-signature-test",Height:7,Round:0,BlockHash:blockHash,ValidRound:-1}
	if err:=SignProposal(&p,privateKey);err!=nil{t.Fatal(err)}
	return p
}

func TestRoundEngineDetectsConflictingSignedProposals(t *testing.T) {
	keys,set:=proposalFixture(t)
	engine,err:=NewRoundEngine("proposal-signature-test",7,set)
	if err!=nil{t.Fatal(err)}
	first:=proposalForRoundZero(t,keys,set,"block-A")
	second:=proposalForRoundZero(t,keys,set,"block-B")
	if err:=engine.AcceptProposal(first,func(string)error{return nil});err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(second,func(string)error{return nil});err!=ErrEquivocation{
		t.Fatalf("conflicting proposal should be equivocation, got %v",err)
	}
	evidence:=engine.ProposalEvidence()
	if len(evidence)!=1{t.Fatalf("proposal evidence count=%d, want 1",len(evidence))}
	if err:=evidence[0].First.Verify(set,"proposal-signature-test",7);err!=nil{t.Fatalf("first evidence proposal invalid: %v",err)}
	if err:=evidence[0].Second.Verify(set,"proposal-signature-test",7);err!=nil{t.Fatalf("second evidence proposal invalid: %v",err)}
	if evidence[0].First.BlockHash!="block-A"||evidence[0].Second.BlockHash!="block-B"{t.Fatal("wrong conflicting proposal evidence")}
}

func TestRoundEngineTreatsSameBlockProposalAsDuplicate(t *testing.T) {
	keys,set:=proposalFixture(t)
	engine,err:=NewRoundEngine("proposal-signature-test",7,set)
	if err!=nil{t.Fatal(err)}
	proposal:=proposalForRoundZero(t,keys,set,"block-A")
	if err:=engine.AcceptProposal(proposal,func(string)error{return nil});err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(proposal,func(string)error{return nil});err!=ErrDuplicateProposal{
		t.Fatalf("same block proposal should be duplicate, got %v",err)
	}
	if len(engine.ProposalEvidence())!=0{t.Fatal("duplicate proposal created equivocation evidence")}
}

func TestDurableEngineRecoversProposalEquivocationEvidence(t *testing.T) {
	keys,set:=proposalFixture(t)
	path:=filepath.Join(t.TempDir(),"proposal-evidence.json")
	engine,err:=OpenDurableRoundEngine(path,"proposal-signature-test",7,set)
	if err!=nil{t.Fatal(err)}
	first:=proposalForRoundZero(t,keys,set,"block-A")
	second:=proposalForRoundZero(t,keys,set,"block-B")
	if err:=engine.AcceptProposal(first,func(string)error{return nil});err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(second,func(string)error{return nil});err!=ErrEquivocation{
		t.Fatalf("conflicting proposal should persist evidence, got %v",err)
	}
	reopened,err:=OpenDurableRoundEngine(path,"proposal-signature-test",7,set)
	if err!=nil{t.Fatal(err)}
	evidence:=reopened.ProposalEvidence()
	if len(evidence)!=1{t.Fatalf("recovered proposal evidence count=%d, want 1",len(evidence))}
	if err:=evidence[0].First.Verify(set,"proposal-signature-test",7);err!=nil{t.Fatal(err)}
	if err:=evidence[0].Second.Verify(set,"proposal-signature-test",7);err!=nil{t.Fatal(err)}
}
