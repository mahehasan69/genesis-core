package core

import (
	"crypto/ed25519"
	"path/filepath"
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
