package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/economics"
)

func TestCanonicalBlockExecutionAppliesDoubleSignSlashing(t *testing.T){
	validatorPub,validatorPriv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	reporterPub,reporterPriv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	chainID:="genesis-slashing-integration"
	policy:=economics.NoIssuancePolicy();policy.SlashDoubleSignPPM=500000;policy.SlashBurnPPM=200000
	allocations:=map[string]uint64{AccountID(validatorPub):10000,AccountID(reporterPub):10000}
	ledger,err:=NewLedgerForChainWithEconomicPolicy(chainID,allocations,policy);if err!=nil{t.Fatal(err)}
	bond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(validatorPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:validatorPub,FeePolicy:DefaultFeePolicy()}
	block,err:=producer.Produce([]Transaction{bond},1);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	makeVote:=func(hash string)consensus.Vote{
		vote:=consensus.Vote{ChainID:chainID,Height:1,Round:0,Step:consensus.Precommit,BlockHash:hash}
		if err:=consensus.SignVote(&vote,validatorPriv);err!=nil{t.Fatal(err)}
		return vote
	}
	first,second:=makeVote("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),makeVote("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	evidence:=economics.DoubleSignEvidence{
		First:economics.SignedVoteEvidence{ChainID:first.ChainID,Height:first.Height,Round:first.Round,Step:uint8(first.Step),BlockHash:first.BlockHash,ValidatorPublicKey:first.ValidatorPublicKey,Signature:first.Signature},
		Second:economics.SignedVoteEvidence{ChainID:second.ChainID,Height:second.Height,Round:second.Round,Step:uint8(second.Step),BlockHash:second.BlockHash,ValidatorPublicKey:second.ValidatorPublicKey,Signature:second.Signature},
	}
	balanceBeforeReport:=ledger.Account(AccountID(validatorPub)).Balance
	report:=Transaction{}
	if err:=report.SignDoubleSignReportForChain(reporterPriv,chainID,evidence,1000,0);err!=nil{t.Fatal(err)}
	block,err=producer.Produce([]Transaction{report},2);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	bonded,err:=ledger.economicState.TotalBonded();if err!=nil{t.Fatal(err)}
	if bonded!=50||ledger.economicState.BurnedSupply!=10||ledger.economicState.CommunityPool!=40||len(ledger.economicState.SlashRecords)!=1{t.Fatalf("unexpected canonical slash state: bonded=%d state=%+v",bonded,ledger.economicState)}
	if ledger.Account(AccountID(validatorPub)).Balance!=balanceBeforeReport{t.Fatalf("validator liquid balance unexpectedly changed: %d",ledger.Account(AccountID(validatorPub)).Balance)}
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)};if !summary.InvariantValid{t.Fatalf("supply invariant failed after slashing: %+v",summary)}
}
