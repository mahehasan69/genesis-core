package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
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

func TestPersistentBackendsBindGenesisValidatorSet(t *testing.T){
	pubA,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	pubB,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	setA:=[]GenesisValidator{{PublicKey:pubA,Power:3}}
	setB:=[]GenesisValidator{{PublicKey:pubB,Power:3}}
	policy:=economics.NoIssuancePolicy()
	t.Run("json",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.json")
		ledger,err:=OpenPersistentLedgerForGenesisWithPolicyAndValidators(path,"validator-binding","",nil,policy,setA);if err!=nil{t.Fatal(err)}
		if _,err=OpenPersistentLedgerForGenesisWithPolicyAndValidators(path,"validator-binding","",nil,policy,setB);!errors.Is(err,ErrGenesisMismatch){t.Fatalf("JSON ledger accepted a different genesis validator set: %v",err)}
		reopened,err:=OpenPersistentLedgerForGenesisWithPolicyAndValidators(path,"validator-binding","",nil,policy,setA);if err!=nil{t.Fatal(err)}
		_ = ledger;_ = reopened
	})
	t.Run("bbolt",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.db")
		ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,"validator-binding","",nil,policy,setA);if err!=nil{t.Fatal(err)}
		if err=ledger.Close();err!=nil{t.Fatal(err)}
		if _,err=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,"validator-binding","",nil,policy,setB);!errors.Is(err,ErrGenesisMismatch){t.Fatalf("bbolt ledger accepted a different genesis validator set: %v",err)}
		reopened,err:=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,"validator-binding","",nil,policy,setA);if err!=nil{t.Fatal(err)}
		_ = reopened.Close()
	})
}
