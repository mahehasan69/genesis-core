package consensus

import (
	"sync"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func durableFixture(t *testing.T, path string) (*DurableRoundEngine, []ed25519.PrivateKey, []Validator, *ValidatorSet) {
	t.Helper()
	engine, keys, validators := makeEngine(t)
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	durable, err := OpenDurableRoundEngine(path, "genesis-dev", 7, set)
	if err != nil { t.Fatal(err) }
	_ = engine
	return durable, keys, validators, set
}

func TestDurableEngineRecoversProposalVotesAndLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "consensus", "state.json")
	d, keys, _, set := durableFixture(t, path)
	p := proposalForRound(t, keys, func() []Validator { v:=make([]Validator,len(keys)); for i,k:=range keys { v[i]=Validator{PublicKey:k.Public().(ed25519.PublicKey),Power:1} }; return v }(), 0, "block-durable")
	if err := d.AcceptProposal(p, func(string) error { return nil }); err != nil { t.Fatal(err) }
	for i:=0;i<3;i++ {
		if _,err:=d.AddVote(makeVote(t,keys[i],0,Prevote,"block-durable"));err!=nil{t.Fatal(err)}
	}
	for i:=0;i<2;i++ {
		if _,err:=d.AddVote(makeVote(t,keys[i],0,Precommit,"block-durable"));err!=nil{t.Fatal(err)}
	}
	recovered,err:=OpenDurableRoundEngine(path,"genesis-dev",7,set)
	if err!=nil{t.Fatal(err)}
	snap:=recovered.Snapshot()
	if snap.LockedHash!="block-durable" || snap.CommittedHash!="" { t.Fatalf("unexpected recovered safety state: %+v",snap) }
	if _,err=recovered.AddVote(makeVote(t,keys[2],0,Precommit,"block-durable"));err!=nil{t.Fatal(err)}
	if recovered.Snapshot().CommittedHash!="block-durable"{t.Fatal("recovered precommit votes did not complete commit")}
	if err := recovered.ReconcileCommittedBlock(7, "block-durable"); err != nil { t.Fatalf("matching canonical ledger tip rejected: %v", err) }
	if err := recovered.ReconcileCommittedBlock(7, "different-block"); !errors.Is(err, ErrCommitMismatch) { t.Fatalf("canonical mismatch not detected: %v", err) }
	if err := recovered.ReconcileCommittedBlock(8, "block-durable"); !errors.Is(err, ErrCommitMismatch) { t.Fatalf("canonical height mismatch not detected: %v", err) }
}

func TestDurableEnginePersistsEquivocationEvidence(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state.json")
	d,keys,validators,set:=durableFixture(t,path)
	proposal:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=d.AcceptProposal(proposal,func(string)error{return nil});err!=nil{t.Fatal(err)}
	first:=makeVote(t,keys[0],0,Prevote,"block-A")
	if _,err:=d.AddVote(first);err!=nil{t.Fatal(err)}
	second:=makeVote(t,keys[0],0,Prevote,"block-B")
	if _,err:=d.AddVote(second);!errors.Is(err,ErrEquivocation){t.Fatalf("expected equivocation, got %v",err)}
	recovered,err:=OpenDurableRoundEngine(path,"genesis-dev",7,set)
	if err!=nil{t.Fatal(err)}
	evidence:=recovered.Evidence()
	if len(evidence)!=1 || evidence[0].First.BlockHash!="block-A" || evidence[0].Second.BlockHash!="block-B"{t.Fatalf("evidence not recovered: %+v",evidence)}
}

func TestDurableEngineRejectsCorruptStateAndWrongValidatorSet(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state.json")
	d,_,validators,set:=durableFixture(t,path)
	_ = d
	data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	data[len(data)/2]^=1
	if err=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	if _,err=OpenDurableRoundEngine(path,"genesis-dev",7,set);!errors.Is(err,ErrDurableState){t.Fatalf("expected corrupt state rejection, got %v",err)}
	other:=append([]Validator(nil),validators...)
	other[0].Power++
	otherSet,err:=NewValidatorSet(other);if err!=nil{t.Fatal(err)}
	if err=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	if _,err=OpenDurableRoundEngine(path,"genesis-dev",7,otherSet);!errors.Is(err,ErrDurableState){t.Fatalf("expected validator mismatch, got %v",err)}
}

func TestDurableEngineDoesNotPublishWhenPersistenceFails(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state.json")
	d,keys,validators,_:=durableFixture(t,path)
	proposal:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=d.AcceptProposal(proposal,func(string)error{return nil});err!=nil{t.Fatal(err)}
	if err:=os.Remove(path);err!=nil{t.Fatal(err)}
	if err:=os.Mkdir(path,0700);err!=nil{t.Fatal(err)}
	before:=d.Snapshot()
	if _,err:=d.AddVote(makeVote(t,keys[0],0,Prevote,"block-A"));err==nil{t.Fatal("expected persistence failure")}
	after:=d.Snapshot()
	if before!=after{t.Fatalf("failed durable write changed live state: before=%+v after=%+v",before,after)}
	if _,err:=d.AddVote(makeVote(t,keys[1],0,Prevote,"block-A"));!errors.Is(err,ErrDurableUnavailable){t.Fatalf("engine did not fail closed after storage error: %v",err)}
}

func TestDurableEnginePersistsCertifiedRoundAdvanceAndRejectsWrongContext(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state.json")
	d,keys,_,set:=durableFixture(t,path)
	for i:=0;i<3;i++ {
		_,advanced,err:=d.AddTimeout(makeTimeout(t,keys[i],0))
		if err!=nil { t.Fatal(err) }
		if advanced != (i==2) { t.Fatalf("timeout advancement at signer %d: %v",i,advanced) }
	}
	recovered,err:=OpenDurableRoundEngine(path,"genesis-dev",7,set)
	if err!=nil{t.Fatal(err)}
	if got:=recovered.Snapshot().Round;got!=1{t.Fatalf("certified round not recovered: %d",got)}
	if _,err=OpenDurableRoundEngine(path,"another-chain",7,set);!errors.Is(err,ErrDurableState){t.Fatalf("wrong chain accepted: %v",err)}
	if _,err=OpenDurableRoundEngine(path,"genesis-dev",8,set);!errors.Is(err,ErrDurableState){t.Fatalf("wrong height accepted: %v",err)}
}

func TestDurableEngineRejectsInvalidVoteWithoutPersisting(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"state.json")
	d,keys,validators,set:=durableFixture(t,path)
	p:=proposalForRound(t,keys,validators,0,"block-A")
	if err:=d.AcceptProposal(p,func(string)error{return nil});err!=nil{t.Fatal(err)}
	before:=d.Snapshot()
	if _,err:=d.AddVote(makeVote(t,keys[0],0,Prevote,"block-B"));!errors.Is(err,ErrInvalidProposal){t.Fatalf("expected invalid proposal vote rejection, got %v",err)}
	recovered,err:=OpenDurableRoundEngine(path,"genesis-dev",7,set)
	if err!=nil{t.Fatal(err)}
	if recovered.Snapshot()!=before{t.Fatal("rejected vote changed durable state")}
}


func TestDurableEngineConcurrentVotesAndRepeatedRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	d, keys, validators, set := durableFixture(t, path)
	proposal := proposalForRound(t, keys, validators, 0, "block-concurrent")
	if err := d.AcceptProposal(proposal, func(string) error { return nil }); err != nil { t.Fatal(err) }

	var wg sync.WaitGroup
	errs := make(chan error, len(keys))
	for i := range keys {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := d.AddVote(makeVote(t, keys[i], 0, Prevote, "block-concurrent"))
			if err != nil && !errors.Is(err, ErrDuplicateVote) { errs <- err }
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs { t.Errorf("concurrent vote failed: %v", err) }
	if d.Snapshot().LockedHash != "block-concurrent" { t.Fatal("concurrent quorum did not lock block") }

	for i := 0; i < 5; i++ {
		reopened, err := OpenDurableRoundEngine(path, "genesis-dev", 7, set)
		if err != nil { t.Fatalf("recovery iteration %d: %v", i, err) }
		if reopened.Snapshot().LockedHash != "block-concurrent" { t.Fatalf("iteration %d lost lock", i) }
	}
}


func TestDurableEngineAmbiguousPostRenameFailureRequiresRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	d, keys, validators, set := durableFixture(t, path)
	proposal := proposalForRound(t, keys, validators, 0, "block-post-rename")
	if err := d.AcceptProposal(proposal, func(string) error { return nil }); err != nil { t.Fatal(err) }
	before := d.Snapshot()
	injected := errors.New("simulated directory sync failure after rename")
	d.persist = func(path string, state durableEngineState) error {
		if err := persistDurableState(path, state); err != nil { return err }
		return injected
	}
	if _, err := d.AddVote(makeVote(t, keys[0], 0, Prevote, "block-post-rename")); !errors.Is(err, injected) {
		t.Fatalf("expected injected post-rename error, got %v", err)
	}
	if d.Snapshot() != before { t.Fatal("failed operation was published in memory") }
	if _, err := d.AddVote(makeVote(t, keys[1], 0, Prevote, "block-post-rename")); !errors.Is(err, ErrDurableUnavailable) {
		t.Fatalf("engine allowed transition after ambiguous write: %v", err)
	}
	recovered, err := OpenDurableRoundEngine(path, "genesis-dev", 7, set)
	if err != nil { t.Fatalf("recovery from renamed state failed: %v", err) }
	if got := recovered.Snapshot(); got.LockedHash != "" {
		t.Fatalf("single persisted prevote unexpectedly formed lock: %+v", got)
	}
}

func TestDurableEngineReconstructsCommitCertificateAfterRestart(t *testing.T) {
	keys,set:=timeoutFixture(t,4)
	path:=filepath.Join(t.TempDir(),"commit-engine.json")
	engine,err:=OpenDurableRoundEngine(path,"durable-cert-test",1,set);if err!=nil{t.Fatal(err)}
	blockHash:=strings.Repeat("a",64)
	proposer:=set.Proposer(1,0)
	var proposerKey ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerKey=key}}
	if proposerKey==nil{t.Fatal("proposer key not found")}
	proposal:=Proposal{ChainID:"durable-cert-test",Height:1,Round:0,BlockHash:blockHash,ValidRound:-1}
	if err:=SignProposal(&proposal,proposerKey);err!=nil{t.Fatal(err)}
	if err:=engine.AcceptProposal(proposal,func(string)error{return nil});err!=nil{t.Fatal(err)}
	for i:=0;i<3;i++{
		vote:=Vote{ChainID:"durable-cert-test",Height:1,Round:0,Step:Prevote,BlockHash:blockHash}
		if err:=SignVote(&vote,keys[i]);err!=nil{t.Fatal(err)}
		if _,err:=engine.AddVote(vote);err!=nil{t.Fatal(err)}
	}
	for i:=0;i<3;i++{
		vote:=Vote{ChainID:"durable-cert-test",Height:1,Round:0,Step:Precommit,BlockHash:blockHash}
		if err:=SignVote(&vote,keys[i]);err!=nil{t.Fatal(err)}
		action,err:=engine.AddVote(vote);if err!=nil{t.Fatal(err)}
		if i==2 && (action.Kind!=ActionCommit || action.BlockHash!=blockHash){t.Fatalf("commit quorum did not finalize: %+v",action)}
	}
	certificate,err:=engine.CommitCertificate();if err!=nil{t.Fatal(err)}
	if err:=certificate.Verify(set);err!=nil{t.Fatal(err)}
	before,err:=certificate.Digest();if err!=nil{t.Fatal(err)}
	reopened,err:=OpenDurableRoundEngine(path,"durable-cert-test",1,set);if err!=nil{t.Fatal(err)}
	afterCert,err:=reopened.CommitCertificate();if err!=nil{t.Fatal(err)}
	if err:=afterCert.Verify(set);err!=nil{t.Fatal(err)}
	after,err:=afterCert.Digest();if err!=nil{t.Fatal(err)}
	if before!=after{t.Fatal("recovered durable certificate changed digest")}
}


func TestDurableEngineRecoversNilVotesWithoutInventingCommit(t *testing.T) {
	_, keys, validators := makeEngine(t)
	set, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }
	path := filepath.Join(t.TempDir(), "nil-votes.json")
	engine, err := OpenDurableRoundEngine(path, "genesis-dev", 7, set)
	if err != nil { t.Fatal(err) }
	for i := 0; i < 3; i++ {
		v := Vote{ChainID:"genesis-dev", Height:7, Round:0, Step:Prevote}
		if err := SignVote(&v, keys[i]); err != nil { t.Fatal(err) }
		action, err := engine.AddVote(v)
		if err != nil { t.Fatalf("persist nil prevote: %v", err) }
		if i == 2 && (action.Kind != ActionPrecommit || action.BlockHash != "") {
			t.Fatalf("unexpected nil prevote quorum action: %+v", action)
		}
	}
	for i := 0; i < 3; i++ {
		v := Vote{ChainID:"genesis-dev", Height:7, Round:0, Step:Precommit}
		if err := SignVote(&v, keys[i]); err != nil { t.Fatal(err) }
		action, err := engine.AddVote(v)
		if err != nil { t.Fatalf("persist nil precommit: %v", err) }
		if action.Kind != ActionNone { t.Fatalf("nil precommit unexpectedly committed: %+v", action) }
	}
	recovered, err := OpenDurableRoundEngine(path, "genesis-dev", 7, set)
	if err != nil { t.Fatalf("recover durable nil votes: %v", err) }
	snapshot := recovered.Snapshot()
	if snapshot.CommittedHash != "" || snapshot.LockedHash != "" || snapshot.Round != 0 {
		t.Fatalf("nil votes changed durable safety state: %+v", snapshot)
	}
}
