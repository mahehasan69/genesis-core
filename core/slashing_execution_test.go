package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestCanonicalBlockExecutionAppliesDoubleSignSlashing(t *testing.T){
	validatorPub,validatorPriv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	reporterPub,reporterPriv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	chainID:="genesis-slashing-integration"
	policy:=economics.NoIssuancePolicy();policy.SlashDoubleSignPPM=500000;policy.SlashBurnPPM=200000
	allocations:=map[string]uint64{AccountID(validatorPub):10000,AccountID(reporterPub):10000}
	ledgerPath:=filepath.Join(t.TempDir(),"slashing-ledger.db")
	ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(ledgerPath,chainID,"",allocations,policy,[]GenesisValidator{{PublicKey:validatorPub,Power:1}});if err!=nil{t.Fatal(err)}
	defer func(){if ledger!=nil{_ = ledger.Close()}}()
	bond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(validatorPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:validatorPub,FeePolicy:DefaultFeePolicy()}
	block,err:=producer.Produce([]Transaction{bond},1);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	signVote:=func(hash string)economics.SignedVoteEvidence{
		vote:=economics.SignedVoteEvidence{ChainID:chainID,Height:1,Round:0,Step:2,BlockHash:hash,ValidatorPublicKey:append([]byte(nil),validatorPub...)}
		data:=[]byte("GENESIS-CONSENSUS-VOTE-v0.3")
		appendField:=func(value []byte){var size [4]byte;binary.BigEndian.PutUint32(size[:],uint32(len(value)));data=append(data,size[:]...);data=append(data,value...)}
		appendField([]byte(vote.ChainID))
		var n [8]byte;binary.BigEndian.PutUint64(n[:],vote.Height);data=append(data,n[:]...);binary.BigEndian.PutUint64(n[:],vote.Round);data=append(data,n[:]...)
		data=append(data,vote.Step);appendField([]byte(vote.BlockHash));appendField(vote.ValidatorPublicKey)
		vote.Signature=ed25519.Sign(validatorPriv,data)
		return vote
	}
	entries:=[]economics.ValidatorSetEntry{{PublicKey:append([]byte(nil),validatorPub...),Power:1}}
	fingerprint,err:=economics.CalculateValidatorSetFingerprint(entries);if err!=nil{t.Fatal(err)}
	evidence:=economics.DoubleSignEvidence{First:signVote("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),Second:signVote("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"),ValidatorSet:entries,ValidatorSetFingerprint:fingerprint}

	wrongSet:=[]economics.ValidatorSetEntry{{PublicKey:append([]byte(nil),validatorPub...),Power:2}}
	wrongFingerprint,err:=economics.CalculateValidatorSetFingerprint(wrongSet);if err!=nil{t.Fatal(err)}
	wrongEvidence:=evidence;wrongEvidence.ValidatorSet=wrongSet;wrongEvidence.ValidatorSetFingerprint=wrongFingerprint
	wrongReport:=Transaction{Nonce:1}
	if err:=wrongReport.SignDoubleSignReportForChain(reporterPriv,chainID,wrongEvidence,1000,0);err!=nil{t.Fatal(err)}
	if _,err:=producer.Produce([]Transaction{wrongReport},2);err!=economics.ErrInvalidDoubleSignEvidence{t.Fatalf("uncommitted historical validator set report error = %v",err)}
	if ledger.Height()!=1{t.Fatal("uncommitted validator-set proof changed ledger height")}
	balanceBeforeReport:=ledger.Account(AccountID(validatorPub)).Balance
	report:=Transaction{Nonce:1}
	if err:=report.SignDoubleSignReportForChain(reporterPriv,chainID,evidence,1000,0);err!=nil{t.Fatal(err)}
	tamperedEvidence:=evidence
	tamperedEvidence.Second.BlockHash="cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	tamperedPayload,err:=json.Marshal(tamperedEvidence);if err!=nil{t.Fatal(err)}
	invalidReport:=Transaction{Version:TransactionVersionEvidence,Action:ActionReportDoubleSign,ChainID:chainID,FeeCapPerUnit:1000,Sender:reporterPub,Recipient:validatorPub,Amount:1,Nonce:1,Payload:tamperedPayload}
	invalidReport.Signature=ed25519.Sign(reporterPriv,invalidReport.signingBytes())
	if err:=invalidReport.Verify();err==nil{t.Fatal("signed transaction with invalid double-sign proof passed transaction admission")}
	if _,err:=DefaultFeePolicy().Quote(report,EstimateResourceUnits(report));err!=nil{t.Fatalf("evidence fee quote: %v",err)}
	if _,err:=economicOperationsFromTransactions([]Transaction{report});err!=nil{t.Fatalf("evidence staking parse: %v",err)}
	if _,err:=governanceOperationsFromTransactions([]Transaction{report});err!=nil{t.Fatalf("evidence governance parse: %v",err)}
	if _,err:=doubleSignEvidenceFromTransactions([]Transaction{report},chainID,2);err!=nil{t.Fatalf("evidence payload parse: %v",err)}
	if _,_,err:=ledger.EconomicExecutionForTransactions([]Transaction{report},2);err!=nil{t.Fatalf("evidence economic preview: %v",err)}
	block,err=producer.Produce([]Transaction{report},2);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	state,err:=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	bonded,err:=state.TotalBonded();if err!=nil{t.Fatal(err)}
	if bonded!=50||state.BurnedSupply!=10||state.CommunityPool!=40||len(state.SlashRecords)!=1{t.Fatalf("unexpected canonical slash state: bonded=%d state=%+v",bonded,state)}
	if ledger.Account(AccountID(validatorPub)).Balance!=balanceBeforeReport{t.Fatalf("validator liquid balance unexpectedly changed: %d",ledger.Account(AccountID(validatorPub)).Balance)}
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)};if !summary.InvariantValid{t.Fatalf("supply invariant failed after slashing: %+v",summary)}
	root:=ledger.EconomicStateRoot();if err=ledger.Close();err!=nil{t.Fatal(err)};ledger=nil
	reopened,err:=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(ledgerPath,chainID,"",allocations,policy,[]GenesisValidator{{PublicKey:validatorPub,Power:1}});if err!=nil{t.Fatal(err)};ledger=reopened
	recovered,err:=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	if ledger.EconomicStateRoot()!=root||len(recovered.SlashRecords)!=1||recovered.BurnedSupply!=10||recovered.CommunityPool!=40{t.Fatalf("slashing state did not recover: %+v",recovered)}
	recoveredSupply,err:=ledger.SupplySummary();if err!=nil||!recoveredSupply.InvariantValid{t.Fatalf("recovered supply invariant invalid: %+v err=%v",recoveredSupply,err)}
	producer.Ledger=ledger
	duplicate:=Transaction{Nonce:2}
	if err:=duplicate.SignDoubleSignReportForChain(reporterPriv,chainID,evidence,1000,0);err!=nil{t.Fatal(err)}
	if _,err:=producer.Produce([]Transaction{duplicate},3);err!=economics.ErrEvidenceAlreadyProcessed{t.Fatalf("duplicate report candidate error = %v",err)}
	if ledger.Height()!=2||ledger.EconomicStateRoot()!=root{t.Fatal("duplicate evidence changed canonical ledger state")}
}
