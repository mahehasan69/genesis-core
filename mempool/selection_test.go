package mempool

import (
	"crypto/ed25519"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func TestSelectCandidatesPrioritizesTipsAndPreservesNonceOrder(t *testing.T) {
	pubA,privA,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	pubB,privB,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	pool,err:=New(10,nil);if err!=nil{t.Fatal(err)}
	makeFeeTx:=func(key ed25519.PrivateKey,nonce,tip uint64)core.Transaction{
		tx:=core.Transaction{Recipient:recipient,Amount:1,Nonce:nonce}
		if err:=tx.SignFeeAware(key,20,tip);err!=nil{t.Fatal(err)}
		return tx
	}
	a1:=makeFeeTx(privA,1,1)
	a2:=makeFeeTx(privA,2,9)
	b1:=makeFeeTx(privB,1,5)
	for _,tx:=range []core.Transaction{a1,a2,b1}{if err:=pool.Add(tx);err!=nil{t.Fatal(err)}}
	accounts:=map[string]core.Account{
		core.AccountID(pubA):{Balance:1000},
		core.AccountID(pubB):{Balance:1000},
	}
	result,err:=pool.SelectCandidates(func(id string)core.Account{return accounts[id]},core.FeePolicy{BaseFeePerUnit:1,RequireFeeAware:true},SelectionLimits{MaxTransactions:3})
	if err!=nil{t.Fatal(err)}
	if len(result.Transactions)!=3{t.Fatalf("selected %d",len(result.Transactions))}
	if result.Transactions[0].ID()!=b1.ID(){t.Fatal("highest available tip was not selected first")}
	if result.Transactions[1].ID()!=a1.ID()||result.Transactions[2].ID()!=a2.ID(){t.Fatal("sender nonce order was not preserved")}
}

func TestSelectCandidatesEnforcesLimitsAndBalance(t *testing.T) {
	_,priv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	recipient,_,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	pool,err:=New(4,nil);if err!=nil{t.Fatal(err)}
	for nonce:=uint64(1);nonce<=2;nonce++{
		tx:=core.Transaction{Recipient:recipient,Amount:4,Nonce:nonce}
		if err:=tx.Sign(priv);err!=nil{t.Fatal(err)}
		if err:=pool.Add(tx);err!=nil{t.Fatal(err)}
	}
	result,err:=pool.SelectCandidates(func(string)core.Account{return core.Account{Balance:5}},core.FeePolicy{},SelectionLimits{MaxTransactions:4})
	if err!=nil{t.Fatal(err)}
	if len(result.Transactions)!=1||result.Transactions[0].Nonce!=1{t.Fatalf("unexpected selection: %+v",result.Transactions)}
	if result.TotalResourceUnits!=core.EstimateResourceUnits(result.Transactions[0])||result.EncodedBytes<=0{t.Fatal("selection accounting is incorrect")}
}

func TestSelectCandidatesReservesGovernanceProposalDeposit(t *testing.T) {
	pub,private,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	pool,err:=New(4,nil);if err!=nil{t.Fatal(err)}
	tx:=core.Transaction{Nonce:1}
	if err:=tx.SignGovernanceForChain(private,"governance-pool-test",core.ActionSubmitProposal,pub,10,[]byte("proposal"),1000,0);err!=nil{t.Fatal(err)}
	if err:=pool.Add(tx);err!=nil{t.Fatal(err)}
	policy:=core.DefaultFeePolicy()
	quote,err:=policy.Quote(tx,core.EstimateResourceUnits(tx));if err!=nil{t.Fatal(err)}
	withoutDeposit:=core.Account{Balance:quote.EstimatedFee}
	result,err:=pool.SelectCandidates(func(string)core.Account{return withoutDeposit},policy,SelectionLimits{MaxTransactions:1})
	if err!=nil{t.Fatal(err)}
	if len(result.Transactions)!=0{t.Fatal("proposal selected without its deposit balance")}
	withDeposit:=core.Account{Balance:quote.EstimatedFee+10}
	result,err=pool.SelectCandidates(func(string)core.Account{return withDeposit},policy,SelectionLimits{MaxTransactions:1})
	if err!=nil{t.Fatal(err)}
	if len(result.Transactions)!=1||result.Transactions[0].ID()!=tx.ID(){t.Fatal("funded governance proposal was not selected")}
}
