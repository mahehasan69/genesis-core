package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"math"
	"path/filepath"
	"testing"
)

func timeoutFixture(t *testing.T, n int) ([]ed25519.PrivateKey, *ValidatorSet) {
	t.Helper()
	keys := make([]ed25519.PrivateKey, n)
	validators := make([]Validator, n)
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

func signedTimeoutWithLockProof(t *testing.T, key ed25519.PrivateKey, round uint64, hash string, lockedRound int64, proof []Vote) TimeoutMessage {
	t.Helper()
	m := TimeoutMessage{ChainID:"timeout-test", Height:7, Round:round, LockedHash:hash, LockedRound:lockedRound, LockProof:proof}
	if err := SignTimeout(&m, key); err != nil { t.Fatal(err) }
	return m
}

func signedLockProof(t *testing.T, keys []ed25519.PrivateKey, round uint64, hash string) []Vote {
	t.Helper()
	votes := make([]Vote, 0, 3)
	for i := 0; i < 3; i++ {
		v := Vote{ChainID:"timeout-test", Height:7, Round:round, Step:Prevote, BlockHash:hash}
		if err := SignVote(&v, keys[i]); err != nil { t.Fatal(err) }
		votes = append(votes, v)
	}
	return votes
}

func signedTimeout(t *testing.T, key ed25519.PrivateKey, round uint64) TimeoutMessage {
	m := TimeoutMessage{ChainID:"timeout-test", Height:7, Round:round, LockedRound:-1}
	if err := SignTimeout(&m,key); err != nil { t.Fatal(err) }
	return m
}

func TestTimeoutCertificateRequiresStrictlyMoreThanTwoThirds(t *testing.T) {
	keys, set := timeoutFixture(t, 3)
	two := []TimeoutMessage{signedTimeout(t, keys[0], 0), signedTimeout(t, keys[1], 0)}
	if _, err := BuildTimeoutCertificate(two, set, "timeout-test", 7, 0); err != ErrInsufficientQuorum {
		t.Fatalf("exactly two-thirds must not form quorum, got %v", err)
	}
	three := append(two, signedTimeout(t, keys[2], 0))
	cert, err := BuildTimeoutCertificate(three, set, "timeout-test", 7, 0)
	if err != nil { t.Fatal(err) }
	if err := cert.Verify(set, "timeout-test", 7); err != nil { t.Fatal(err) }
}

func TestTimeoutCertificateRejectsDuplicateAndTamperedMessages(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	a := signedTimeout(t, keys[0], 2)
	b := signedTimeout(t, keys[1], 2)
	c := signedTimeout(t, keys[2], 2)
	duplicate := []TimeoutMessage{a, b, a}
	if _, err := BuildTimeoutCertificate(duplicate, set, "timeout-test", 7, 2); err == nil {
		t.Fatal("duplicate signer accepted")
	}
	c.Signature[0] ^= 0xff
	if _, err := BuildTimeoutCertificate([]TimeoutMessage{a,b,c}, set, "timeout-test", 7, 2); err == nil {
		t.Fatal("tampered timeout accepted")
	}
}

func TestDurableTimeoutQuorumAdvancesAndRecovers(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	path := filepath.Join(t.TempDir(), "engine.json")
	engine, err := OpenDurableRoundEngine(path, "timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 2; i++ {
		_, advanced, err := engine.AddTimeout(signedTimeout(t, keys[i], 0))
		if err != nil { t.Fatal(err) }
		if advanced { t.Fatal("two of four advanced round") }
	}
	cert, advanced, err := engine.AddTimeout(signedTimeout(t, keys[2], 0))
	if err != nil { t.Fatal(err) }
	if !advanced { t.Fatal("three of four did not advance round") }
	if err := cert.Verify(set, "timeout-test", 7); err != nil { t.Fatal(err) }
	if got := engine.Snapshot().Round; got != 1 { t.Fatalf("round=%d, want 1", got) }

	reopened, err := OpenDurableRoundEngine(path, "timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	if got := reopened.Snapshot().Round; got != 1 { t.Fatalf("recovered round=%d, want 1", got) }
	_, advanced, err = reopened.AddTimeout(signedTimeout(t, keys[3], 0))
	if err != nil { t.Fatal(err) }
	if !advanced { t.Fatal("recovered certificate not recognized") }
}

func TestSignerGuardPersistsTimeoutDecision(t *testing.T) {
	_, set := timeoutFixture(t, 1)
	key := ed25519.PrivateKey(nil)
	_ = set
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	_ = pub
	path := filepath.Join(t.TempDir(), "signer.jsonl")
	g, err := OpenSignerGuard(path, "timeout-test", key)
	if err != nil { t.Fatal(err) }
	first, err := g.SignTimeout(7, 3, "", -1)
	if err != nil { t.Fatal(err) }
	if err := g.Close(); err != nil { t.Fatal(err) }
	g, err = OpenSignerGuard(path, "timeout-test", key)
	if err != nil { t.Fatal(err) }
	defer g.Close()
	second, err := g.SignTimeout(7, 3, "", -1)
	if err != nil { t.Fatal(err) }
	if string(first.Signature) != string(second.Signature) { t.Fatal("retry did not reproduce deterministic signature") }
}


func TestTimeoutCertificateReportsHighestLockAndRejectsConflicts(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	messages := []TimeoutMessage{
		signedTimeoutWithLockProof(t,keys[0],2,"block-A",0,signedLockProof(t,keys,0,"block-A")),
		signedTimeoutWithLockProof(t,keys[1],2,"block-B",1,signedLockProof(t,keys,1,"block-B")),
		signedTimeoutWithLockProof(t,keys[2],2,"block-B",1,signedLockProof(t,keys,1,"block-B")),
	}
	cert, err := BuildTimeoutCertificate(messages,set,"timeout-test",7,2)
	if err != nil { t.Fatal(err) }
	hash, round, err := cert.HighestLock()
	if err != nil { t.Fatal(err) }
	if hash != "block-B" || round != 1 { t.Fatalf("highest lock=%s/%d, want block-B/1",hash,round) }

	messages = append(messages,signedTimeoutWithLockProof(t,keys[3],2,"block-C",1,signedLockProof(t,keys,1,"block-C")))
	if _, err := BuildTimeoutCertificate(messages,set,"timeout-test",7,2); err == nil {
		t.Fatal("conflicting highest locks accepted")
	}
}


func TestSignerGuardRefusesDifferentLockInSameTimeoutDecision(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	key := keys[0]
	path := filepath.Join(t.TempDir(),"signer-lock.jsonl")
	g, err := OpenSignerGuard(path,"timeout-test",key)
	if err != nil { t.Fatal(err) }
	proofA := signedLockProof(t, keys[1:], 0, "block-A")
	if _, err := g.SignTimeoutWithProof(7,3,"block-A",0,proofA,set); err != nil { t.Fatal(err) }
	if err := g.Close(); err != nil { t.Fatal(err) }
	g, err = OpenSignerGuard(path,"timeout-test",key)
	if err != nil { t.Fatal(err) }
	defer g.Close()
	proofB := signedLockProof(t, keys[1:], 0, "block-B")
	if _, err := g.SignTimeoutWithProof(7,3,"block-B",0,proofB,set); err != ErrDoubleSign {
		t.Fatalf("signer changed its timeout lock after restart: %v",err)
	}
}

func TestDurableRecoveryRejectsTimeoutCertificateWithoutMatchingJournalMessages(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	path := filepath.Join(t.TempDir(), "engine.json")
	engine, err := OpenDurableRoundEngine(path, "timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		if _, _, err := engine.AddTimeout(signedTimeout(t, keys[i], 0)); err != nil { t.Fatal(err) }
	}
	state := stateFromEngine(engine.engine)
	if len(state.TimeoutCertificates[0].Messages) != 3 || len(state.Timeouts[0]) != 3 {
		t.Fatal("fixture did not persist a complete timeout quorum")
	}
	// Simulate an internally inconsistent but correctly checksummed durable
	// file: the certificate claims a signer whose timeout is absent from the
	// partial-message journal.
	state.Timeouts[0] = state.Timeouts[0][1:]
	if err := persistDurableState(path, state); err != nil { t.Fatal(err) }
	if _, err := OpenDurableRoundEngine(path, "timeout-test", 7, set); err != ErrDurableState {
		t.Fatalf("expected inconsistent timeout journal to be rejected, got %v", err)
	}
}

func TestDurableRecoveryRejectsMissingCompletedRoundCertificate(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	path := filepath.Join(t.TempDir(), "engine.json")
	engine, err := OpenDurableRoundEngine(path, "timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		if _, _, err := engine.AddTimeout(signedTimeout(t, keys[i], 0)); err != nil { t.Fatal(err) }
	}
	state := stateFromEngine(engine.engine)
	delete(state.TimeoutCertificates, 0)
	if err := persistDurableState(path, state); err != nil { t.Fatal(err) }
	if _, err := OpenDurableRoundEngine(path, "timeout-test", 7, set); err != ErrDurableState {
		t.Fatalf("expected missing completed-round certificate to be rejected, got %v", err)
	}
}

func TestStaleTimeoutMustStillBeAuthenticated(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	engine, err := NewRoundEngine("timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		if _, _, err := engine.AddTimeout(signedTimeout(t, keys[i], 0)); err != nil { t.Fatal(err) }
	}
	stale := signedTimeout(t, keys[3], 0)
	stale.Signature[0] ^= 0xff
	cert, advanced, err := engine.AddTimeout(stale)
	if err == nil || advanced || len(cert.Messages) != 0 {
		t.Fatalf("invalid stale timeout was treated as a completed certificate: cert=%+v advanced=%v err=%v", cert, advanced, err)
	}
}

func TestDurableTimeoutEquivocationEvidenceSurvivesRestart(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	path := filepath.Join(t.TempDir(), "engine.json")
	engine, err := OpenDurableRoundEngine(path, "timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	first := signedTimeout(t, keys[0], 0)
	second := signedTimeoutWithLockProof(t, keys[0], 0, "block-A", 0, signedLockProof(t, keys[1:], 0, "block-A"))
	if _, _, err := engine.AddTimeout(first); err != nil { t.Fatal(err) }
	if _, _, err := engine.AddTimeout(second); err != ErrEquivocation {
		t.Fatalf("expected timeout equivocation, got %v", err)
	}
	evidence := engine.TimeoutEvidence()
	if len(evidence) != 1 || evidence[0].First.LockedHash != "" || evidence[0].Second.LockedHash != "block-A" {
		t.Fatalf("timeout equivocation evidence missing: %+v", evidence)
	}
	reopened, err := OpenDurableRoundEngine(path, "timeout-test", 7, set)
	if err != nil { t.Fatal(err) }
	if got := reopened.TimeoutEvidence(); len(got) != 1 || got[0].Second.LockedHash != "block-A" {
		t.Fatalf("timeout equivocation evidence did not survive restart: %+v", got)
	}
}


func TestTimeoutLockRequiresValidPrevoteQuorumProof(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	withoutProof := TimeoutMessage{ChainID:"timeout-test", Height:7, Round:2, LockedHash:"block-A", LockedRound:1}
	if err := SignTimeout(&withoutProof, keys[0]); err == nil { t.Fatal("timeout with an unproven lock was signed") }
	proof := signedLockProof(t, keys, 1, "block-A")
	msg := signedTimeoutWithLockProof(t, keys[3], 2, "block-A", 1, proof)
	if err := msg.Verify(set, "timeout-test", 7); err != nil { t.Fatalf("valid lock proof rejected: %v", err) }
	msg.LockProof[0].Signature[0] ^= 0xff
	if err := msg.Verify(set, "timeout-test", 7); err == nil { t.Fatal("tampered lock proof accepted") }
}


func TestEquivalentLockProofRetryIsNotTimeoutEquivocation(t *testing.T) {
	keys, set := timeoutFixture(t, 4)
	engine, err := NewRoundEngine("timeout-test",7,set)
	if err != nil { t.Fatal(err) }
	proofA := signedLockProof(t,keys[:3],0,"block-A")
	proofB := signedLockProof(t,[]ed25519.PrivateKey{keys[0],keys[1],keys[3]},0,"block-A")
	first := signedTimeoutWithLockProof(t,keys[3],0,"block-A",0,proofA)
	second := signedTimeoutWithLockProof(t,keys[3],0,"block-A",0,proofB)
	if _,_,err := engine.AddTimeout(first); err != nil { t.Fatal(err) }
	if _,_,err := engine.AddTimeout(second); err != ErrDuplicateVote {
		t.Fatalf("equivalent lock report should be a duplicate, not equivocation: %v",err)
	}
	if len(engine.TimeoutEvidence()) != 0 { t.Fatal("equivalent lock proofs created false equivocation evidence") }
}


func TestDurableTimeoutCertificateRecoversLockProof(t *testing.T) {
	keys, set := timeoutFixture(t,4)
	path := filepath.Join(t.TempDir(),"locked-timeout.json")
	engine, err := OpenDurableRoundEngine(path,"timeout-test",7,set)
	if err != nil { t.Fatal(err) }
	proof := signedLockProof(t,keys[:3],0,"block-A")
	var cert TimeoutCertificate
	for i:=0;i<3;i++ {
		message := signedTimeoutWithLockProof(t,keys[i],0,"block-A",0,proof)
		got,advanced,err := engine.AddTimeout(message)
		if err != nil { t.Fatalf("add locked timeout %d: %v",i,err) }
		if i==2 {
			if !advanced { t.Fatal("locked timeout quorum did not advance") }
			cert=got
		}
	}
	if err:=cert.Verify(set,"timeout-test",7);err!=nil{t.Fatal(err)}
	reopened,err:=OpenDurableRoundEngine(path,"timeout-test",7,set)
	if err!=nil{t.Fatal(err)}
	recovered,ok:=reopened.TimeoutCertificate(0)
	if !ok { t.Fatal("recovered timeout certificate missing") }
	if err:=recovered.Verify(set,"timeout-test",7);err!=nil{t.Fatalf("recovered lock proof invalid: %v",err)}
	if hash,round,err:=recovered.HighestLock();err!=nil||hash!="block-A"||round!=0 {
		t.Fatalf("recovered highest lock=%q/%d err=%v",hash,round,err)
	}
}


func TestTimeoutLockProofCopiesAreDefensive(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	proof:=signedLockProof(t,keys,0,"block-A")
	message:=signedTimeoutWithLockProof(t,keys[3],1,"block-A",0,proof)
	cloned:=cloneTimeoutMessage(message)
	message.LockProof[0].Signature[0]^=0xff
	if err:=cloned.Verify(set,"timeout-test",7);err!=nil{t.Fatalf("clone was affected by source mutation: %v",err)}
	cert,err:=BuildTimeoutCertificate([]TimeoutMessage{cloned,signedTimeout(t,keys[0],1),signedTimeout(t,keys[1],1)},set,"timeout-test",7,1)
	if err!=nil{t.Fatal(err)}
	clonedCert:=cloneTimeoutCertificate(cert)
	mutated:=false
	for i:=range cert.Messages { if len(cert.Messages[i].LockProof)>0 { cert.Messages[i].LockProof[0].BlockHash="tampered"; mutated=true; break } }
	if !mutated { t.Fatal("built timeout certificate lost its lock proof") }
	if err:=clonedCert.Verify(set,"timeout-test",7);err!=nil{t.Fatalf("certificate clone was affected by source mutation: %v",err)}
}


func TestSignerGuardDoesNotJournalInvalidTimeoutLockProof(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	path:=filepath.Join(t.TempDir(),"invalid-lock-proof.jsonl")
	guard,err:=OpenSignerGuard(path,"timeout-test",keys[3])
	if err!=nil{t.Fatal(err)}
	defer guard.Close()
	proofB:=signedLockProof(t,keys[:3],0,"block-B")
	if _,err:=guard.SignTimeoutWithProof(7,2,"block-A",0,proofB,set);err==nil{
		t.Fatal("signer guard accepted proof for a different locked block")
	}
	if _,err:=guard.SignTimeoutWithProof(7,2,"block-B",0,proofB,set);err!=nil{
		t.Fatalf("invalid proof attempt incorrectly reserved signer decision: %v",err)
	}
}


func TestAddTimeoutDoesNotPublishInvalidCertificateCandidate(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	engine,err:=NewRoundEngine("timeout-test",7,set)
	if err!=nil{t.Fatal(err)}
	proofA:=signedLockProof(t,keys,0,"block-A")
	proofB:=signedLockProof(t,keys,0,"block-B")
	if _,_,err:=engine.AddTimeout(signedTimeoutWithLockProof(t,keys[0],0,"block-A",0,proofA));err!=nil{t.Fatal(err)}
	if _,_,err:=engine.AddTimeout(signedTimeoutWithLockProof(t,keys[1],0,"block-B",0,proofB));err!=nil{t.Fatal(err)}
	if _,_,err:=engine.AddTimeout(signedTimeoutWithLockProof(t,keys[2],0,"block-B",0,proofB));err==nil{
		t.Fatal("certificate with conflicting highest lock claims was accepted")
	}
	if got:=len(engine.timeouts[0]);got!=2{t.Fatalf("invalid candidate mutated timeout journal: got %d messages, want 2",got)}
	if engine.Round()!=0{t.Fatalf("invalid candidate advanced round to %d",engine.Round())}
	if _,ok:=engine.timeoutCertificates[0];ok{t.Fatal("invalid candidate published a timeout certificate")}
}

func TestApplyTimeoutCertificateConflictIsAtomic(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	engine,err:=NewRoundEngine("timeout-test",7,set)
	if err!=nil{t.Fatal(err)}
	if _,_,err:=engine.AddTimeout(signedTimeout(t,keys[0],0));err!=nil{t.Fatal(err)}
	proof:=signedLockProof(t,keys,0,"block-A")
	cert,err:=BuildTimeoutCertificate([]TimeoutMessage{
		signedTimeoutWithLockProof(t,keys[0],0,"block-A",0,proof),
		signedTimeout(t,keys[1],0),
		signedTimeout(t,keys[2],0),
	},set,"timeout-test",7,0)
	if err!=nil{t.Fatal(err)}
	if err:=engine.ApplyTimeoutCertificate(cert);err!=ErrEquivocation{
		t.Fatalf("expected conflicting local timeout to be rejected, got %v",err)
	}
	if got:=len(engine.timeouts[0]);got!=1{t.Fatalf("failed certificate partially merged %d messages, want original 1",got)}
	if engine.Round()!=0{t.Fatalf("failed certificate advanced round to %d",engine.Round())}
	if _,ok:=engine.timeoutCertificates[0];ok{t.Fatal("failed certificate was published")}
}


func TestAddTimeoutAtMaximumRoundDoesNotMutateEngine(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	engine,err:=NewRoundEngine("timeout-test",7,set)
	if err!=nil{t.Fatal(err)}
	engine.round=math.MaxUint64
	message:=signedTimeout(t,keys[0],math.MaxUint64)
	if _,_,err:=engine.AddTimeout(message);err!=ErrRoundNotIncreasing{
		t.Fatalf("maximum round should reject timeout advancement, got %v",err)
	}
	if len(engine.timeouts[math.MaxUint64])!=0{t.Fatal("maximum-round rejection mutated timeout journal")}
	if engine.Round()!=math.MaxUint64{t.Fatal("maximum-round rejection changed current round")}
}
