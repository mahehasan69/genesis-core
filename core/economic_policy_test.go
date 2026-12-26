package core

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestBoltLedgerUsesGenesisUnbondingPolicyAcrossRestart(t *testing.T) {
	ownerPub,ownerPriv,validatorPub,_:=economicTestKeys(t)
	chainID:="genesis-custom-unbonding"
	genesis:=map[string]uint64{AccountID(ownerPub):10_000}
	policy:=economics.NoIssuancePolicy()
	policy.UnbondingBlocks=2
	path:=filepath.Join(t.TempDir(),"ledger.db")
	ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,"",genesis,policy)
	if err!=nil{t.Fatal(err)}
	producer:=func(txs ...Transaction) {
		t.Helper()
		block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce(txs,int64(ledger.Height()+1))
		if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	}
	bond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	producer(bond)
	unbond:=Transaction{Recipient:validatorPub,Amount:40,Nonce:2}
	if err:=unbond.SignEconomicForChain(ownerPriv,chainID,ActionUnbond,1000,0);err!=nil{t.Fatal(err)}
	producer(unbond)
	if err:=ledger.Close();err!=nil{t.Fatal(err)}

	ledger,err=OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,"",genesis,policy)
	if err!=nil{t.Fatal(err)}
	defer ledger.Close()
	if ledger.Height()!=2{t.Fatalf("recovered height=%d",ledger.Height())}
	producerAfterRestart:=func(txs ...Transaction) {
		t.Helper()
		block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce(txs,int64(ledger.Height()+1))
		if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	}
	producerAfterRestart()
	withdraw:=Transaction{Recipient:validatorPub,Amount:40,Nonce:3}
	if err:=withdraw.SignEconomicForChain(ownerPriv,chainID,ActionWithdraw,1000,0);err!=nil{t.Fatal(err)}
	producerAfterRestart(withdraw)
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)}
	if !summary.InvariantValid||summary.BondedSupply!=60||summary.UnbondingSupply!=0{t.Fatalf("unexpected recovered economic supply: %+v",summary)}
}

func TestCanonicalLedgerRejectsUnintegratedBlockRewards(t *testing.T) {
	policy:=economics.NoIssuancePolicy()
	policy.BlockReward=1
	policy.MaxSupply=1000
	if _,err:=NewLedgerForChainWithEconomicPolicy("genesis-reward-test",map[string]uint64{"alice":100},policy);err!=ErrEconomicRewardsNotIntegrated{
		t.Fatalf("unintegrated block rewards were not rejected: %v",err)
	}
}

func TestJSONAndBoltRejectDifferentPersistedEconomicPolicy(t *testing.T){
	genesis:=map[string]uint64{"alice":100}
	policy:=economics.NoIssuancePolicy();policy.UnbondingBlocks=7
	other:=policy;other.UnbondingBlocks=8
	for _,backend:=range []string{"json","bolt"}{
		t.Run(backend,func(t *testing.T){
			path:=filepath.Join(t.TempDir(),"ledger.db")
			if backend=="json"{
				if _,err:=OpenPersistentLedgerForGenesisWithPolicy(path,"policy-binding",strings.Repeat("b",64),genesis,policy);err!=nil{t.Fatal(err)}
				if _,err:=OpenPersistentLedgerForGenesisWithPolicy(path,"policy-binding",strings.Repeat("b",64),genesis,other);err==nil{t.Fatal("JSON ledger reopened with a different economic policy")}
			}else{
				ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,"policy-binding",strings.Repeat("b",64),genesis,policy);if err!=nil{t.Fatal(err)}
				if err:=ledger.Close();err!=nil{t.Fatal(err)}
				if _,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,"policy-binding",strings.Repeat("b",64),genesis,other);err==nil{t.Fatal("bbolt ledger reopened with a different economic policy")}
			}
		})
	}
}

func TestJSONLedgerUsesGenesisUnbondingPolicyAcrossRestart(t *testing.T) {
	ownerPub,ownerPriv,validatorPub,_:=economicTestKeys(t)
	chainID:="genesis-json-custom-unbonding"
	genesis:=map[string]uint64{AccountID(ownerPub):10_000}
	policy:=economics.NoIssuancePolicy()
	policy.UnbondingBlocks=2
	path:=filepath.Join(t.TempDir(),"ledger.json")
	ledger,err:=OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesis,policy)
	if err!=nil{t.Fatal(err)}
	produce:=func(txs ...Transaction){
		t.Helper()
		block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce(txs,int64(ledger.Height()+1))
		if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	}
	bond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	produce(bond)
	unbond:=Transaction{Recipient:validatorPub,Amount:40,Nonce:2}
	if err:=unbond.SignEconomicForChain(ownerPriv,chainID,ActionUnbond,1000,0);err!=nil{t.Fatal(err)}
	produce(unbond)
	ledger,err=OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesis,policy)
	if err!=nil{t.Fatal(err)}
	produceAfterRestart:=func(txs ...Transaction){
		t.Helper()
		block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce(txs,int64(ledger.Height()+1))
		if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	}
	produceAfterRestart()
	withdraw:=Transaction{Recipient:validatorPub,Amount:40,Nonce:3}
	if err:=withdraw.SignEconomicForChain(ownerPriv,chainID,ActionWithdraw,1000,0);err!=nil{t.Fatal(err)}
	produceAfterRestart(withdraw)
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)}
	if !summary.InvariantValid||summary.BondedSupply!=60||summary.UnbondingSupply!=0{t.Fatalf("unexpected JSON economic supply: %+v",summary)}
}
