package consensus

import (
 "crypto/ed25519"
 "crypto/rand"
 "errors"
 "os"
 "path/filepath"
 "testing"
)

func newGuardTestKey(t *testing.T) ed25519.PrivateKey {
 t.Helper();_,key,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};return key
}

func TestSignerGuardPersistsAndRejectsDoubleSignAfterRestart(t *testing.T){
 path:=filepath.Join(t.TempDir(),"validator.wal");key:=newGuardTestKey(t)
 guard,err:=OpenSignerGuard(path,"genesis-test",key);if err!=nil{t.Fatal(err)}
 first,err:=guard.SignVote(9,2,Prevote,"block-A");if err!=nil{t.Fatal(err)};if err=guard.Close();err!=nil{t.Fatal(err)}
 recovered,err:=OpenSignerGuard(path,"genesis-test",key);if err!=nil{t.Fatal(err)};defer recovered.Close()
 retry,err:=recovered.SignVote(9,2,Prevote,"block-A");if err!=nil{t.Fatal(err)}
 if string(first.Signature)!=string(retry.Signature){t.Fatal("exact retry changed deterministic signature")}
 if _,err=recovered.SignVote(9,2,Prevote,"block-B");!errors.Is(err,ErrDoubleSign){t.Fatalf("expected double-sign rejection, got %v",err)}
}

func TestSignerGuardSeparatesHeightRoundAndStep(t *testing.T){
 g,err:=OpenSignerGuard(filepath.Join(t.TempDir(),"v.wal"),"genesis-test",newGuardTestKey(t));if err!=nil{t.Fatal(err)};defer g.Close()
 for _,x:=range []struct{h,r uint64;s Step}{{10,1,Prevote},{10,1,Precommit},{10,2,Prevote},{11,1,Prevote}}{if _,err:=g.SignVote(x.h,x.r,x.s,"block-A");err!=nil{t.Fatal(err)}}
}

func TestSignerGuardFailsClosedOnCorruptJournal(t *testing.T){
 path:=filepath.Join(t.TempDir(),"v.wal");if err:=os.WriteFile(path,[]byte("{broken\\n"),0600);err!=nil{t.Fatal(err)}
 if _,err:=OpenSignerGuard(path,"genesis-test",newGuardTestKey(t));err==nil{t.Fatal("expected corrupt journal rejection")}
}

func TestSignerGuardRejectsDifferentValidator(t *testing.T){
 path:=filepath.Join(t.TempDir(),"v.wal");g,err:=OpenSignerGuard(path,"genesis-test",newGuardTestKey(t));if err!=nil{t.Fatal(err)}
 if _,err=g.SignVote(1,0,Prevote,"block-A");err!=nil{t.Fatal(err)};g.Close()
 if _,err=OpenSignerGuard(path,"genesis-test",newGuardTestKey(t));err==nil{t.Fatal("expected validator identity mismatch")}
}

func TestSignerGuardCloseIsIdempotent(t *testing.T){
 g,err:=OpenSignerGuard(filepath.Join(t.TempDir(),"v.wal"),"genesis-test",newGuardTestKey(t));if err!=nil{t.Fatal(err)}
 if err=g.Close();err!=nil{t.Fatal(err)};if err=g.Close();err!=nil{t.Fatal(err)}
 if _,err=g.SignVote(1,0,Prevote,"block-A");!errors.Is(err,ErrSignerClosed){t.Fatalf("expected closed error, got %v",err)}
}

func TestSignerGuardPersistsNilVoteDecisionAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nil-vote.wal")
	key := newGuardTestKey(t)
	g, err := OpenSignerGuard(path, "genesis-test", key)
	if err != nil { t.Fatal(err) }
	first, err := g.SignVote(12, 3, Prevote, "")
	if err != nil { t.Fatalf("sign nil prevote: %v", err) }
	firstPrecommit, err := g.SignVote(12, 3, Precommit, "")
	if err != nil { t.Fatalf("sign nil precommit: %v", err) }
	if first.BlockHash != "" || firstPrecommit.BlockHash != "" { t.Fatal("nil vote unexpectedly contains a block hash") }
	if err = g.Close(); err != nil { t.Fatal(err) }
	recovered, err := OpenSignerGuard(path, "genesis-test", key)
	if err != nil { t.Fatalf("recover nil vote decision: %v", err) }
	defer recovered.Close()
	retry, err := recovered.SignVote(12, 3, Prevote, "")
	if err != nil { t.Fatalf("retry nil prevote: %v", err) }
	retryPrecommit, err := recovered.SignVote(12, 3, Precommit, "")
	if err != nil { t.Fatalf("retry nil precommit: %v", err) }
	if string(first.Signature) != string(retry.Signature) || string(firstPrecommit.Signature) != string(retryPrecommit.Signature) {
		t.Fatal("nil vote retry changed deterministic signature")
	}
	if _, err = recovered.SignVote(12, 3, Prevote, "block-A"); !errors.Is(err, ErrDoubleSign) {
		t.Fatalf("expected conflicting non-nil vote rejection, got %v", err)
	}
}


func TestSignerGuardPreventsProposalDoubleSignAcrossRestart(t *testing.T) {
	keys,set:=proposalFixture(t)
	proposer:=set.Proposer(7,0)
	var proposerKey ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerKey=key;break}}
	if proposerKey==nil{t.Fatal("proposer key not found")}
	path:=filepath.Join(t.TempDir(),"proposal-signer.wal")
	guard,err:=OpenSignerGuard(path,"proposal-signature-test",proposerKey)
	if err!=nil{t.Fatal(err)}
	first:=proposalForRoundZero(t,keys,set,"block-A")
	// Re-sign through the guard; the returned signature is exposed only after fsync.
	first.Signature=nil
	if err:=guard.SignProposalDecision(&first);err!=nil{t.Fatal(err)}
	firstSignature:=append([]byte(nil),first.Signature...)
	if err:=guard.Close();err!=nil{t.Fatal(err)}
	guard,err=OpenSignerGuard(path,"proposal-signature-test",proposerKey)
	if err!=nil{t.Fatal(err)}
	defer guard.Close()
	retry:=proposalForRoundZero(t,keys,set,"block-A")
	if err:=guard.SignProposalDecision(&retry);err!=nil{t.Fatal(err)}
	if string(firstSignature)!=string(retry.Signature){t.Fatal("exact proposal retry changed signature")}
	conflict:=proposalForRoundZero(t,keys,set,"block-B")
	if err:=guard.SignProposalDecision(&conflict);!errors.Is(err,ErrDoubleSign){
		t.Fatalf("proposer signed a conflicting block in the same round: %v",err)
	}
}

func TestSignerGuardDoesNotReserveInvalidProposalDecision(t *testing.T) {
	keys,set:=proposalFixture(t)
	proposer:=set.Proposer(7,0)
	var proposerKey ed25519.PrivateKey
	for _,key:=range keys{if string(key.Public().(ed25519.PublicKey))==string(proposer.PublicKey){proposerKey=key;break}}
	guard,err:=OpenSignerGuard(filepath.Join(t.TempDir(),"invalid-proposal.wal"),"proposal-signature-test",proposerKey)
	if err!=nil{t.Fatal(err)}
	defer guard.Close()
	invalid:=Proposal{ChainID:"proposal-signature-test",Height:7,Round:0,ValidRound:-1}
	if err:=guard.SignProposalDecision(&invalid);err==nil{t.Fatal("invalid proposal was signed")}
	valid:=proposalForRoundZero(t,keys,set,"block-A")
	if err:=guard.SignProposalDecision(&valid);err!=nil{t.Fatalf("invalid proposal reserved signing slot: %v",err)}
}
