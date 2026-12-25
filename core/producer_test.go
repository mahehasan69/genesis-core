package core

import (
	"crypto/ed25519"
	"path/filepath"
	"testing"
)

func TestBlockProducerBuildsAndAppliesCandidate(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),map[string]uint64{AccountID(pub):100})
	if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:25,Nonce:1}
	if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,Limits:BlockProductionLimits{MaxTransactions:2,MaxResourceUnits:1000,MaxEncodedBytes:4096}}
	block,err:=producer.Produce([]Transaction{tx},1);if err!=nil{t.Fatal(err)}
	if block.Height!=1||block.PreviousHash!=ledger.Blocks()[0].Hash||!block.VerifyHash(){t.Fatal("invalid candidate block")}
	if ledger.Height()!=0{t.Fatal("producer must not commit blocks")}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if ledger.Account(AccountID(recipient)).Balance!=25{t.Fatal("applied block state is incorrect")}
}

func TestBlockProducerRejectsNonceGapAndLimits(t *testing.T) {
	pub,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ledger,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),map[string]uint64{AccountID(pub):100})
	if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:recipient,Amount:1,Nonce:2}
	if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger}
	if _,err:=producer.Produce([]Transaction{tx},1);err!=ErrBlockProductionNonce{t.Fatalf("expected nonce gap rejection, got %v",err)}
	tx.Nonce=1
	if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
	producer.Limits.MaxTransactions=0
	producer.Limits.MaxEncodedBytes=1
	if _,err:=producer.Produce([]Transaction{tx},1);err!=ErrBlockProductionLimit{t.Fatalf("expected byte limit rejection, got %v",err)}
	if _,err:=producer.Produce([]Transaction{tx},-1);err!=ErrInvalidBlockTimestamp{t.Fatalf("expected timestamp rejection, got %v",err)}
}
