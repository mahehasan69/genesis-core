package core

import (
	"errors"
	"testing"
)

func TestAccountMerkleProofsVerifyForEveryLeafIncludingOddTail(t *testing.T) {
	accounts:=map[string]Account{
		"account-a":{Balance:10,Nonce:1},
		"account-b":{Balance:20,Nonce:2},
		"account-c":{Balance:30,Nonce:3},
		"account-d":{Balance:40,Nonce:4},
		"account-e":{Balance:50,Nonce:5},
	}
	ledger:=NewLedger(map[string]uint64{"account-a":10,"account-b":20,"account-c":30,"account-d":40,"account-e":50})
	root:=ledger.StateRoot()
	for id,account:=range accounts {
		proof,err:=ledger.AccountProof(id)
		if err!=nil { t.Fatalf("proof for %s: %v",id,err) }
		if proof.Account!=account { t.Fatalf("wrong account in proof for %s: %+v",id,proof.Account) }
		if !VerifyAccountProof(root,proof) { t.Fatalf("proof for %s did not verify",id) }
	}
}

func TestAccountMerkleProofRejectsTamperingAndMissingAccounts(t *testing.T) {
	ledger:=NewLedger(map[string]uint64{"alice":100,"bob":200,"carol":300})
	proof,err:=ledger.AccountProof("bob")
	if err!=nil { t.Fatal(err) }
	root:=ledger.StateRoot()
	proof.Account.Balance++
	if VerifyAccountProof(root,proof) { t.Fatal("proof with modified account balance verified") }
	proof,err=ledger.AccountProof("bob")
	if err!=nil { t.Fatal(err) }
	proof.Siblings[0].Hash="00"+proof.Siblings[0].Hash[2:]
	if VerifyAccountProof(root,proof) { t.Fatal("proof with modified sibling verified") }
	if _,err:=ledger.AccountProof("missing");!errors.Is(err,ErrAccountProofNotFound) { t.Fatalf("expected missing account proof error, got %v",err) }
}

func TestEmptyAccountMerkleRootIsDeterministic(t *testing.T) {
	a:=NewLedger(nil)
	b:=NewLedger(map[string]uint64{})
	if a.StateRoot()=="" || a.StateRoot()!=b.StateRoot() { t.Fatal("empty account root is not deterministic") }
	if _,err:=a.AccountProof("missing");!errors.Is(err,ErrAccountProofNotFound) { t.Fatalf("unexpected empty account proof error: %v",err) }
}
