package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestCanonicalDoubleSignJailAndUnjailSurviveLedgerRecovery(t *testing.T){
	validatorPub,validatorPriv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	reporterPub,reporterPriv,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
	chainID:="genesis-jail-execution"
	policy:=economics.NoIssuancePolicy();policy.DoubleSignJailBlocks=3
	allocations:=map[string]uint64{AccountID(validatorPub):10000,AccountID(reporterPub):10000}
	validators:=[]GenesisValidator{{PublicKey:validatorPub,Power:1}}
	path:=filepath.Join(t.TempDir(),"jail-ledger.db")
	ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,chainID,"",allocations,policy,validators);if err!=nil{t.Fatal(err)}
	defer func(){if ledger!=nil{_ = ledger.Close()}}()
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:validatorPub,FeePolicy:DefaultFeePolicy()}
	bond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(validatorPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=producer.Produce([]Transaction{bond},1);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	makeVote:=func(hash string)economics.SignedVoteEvidence{
		vote:=economics.SignedVoteEvidence{ChainID:chainID,Height:1,Round:0,Step:2,BlockHash:hash,ValidatorPublicKey:append([]byte(nil),validatorPub...)}
		data:=[]byte("GENESIS-CONSENSUS-VOTE-v0.3")
		appendField:=func(value []byte){var size [4]byte;binary.BigEndian.PutUint32(size[:],uint32(len(value)));data=append(data,size[:]...);data=append(data,value...)}
		appendField([]byte(vote.ChainID));var n [8]byte;binary.BigEndian.PutUint64(n[:],vote.Height);data=append(data,n[:]...);binary.BigEndian.PutUint64(n[:],vote.Round);data=append(data,n[:]...)
		data=append(data,vote.Step);appendField([]byte(vote.BlockHash));appendField(vote.ValidatorPublicKey)
		vote.Signature=ed25519.Sign(validatorPriv,data);return vote
	}
	entries:=[]economics.ValidatorSetEntry{{PublicKey:append([]byte(nil),validatorPub...),Power:1}}
	fingerprint,err:=economics.CalculateValidatorSetFingerprint(entries);if err!=nil{t.Fatal(err)}
	evidence:=economics.DoubleSignEvidence{First:makeVote("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),Second:makeVote("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"),ValidatorSet:entries,ValidatorSetFingerprint:fingerprint}
	report:=Transaction{Nonce:1}
	if err:=report.SignDoubleSignReportForChain(reporterPriv,chainID,evidence,1000,0);err!=nil{t.Fatal(err)}
	block,err=producer.Produce([]Transaction{report},2);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	state,err:=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	validatorID:=hex.EncodeToString(validatorPub)
	if state.JailedValidators[validatorID].JailedUntilHeight!=5{t.Fatalf("unexpected jail record: %+v",state.JailedValidators[validatorID])}
	stakes,err:=state.ValidatorStakes();if err!=nil{t.Fatal(err)};if len(stakes)!=0{t.Fatalf("jailed validator remained eligible: %+v",stakes)}
	early:=Transaction{Recipient:validatorPub,Nonce:2}
	if err:=early.SignEconomicForChain(validatorPriv,chainID,ActionUnjail,1000,0);err!=nil{t.Fatal(err)}
	if _,err=producer.Produce([]Transaction{early},3);!errors.Is(err,economics.ErrJailPeriodActive){t.Fatalf("early unjail candidate error = %v",err)}
	for height:=int64(3);height<=5;height++{empty,err:=producer.Produce(nil,height);if err!=nil{t.Fatal(err)};if err=ledger.ApplyBlock(empty);err!=nil{t.Fatal(err)}}
	unjail:=Transaction{Recipient:validatorPub,Nonce:2}
	if err:=unjail.SignEconomicForChain(validatorPriv,chainID,ActionUnjail,1000,0);err!=nil{t.Fatal(err)}
	if err:=unjail.Verify();err!=nil{t.Fatalf("unjail transaction verify: %v",err)}
	if err:=DefaultFeePolicy().Validate(unjail);err!=nil{t.Fatalf("unjail fee validation: %v",err)}
	if _,err:=economicOperationsFromTransactions([]Transaction{unjail});err!=nil{t.Fatalf("unjail operation mapping: %v",err)}
	snapshot,err:=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	if snapshot.Delegations[validatorID][validatorID]<policy.MinSelfBond{t.Fatalf("validator self-bond missing before unjail: %+v",snapshot.Delegations)}
	if _,err:=snapshot.UnjailValidator(validatorID,validatorPub,6,policy);err!=nil{t.Fatalf("direct unjail transition: %v",err)}
	if _,_,err:=ledger.EconomicExecutionForTransactions([]Transaction{unjail},6);err!=nil{t.Fatalf("unjail economic preview: %v",err)}
	block,err=producer.Produce([]Transaction{unjail},6);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	state,err=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	if state.JailedValidators[validatorID].UnjailedAtHeight!=6{t.Fatalf("unjail not committed: %+v",state.JailedValidators[validatorID])}
	stakes,err=state.ValidatorStakes();if err!=nil{t.Fatal(err)}
	if len(stakes)!=1||string(stakes[0].PublicKey)!=string(validatorPub){t.Fatalf("validator did not regain eligibility: %+v",stakes)}
	root:=ledger.EconomicStateRoot();if err=ledger.Close();err!=nil{t.Fatal(err)};ledger=nil
	reopened,err:=OpenBoltLedgerForGenesisWithEconomicPolicyAndValidators(path,chainID,"",allocations,policy,validators);if err!=nil{t.Fatal(err)};ledger=reopened
	recovered,err:=ledger.EconomicStateSnapshot();if err!=nil{t.Fatal(err)}
	if ledger.EconomicStateRoot()!=root||recovered.JailedValidators[validatorID].UnjailedAtHeight!=6{t.Fatal("jail and unjail history did not survive bbolt recovery")}
}
