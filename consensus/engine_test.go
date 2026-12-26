package consensus

import (
	"crypto/ed25519"
	"errors"
	"path/filepath"
	"testing"
)

func makeTimeoutWithLock(t *testing.T, key ed25519.PrivateKey, proofKeys []ed25519.PrivateKey, round uint64, lockedHash string, lockedRound int64) TimeoutMessage {
	t.Helper()
	m := TimeoutMessage{ChainID:"genesis-dev", Height:7, Round:round, LockedHash:lockedHash, LockedRound:lockedRound}
	if lockedRound >= 0 {
		for _, proofKey := range proofKeys {
			v := Vote{ChainID:"genesis-dev", Height:7, Round:uint64(lockedRound), Step:Prevote, BlockHash:lockedHash}
			if err := SignVote(&v, proofKey); err != nil { t.Fatal(err) }
			m.LockProof = append(m.LockProof, v)
		}
	}
	if err := SignTimeout(&m,key); err != nil { t.Fatal(err) }
	return m
}

func makeTimeout(t *testing.T, key ed25519.PrivateKey, round uint64) TimeoutMessage {
	return makeTimeoutWithLock(t,key,nil,round,"",-1)
}

func makeVote(t *testing.T, key ed25519.PrivateKey, round uint64, step Step, hash string) Vote {
	t.Helper()
	v := Vote{ChainID:"genesis-dev", Height:7, Round:round, Step:step, BlockHash:hash}
	if err := SignVote(&v,key); err != nil { t.Fatal(err) }
	return v
}

func makeEngine(t *testing.T) (*RoundEngine, []ed25519.PrivateKey, []Validator) {
	t.Helper()
	validators := make([]Validator,3)
	keys := make([]ed25519.PrivateKey,3)
	for i := range validators { validators[i],keys[i] = testValidator(t,1) }
	set,err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	engine,err := NewRoundEngine("genesis-dev",7,set)
	if err != nil { t.Fatal(err) }
	return engine,keys,validators
}

func proposalForRound(t *testing.T, keys []ed25519.PrivateKey, set []Validator, round uint64, hash string) Proposal {
	t.Helper()
	vs,err:=NewValidatorSet(set); if err!=nil { t.Fatal(err) }
	proposer:=vs.Proposer(7,round)
	for _,key:=range keys {
		if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey) {
			p:=Proposal{ChainID:"genesis-dev",Height:7,Round:round,BlockHash:hash,ValidRound:-1}
			if err:=SignProposal(&p,key);err!=nil { t.Fatal(err) }
			return p
		}
	}
	t.Fatal("proposer private key not found")
	return Proposal{}
}


func NewTestProposerKey(t *testing.T, keys []ed25519.PrivateKey, validators []Validator, round uint64) ed25519.PrivateKey {
	t.Helper()
	set,err:=NewValidatorSet(validators); if err!=nil { t.Fatal(err) }
	pub:=set.Proposer(7,round).PublicKey
	for _,key:=range keys { if string(key.Public().(ed25519.PublicKey))==string(pub) { return key } }
	t.Fatal("proposer key not found")
	return nil
}

func TestProposalMustBeSignedBySelectedProposerAndValidateBlock(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	p:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=engine.AcceptProposal(p,func(hash string)error { if hash!="block-A" { return ErrInvalidProposal }; return nil });err!=nil { t.Fatal(err) }
	bad:=p; bad.BlockHash="forged"
	if err:=engine.AcceptProposal(bad,func(string)error{return nil});err==nil { t.Fatal("expected signature rejection") }
}

func TestPrevoteQuorumLocksAndPrecommitQuorumCommits(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	p:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=engine.AcceptProposal(p,func(string)error{return nil});err!=nil { t.Fatal(err) }
	for i:=0;i<3;i++ {
		action,err:=engine.AddVote(makeVote(t,keys[i],0,Prevote,"block-A"))
		if err!=nil { t.Fatal(err) }
		if i==2 && (action.Kind!=ActionPrecommit || action.BlockHash!="block-A") { t.Fatalf("unexpected action: %+v",action) }
	}
	hash,round:=engine.LockedBlock()
	if hash!="block-A" || round!=0 { t.Fatalf("unexpected lock %q at round %d",hash,round) }
	for i:=0;i<3;i++ {
		action,err:=engine.AddVote(makeVote(t,keys[i],0,Precommit,"block-A"))
		if err!=nil { t.Fatal(err) }
		if i==2 && action.Kind!=ActionCommit { t.Fatalf("expected commit action, got %+v",action) }
	}
	if engine.CommittedBlock()!="block-A" { t.Fatal("block not committed") }
}

func TestRoundTimeoutAndLockPreservation(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	p:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=engine.AcceptProposal(p,func(string)error{return nil});err!=nil { t.Fatal(err) }
	for i:=0;i<3;i++ { if _,err:=engine.AddVote(makeVote(t,keys[i],0,Prevote,"block-A"));err!=nil { t.Fatal(err) } }
	for i:=0;i<2;i++ {
		_,advanced,err:=engine.AddTimeout(makeTimeoutWithLock(t,keys[i],keys,0,"block-A",0))
		if err!=nil { t.Fatal(err) }
		if advanced { t.Fatal("two of three timeouts advanced round") }
	}
	_,advanced,err:=engine.AddTimeout(makeTimeoutWithLock(t,keys[2],keys,0,"block-A",0))
	if err!=nil || !advanced { t.Fatalf("three-validator timeout certificate did not advance: %v",err) }
	hash,round:=engine.LockedBlock()
	if hash!="block-A" || round!=0 { t.Fatal("round change discarded the safety lock") }
}

func TestLaterRoundPrevoteCertificateCanMoveLock(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	// Model a node that learned a quorum lock for A, while some remote validators
	// did not observe that quorum before a later-round certificate for B formed.
	engine.lockedHash="block-A"
	engine.lockedRound=0
	var roundOneTimeouts []TimeoutMessage
	for round:=uint64(0);round<2;round++ {
		for i:=0;i<3;i++ {
			timeout := makeTimeoutWithLock(t,keys[i],keys,round,"block-A",0)
			_,advanced,err:=engine.AddTimeout(timeout)
			if err!=nil { t.Fatal(err) }
			if advanced != (i==2) { t.Fatalf("round %d timeout advancement at signer %d: %v",round,i,advanced) }
			if round == 1 { roundOneTimeouts = append(roundOneTimeouts, timeout) }
		}
	}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	tc,err:=BuildTimeoutCertificate(roundOneTimeouts,set,"genesis-dev",7,1);if err!=nil{t.Fatal(err)}
	certificate:=make([]Vote,0,3)
	for i:=0;i<3;i++ { certificate=append(certificate,makeVote(t,keys[i],1,Prevote,"block-B")) }
	p:=Proposal{ChainID:"genesis-dev",Height:7,Round:2,BlockHash:"block-B",
		ValidRound:1,ValidRoundVotes:certificate,TimeoutCertificate:&tc}
	proposer:=NewTestProposerKey(t,keys,validators,2)
	if err:=SignProposal(&p,proposer);err!=nil { t.Fatal(err) }
	if err:=engine.AcceptProposal(p,func(string)error{return nil});err!=nil { t.Fatal(err) }
	for i:=0;i<3;i++ { if _,err:=engine.AddVote(makeVote(t,keys[i],2,Prevote,"block-B"));err!=nil { t.Fatal(err) } }
	hash,round:=engine.LockedBlock()
	if hash!="block-B" || round!=2 { t.Fatalf("expected certified lock change to block-B at round 2, got %s/%d",hash,round) }
}

func TestEquivocationIsDetectedAndRecorded(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	p:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=engine.AcceptProposal(p,func(string)error{return nil});err!=nil { t.Fatal(err) }
	if _,err:=engine.AddVote(makeVote(t,keys[0],0,Prevote,"block-A"));err!=nil { t.Fatal(err) }
	if _,err:=engine.AddVote(makeVote(t,keys[0],0,Prevote,"block-B"));!errors.Is(err,ErrEquivocation) { t.Fatalf("expected equivocation, got %v",err) }
	if len(engine.Evidence())!=1 { t.Fatal("equivocation evidence not recorded") }
}

func TestInvalidPrevoteDoesNotPoisonEquivocationIndex(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	p:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=engine.AcceptProposal(p,func(string)error{return nil});err!=nil{t.Fatal(err)}
	if _,err:=engine.AddVote(makeVote(t,keys[0],0,Prevote,"block-B"));!errors.Is(err,ErrInvalidProposal){t.Fatalf("expected invalid proposal vote rejection, got %v",err)}
	if _,err:=engine.AddVote(makeVote(t,keys[0],0,Prevote,"block-A"));err!=nil{t.Fatalf("valid vote was poisoned by prior invalid vote: %v",err)}
	if len(engine.Evidence())!=0{t.Fatal("invalid vote incorrectly created equivocation evidence")}
}


func TestNilVoteQuorumDoesNotLockOrCommitAndAdvancesByTimeout(t *testing.T) {
	engine, keys, _ := makeEngine(t)
	for i := 0; i < 3; i++ {
		action, err := engine.AddVote(makeVote(t, keys[i], 0, Prevote, ""))
		if err != nil { t.Fatalf("nil prevote %d: %v", i, err) }
		if i == 2 && (action.Kind != ActionPrecommit || action.BlockHash != "") {
			t.Fatalf("nil prevote quorum should request nil precommit: %+v", action)
		}
	}
	if hash, round := engine.LockedBlock(); hash != "" || round != 0 {
		t.Fatalf("nil prevotes created a lock: %q/%d", hash, round)
	}
	for i := 0; i < 3; i++ {
		action, err := engine.AddVote(makeVote(t, keys[i], 0, Precommit, ""))
		if err != nil { t.Fatalf("nil precommit %d: %v", i, err) }
		if action.Kind != ActionNone { t.Fatalf("nil precommit must not commit a block: %+v", action) }
	}
	if engine.CommittedBlock() != "" { t.Fatal("nil precommit quorum committed a block") }
	for i := 0; i < 3; i++ {
		_, advanced, err := engine.AddTimeout(makeTimeout(t, keys[i], 0))
		if err != nil { t.Fatalf("timeout %d: %v", i, err) }
		if advanced != (i == 2) { t.Fatalf("timeout advancement at validator %d: %v", i, advanced) }
	}
	if engine.Round() != 1 { t.Fatalf("expected round 1 after timeout certificate, got %d", engine.Round()) }
}


func TestNilAndNonNilVotesAreEquivocationAtSameRoundStep(t *testing.T) {
	engine, keys, _ := makeEngine(t)
	nilVote := makeVote(t, keys[0], 0, Prevote, "")
	if _, err := engine.AddVote(nilVote); err != nil { t.Fatalf("first nil prevote rejected: %v", err) }
	conflict := makeVote(t, keys[0], 0, Prevote, "block-A")
	if _, err := engine.AddVote(conflict); !errors.Is(err, ErrEquivocation) {
		t.Fatalf("nil/non-nil conflicting vote was not detected: %v", err)
	}
	evidence := engine.Evidence()
	if len(evidence) != 1 || !evidence[0].First.IsNil() || evidence[0].Second.IsNil() {
		t.Fatalf("nil/non-nil equivocation evidence missing: %+v", evidence)
	}
}


func TestLaterRoundProposalMayUseAnotherValidTimeoutSubsetButMustRespectLocalLock(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	enginePath:=filepath.Join(t.TempDir(),"timeout-lock-engine.json")
	engine,err:=OpenDurableRoundEngine(enginePath,"timeout-test",7,set)
	if err!=nil{t.Fatal(err)}
	proposer0:=set.Proposer(7,0)
	var proposerKey0 ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer0.PublicKey){proposerKey0=key;break}}
	if proposerKey0==nil{t.Fatal("round-zero proposer key not found")}
	initial:=Proposal{ChainID:"timeout-test",Height:7,Round:0,BlockHash:"block-A",ValidRound:-1}
	if err:=SignProposal(&initial,proposerKey0);err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(initial,func(string)error{return nil});err!=nil{t.Fatal(err)}
	for i:=0;i<3;i++{
		vote:=Vote{ChainID:"timeout-test",Height:7,Round:0,Step:Prevote,BlockHash:"block-A"}
		if err:=SignVote(&vote,keys[i]);err!=nil{t.Fatal(err)}
		if _,err:=engine.AddVote(vote);err!=nil{t.Fatal(err)}
	}
	if snapshot:=engine.Snapshot();snapshot.LockedHash!="block-A"||snapshot.LockedRound!=0{t.Fatalf("expected durable lock A/0, got %+v",snapshot)}
	proofA:=signedLockProof(t,keys,0,"block-A")
	messagesA:=[]TimeoutMessage{
		signedTimeoutWithLockProof(t,keys[0],0,"block-A",0,proofA),
		signedTimeoutWithLockProof(t,keys[1],0,"block-A",0,proofA),
		signedTimeoutWithLockProof(t,keys[2],0,"block-A",0,proofA),
	}
	certA,err:=BuildTimeoutCertificate(messagesA,set,"timeout-test",7,0)
	if err!=nil{t.Fatal(err)}
	certB,err:=BuildTimeoutCertificate([]TimeoutMessage{signedTimeout(t,keys[1],0),signedTimeout(t,keys[2],0),signedTimeout(t,keys[3],0)},set,"timeout-test",7,0)
	if err!=nil{t.Fatal(err)}
	if err:=engine.ApplyTimeoutCertificate(certA);err!=nil{t.Fatal(err)}
	engine,err=OpenDurableRoundEngine(enginePath,"timeout-test",7,set)
	if err!=nil{t.Fatalf("recover locked timeout state: %v",err)}
	proposer1:=set.Proposer(7,1)
	var proposerKey1 ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer1.PublicKey){proposerKey1=key;break}}
	if proposerKey1==nil{t.Fatal("round-one proposer key not found")}
	conflicting:=Proposal{ChainID:"timeout-test",Height:7,Round:1,BlockHash:"block-B",ValidRound:-1,TimeoutCertificate:&certB}
	if err:=SignProposal(&conflicting,proposerKey1);err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(conflicting,func(string)error{return nil});err==nil{t.Fatal("proposal violated the local lock using a different valid timeout subset")}
	safe:=Proposal{ChainID:"timeout-test",Height:7,Round:1,BlockHash:"block-A",ValidRound:-1,TimeoutCertificate:&certB}
	if err:=SignProposal(&safe,proposerKey1);err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(safe,func(string)error{return nil});err!=nil{t.Fatalf("safe proposal with another valid timeout subset rejected: %v",err)}
}
