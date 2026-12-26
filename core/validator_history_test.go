package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestHistoricalValidatorSetFingerprintInheritsAndChangesAtCommittedHeight(t *testing.T){
	pub1,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	pub2,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	chainID:="validator-history-fingerprint"
	policy:=economics.NoIssuancePolicy()
	initial:=[]GenesisValidator{{PublicKey:pub1,Power:3}}
	next:=[]GenesisValidator{{PublicKey:pub1,Power:3},{PublicKey:pub2,Power:2}}
	initialFingerprint,err:=CalculateValidatorSetFingerprint(initial);if err!=nil{t.Fatal(err)}
	nextFingerprint,err:=CalculateValidatorSetFingerprint(next);if err!=nil{t.Fatal(err)}
	ledger,err:=NewLedgerForChainWithEconomicPolicyAndValidators(chainID,map[string]uint64{},policy,initial);if err!=nil{t.Fatal(err)}
	if got:=ledger.validatorSetFingerprintAtHeight(1);got!=initialFingerprint{t.Fatalf("height 1 fingerprint = %s, want %s",got,initialFingerprint)}
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:pub1,NextValidatorSetFingerprint:nextFingerprint,FeePolicy:DefaultFeePolicy()}
	block,err:=producer.Produce(nil,1);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if got:=ledger.validatorSetFingerprintAtHeight(1);got!=initialFingerprint{t.Fatalf("historical height 1 fingerprint changed to %s",got)}
	if got:=ledger.validatorSetFingerprintAtHeight(2);got!=nextFingerprint{t.Fatalf("height 2 fingerprint = %s, want %s",got,nextFingerprint)}
}
