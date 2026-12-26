package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func TestGovernanceTransactionSignsPayloadAndRejectsTampering(t *testing.T) {
	pub,private,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil{t.Fatal(err)}
	payload:=[]byte("protocol-parameter:max-validators=80")
	tx:=Transaction{Nonce:1}
	if err:=tx.SignGovernanceForChain(private,"genesis-governance-test",ActionSubmitProposal,pub,10,payload,1000,2);err!=nil{t.Fatal(err)}
	if err:=tx.Verify();err!=nil{t.Fatal(err)}
	copyTx:=cloneTransactionData(tx)
	copyTx.Payload[0]^=1
	if err:=copyTx.Verify();err!=ErrInvalidSignature{t.Fatalf("tampered proposal payload verification error=%v",err)}
	copyTx=cloneTransactionData(tx)
	copyTx.ChainID="another-chain"
	if err:=copyTx.Verify();err!=ErrInvalidSignature{t.Fatalf("cross-chain replay verification error=%v",err)}
}

func TestGovernanceVoteTransactionValidatesProposalIDAndOption(t *testing.T) {
	_,private,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil{t.Fatal(err)}
	proposalID:=make([]byte,32);proposalID[0]=0x42
	tx:=Transaction{Nonce:1}
	if err:=tx.SignGovernanceForChain(private,"genesis-governance-test",ActionVote,proposalID,1,nil,1000,0);err!=nil{t.Fatal(err)}
	if err:=tx.Verify();err!=nil{t.Fatal(err)}
	tx.Amount=2
	if err:=tx.Verify();err!=ErrInvalidSignature{t.Fatalf("vote option tampering was not detected: %v",err)}
}

func TestGovernanceProposalPayloadSizeIsBounded(t *testing.T) {
	_,private,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil{t.Fatal(err)}
	pub:=private.Public().(ed25519.PublicKey)
	tx:=Transaction{Nonce:1}
	payload:=make([]byte,65537)
	if err:=tx.SignGovernanceForChain(private,"genesis-governance-test",ActionSubmitProposal,pub,10,payload,1000,0);err==nil{t.Fatal("oversized governance payload accepted")}
}
