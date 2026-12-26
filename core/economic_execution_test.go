package core

import (
	"crypto/ed25519"
	"path/filepath"
	"encoding/hex"
	"testing"

	"github.com/mahehasan69/genesis-core/economics"
)

func economicTestKeys(t *testing.T)(ed25519.PublicKey,ed25519.PrivateKey,ed25519.PublicKey,ed25519.PrivateKey){
	t.Helper()
	validatorPub,validatorPriv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	ownerPub,ownerPriv,err:=ed25519.GenerateKey(nil);if err!=nil{t.Fatal(err)}
	return ownerPub,ownerPriv,validatorPub,validatorPriv
}

func produceEconomicTestBlock(t *testing.T,ledger LedgerStore,chainID string,producer ed25519.PublicKey,txs ...Transaction)Block{
	t.Helper()
	producerEngine:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:producer,FeePolicy:DefaultFeePolicy()}
	block,err:=producerEngine.Produce(txs,int64(ledger.Height()+1));if err!=nil{t.Fatal(err)}
	if err:=ledger.ValidateBlock(block);err!=nil{t.Fatalf("candidate validation failed: %v",err)}
	if err:=ledger.ApplyBlock(block);err!=nil{t.Fatalf("candidate commit failed: %v",err)}
	return block
}

func TestCanonicalLedgerExecutesBondUnbondAndWithdraw(t *testing.T){
	ownerPub,ownerPriv,validatorPub,_:=economicTestKeys(t)
	chainID:="genesis-economic-actions-test"
	ledger,err:=NewLedgerForChain(chainID,map[string]uint64{AccountID(ownerPub):10_000});if err!=nil{t.Fatal(err)}
	bond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:1}
	if err:=bond.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	produceEconomicTestBlock(t,ledger,chainID,ownerPub,bond)
	if got:=ledger.Account(AccountID(ownerPub)).Balance;got!=9_820{t.Fatalf("bond liquid balance=%d",got)}
	state:=ledger.economicState
	if state.Delegations[AccountID(ownerPub)][AccountID(validatorPub)]!=100{t.Fatal("bond not recorded in canonical economic state")}

	unbond:=Transaction{Recipient:validatorPub,Amount:40,Nonce:2}
	if err:=unbond.SignEconomicForChain(ownerPriv,chainID,ActionUnbond,1000,0);err!=nil{t.Fatal(err)}
	produceEconomicTestBlock(t,ledger,chainID,ownerPub,unbond)
	state=ledger.economicState
	if state.Delegations[AccountID(ownerPub)][AccountID(validatorPub)]!=60||len(state.Unbondings)!=1||state.Unbondings[0].Amount!=40{t.Fatal("unbond transition not applied")}

	for ledger.Height()<101{produceEconomicTestBlock(t,ledger,chainID,ownerPub)}
	withdraw:=Transaction{Recipient:validatorPub,Amount:40,Nonce:3}
	if err:=withdraw.SignEconomicForChain(ownerPriv,chainID,ActionWithdraw,1000,0);err!=nil{t.Fatal(err)}
	produceEconomicTestBlock(t,ledger,chainID,ownerPub,withdraw)
	if got:=ledger.Account(AccountID(ownerPub)).Balance;got!=9_700{t.Fatalf("withdraw liquid balance=%d",got)}
	state=ledger.economicState
	if len(state.Unbondings)!=0{t.Fatal("matured unbonding entry was not removed")}
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)}
	if !summary.InvariantValid||summary.BondedSupply!=60||summary.UnbondingSupply!=0||summary.BurnedSupply!=240{t.Fatalf("economic supply invariant failed: %+v",summary)}
}

func TestCanonicalEconomicActionsRecoverFromJSONAndBolt(t *testing.T){
	ownerPub,ownerPriv,validatorPub,_:=economicTestKeys(t)
	chainID:="genesis-economic-recovery-test"
	genesis:=map[string]uint64{AccountID(ownerPub):10_000}
	for _,backend:=range []string{"json","bolt"}{
		t.Run(backend,func(t *testing.T){
			var ledger LedgerStore
			var reopen func()(LedgerStore,error)
			path:=filepath.Join(t.TempDir(),"ledger.db")
			if backend=="json"{
				p,err:=OpenPersistentLedgerForChain(path,chainID,genesis);if err!=nil{t.Fatal(err)}
				ledger=p
				reopen=func()(LedgerStore,error){return OpenPersistentLedgerForChain(path,chainID,genesis)}
			}else{
				b,err:=OpenBoltLedgerForChain(path,chainID,genesis);if err!=nil{t.Fatal(err)}
				ledger=b
				reopen=func()(LedgerStore,error){return OpenBoltLedgerForChain(path,chainID,genesis)}
			}
			tx:=Transaction{Recipient:validatorPub,Amount:75,Nonce:1}
			if err:=tx.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
			produceEconomicTestBlock(t,ledger,chainID,ownerPub,tx)
			before:=ledger.EconomicStateRoot()
			if closer,ok:=ledger.(interface{Close()error});ok{if err:=closer.Close();err!=nil{t.Fatal(err)}}
			recovered,err:=reopen();if err!=nil{t.Fatal(err)}
			if recovered.EconomicStateRoot()!=before{t.Fatal("economic state root changed after restart")}
			if recovered.Account(AccountID(ownerPub)).Balance!=9_845{t.Fatal("bonded liquid balance changed after restart")}
			if closer,ok:=recovered.(interface{Close()error});ok{_ = closer.Close()}
		})
	}
}

func TestCanonicalLedgerRejectsIncorrectEconomicRootAtomically(t *testing.T){
	ownerPub,ownerPriv,validatorPub,_:=economicTestKeys(t)
	chainID:="genesis-economic-root-test"
	ledger,err:=NewLedgerForChain(chainID,map[string]uint64{AccountID(ownerPub):1000});if err!=nil{t.Fatal(err)}
	tx:=Transaction{Recipient:validatorPub,Amount:10,Nonce:1}
	if err:=tx.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx},1);if err!=nil{t.Fatal(err)}
	block.EconomicStateRoot=emptyEconomicStateRoot()
	block.Hash=block.CalculateHash()
	if err:=ledger.ApplyBlock(block);err==nil{t.Fatal("block with incorrect economic root accepted")}
	if ledger.Height()!=0||ledger.Account(AccountID(ownerPub)).Balance!=1000{t.Fatal("invalid economic block mutated canonical state")}
}

func TestBlockProducerDoesNotSpendWithdrawalCreditBeforeBlockSettlement(t *testing.T) {
	ownerPub,ownerPriv,validatorPub,_:=economicTestKeys(t)
	chainID:="genesis-withdraw-order"
	policy:=economics.NoIssuancePolicy()
	policy.UnbondingBlocks=2
	ledger,err:=NewLedgerForChainWithEconomicPolicy(chainID,map[string]uint64{AccountID(ownerPub):340},policy)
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
	unbond:=Transaction{Recipient:validatorPub,Amount:100,Nonce:2}
	if err:=unbond.SignEconomicForChain(ownerPriv,chainID,ActionUnbond,1000,0);err!=nil{t.Fatal(err)}
	produce(unbond)
	produce()
	withdraw:=Transaction{Recipient:validatorPub,Amount:100,Nonce:3}
	if err:=withdraw.SignEconomicForChain(ownerPriv,chainID,ActionWithdraw,1000,0);err!=nil{t.Fatal(err)}
	secondBond:=Transaction{Recipient:validatorPub,Amount:20,Nonce:4}
	if err:=secondBond.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	if _,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{withdraw,secondBond},4);err!=ErrInsufficientFunds{
		t.Fatalf("candidate spent a withdrawal credit before canonical settlement: %v",err)
	}
	if ledger.Height()!=3||ledger.Account(AccountID(ownerPub)).Balance!=80{t.Fatal("rejected candidate mutated canonical state")}
}

func TestCanonicalLedgerMintsAndDistributesValidatorRewards(t *testing.T) {
	ownerPub,ownerPriv,_,_:=economicTestKeys(t)
	chainID:="genesis-validator-rewards"
	policy:=economics.NoIssuancePolicy()
	policy.BlockReward=100
	policy.MaxSupply=10_100
	policy.CommunityTaxPPM=100_000
	policy.MaxCommissionPPM=100_000
	ledger,err:=NewLedgerForChainWithEconomicPolicy(chainID,map[string]uint64{AccountID(ownerPub):10_000},policy)
	if err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}
	if _,err=producer.Produce(nil,1);err!=economics.ErrNoEligibleValidators{t.Fatalf("reward was produced without an eligible validator: %v",err)}

	bond:=Transaction{Recipient:ownerPub,Amount:1000,Nonce:1}
	if err:=bond.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=producer.Produce([]Transaction{bond},1)
	if err!=nil{t.Fatalf("produce reward block: %v",err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatalf("apply reward block: %v",err)}
	if ledger.Account(AccountID(ownerPub)).Balance!=9010{t.Fatalf("validator reward balance mismatch: %+v",ledger.Account(AccountID(ownerPub)))}
	state:=ledger.EconomicStateSnapshot()
	if state.MintedSupply!=100||state.CommunityPool!=10{t.Fatalf("reward state mismatch: %+v",state)}
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)}
	if !summary.InvariantValid||summary.InitialSupply!=10_000||summary.MintedSupply!=100||summary.BurnedSupply!=80||
		summary.BondedSupply!=1000||summary.CommunityPool!=10||summary.CirculatingSupply!=10_020{
		t.Fatalf("reward supply invariant mismatch: %+v",summary)
	}
	execution,err:=ledger.ExecutionSummary(1);if err!=nil{t.Fatal(err)}
	if execution.BlockRewardMinted!=100{t.Fatalf("execution summary omitted block reward: %+v",execution)}

	if _,err=producer.Produce(nil,2);err!=economics.ErrMaximumSupplyExceeded{
		t.Fatalf("block reward exceeded max supply or was not rejected: %v",err)
	}
	if ledger.Height()!=1{t.Fatal("rejected reward block changed canonical state")}
}

func TestCanonicalValidatorRewardsRecoverFromJSONAndBolt(t *testing.T) {
	ownerPub,ownerPriv,_,_:=economicTestKeys(t)
	chainID:="genesis-reward-recovery"
	genesis:=map[string]uint64{AccountID(ownerPub):10_000}
	policy:=economics.NoIssuancePolicy()
	policy.BlockReward=100
	policy.MaxSupply=10_100
	policy.CommunityTaxPPM=100_000
	policy.MaxCommissionPPM=100_000
	tx:=Transaction{Recipient:ownerPub,Amount:1000,Nonce:1}
	if err:=tx.SignEconomicForChain(ownerPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}

	t.Run("json",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.json")
		ledger,err:=OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx},1);if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
		root:=ledger.EconomicStateRoot()
		reopened,err:=OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		summary,err:=reopened.SupplySummary();if err!=nil{t.Fatal(err)}
		execution,err:=reopened.ExecutionSummary(1);if err!=nil{t.Fatal(err)}
		if reopened.EconomicStateRoot()!=root||reopened.Account(AccountID(ownerPub)).Balance!=9010||summary.MintedSupply!=100||summary.CommunityPool!=10||!summary.InvariantValid||execution.BlockRewardMinted!=100{
			t.Fatalf("JSON reward recovery mismatch: account=%+v supply=%+v execution=%+v",reopened.Account(AccountID(ownerPub)),summary,execution)
		}
	})

	t.Run("bolt",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"ledger.db")
		ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:ownerPub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{tx},1);if err!=nil{_ = ledger.Close();t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{_ = ledger.Close();t.Fatal(err)}
		root:=ledger.EconomicStateRoot()
		if err=ledger.Close();err!=nil{t.Fatal(err)}
		reopened,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		defer reopened.Close()
		summary,err:=reopened.SupplySummary();if err!=nil{t.Fatal(err)}
		execution,err:=reopened.ExecutionSummary(1);if err!=nil{t.Fatal(err)}
		if reopened.EconomicStateRoot()!=root||reopened.Account(AccountID(ownerPub)).Balance!=9010||summary.MintedSupply!=100||summary.CommunityPool!=10||!summary.InvariantValid||execution.BlockRewardMinted!=100{
			t.Fatalf("bbolt reward recovery mismatch: account=%+v supply=%+v execution=%+v",reopened.Account(AccountID(ownerPub)),summary,execution)
		}
	})
}

func TestCanonicalRewardsDistributeAcrossValidatorAndDelegatorStake(t *testing.T) {
	validatorPub,validatorPriv,_,_:=economicTestKeys(t)
	delegatorPub,delegatorPriv,_,_:=economicTestKeys(t)
	chainID:="genesis-delegator-rewards"
	policy:=economics.NoIssuancePolicy()
	policy.BlockReward=100
	policy.MaxSupply=20_100
	policy.CommunityTaxPPM=100_000
	policy.MaxCommissionPPM=100_000
	genesis:=map[string]uint64{AccountID(validatorPub):10_000,AccountID(delegatorPub):10_000}
	ledger,err:=NewLedgerForChainWithEconomicPolicy(chainID,genesis,policy);if err!=nil{t.Fatal(err)}
	selfBond:=Transaction{Recipient:validatorPub,Amount:1000,Nonce:1}
	if err:=selfBond.SignEconomicForChain(validatorPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	commission:=Transaction{Recipient:validatorPub,Amount:100_000,Nonce:2}
	if err:=commission.SignEconomicForChain(validatorPriv,chainID,ActionSetCommission,1000,0);err!=nil{t.Fatal(err)}
	delegation:=Transaction{Recipient:validatorPub,Amount:500,Nonce:1}
	if err:=delegation.SignEconomicForChain(delegatorPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=(BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:validatorPub,FeePolicy:DefaultFeePolicy()}).Produce([]Transaction{selfBond,commission,delegation},1)
	if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	if ledger.Account(AccountID(validatorPub)).Balance!=8903||ledger.Account(AccountID(delegatorPub)).Balance!=9447{
		t.Fatalf("validator/delegator reward credits incorrect: validator=%+v delegator=%+v",ledger.Account(AccountID(validatorPub)),ledger.Account(AccountID(delegatorPub)))
	}
	summary,err:=ledger.SupplySummary();if err!=nil{t.Fatal(err)}
	if !summary.InvariantValid||summary.BondedSupply!=1500||summary.MintedSupply!=100||summary.CommunityPool!=10||summary.BurnedSupply!=240{
		t.Fatalf("delegator reward supply invariant failed: %+v",summary)
	}
}

func TestGovernanceProposalVotingAndActivationAreCanonicalBlockState(t *testing.T) {
	alicePub,alicePriv,_,_:=economicTestKeys(t)
	bobPub,bobPriv,_,_:=economicTestKeys(t)
	chainID:="genesis-canonical-governance"
	policy:=economics.NoIssuancePolicy()
	policy.GovernanceDeposit=10
	policy.GovernanceVotingBlocks=2
	policy.GovernanceQuorumPPM=500_000
	policy.GovernancePassPPM=600_000
	policy.GovernanceTimelockBlocks=2
	ledger,err:=NewLedgerForChainWithEconomicPolicy(chainID,map[string]uint64{AccountID(alicePub):10_000,AccountID(bobPub):10_000},policy)
	if err!=nil{t.Fatal(err)}
	producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:alicePub,FeePolicy:DefaultFeePolicy()}
	bondAlice:=Transaction{Recipient:alicePub,Amount:100,Nonce:1}
	if err:=bondAlice.SignEconomicForChain(alicePriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	bondBob:=Transaction{Recipient:bobPub,Amount:100,Nonce:1}
	if err:=bondBob.SignEconomicForChain(bobPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
	block,err:=producer.Produce([]Transaction{bondAlice,bondBob},1);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}

	payload:=[]byte("protocol-parameter:max-validators=80")
	proposal:=Transaction{Recipient:alicePub,Amount:10,Nonce:2}
	if err:=proposal.SignGovernanceForChain(alicePriv,chainID,ActionSubmitProposal,alicePub,10,payload,1000,0);err!=nil{t.Fatal(err)}
	block,err=producer.Produce([]Transaction{proposal},2);if err!=nil{t.Fatalf("produce proposal block: %v",err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatalf("apply proposal block: %v",err)}
	// Proposal IDs are SHA-256 commitments to the payload.
	proposalID:=hashBytes(payload)
	proposalBytes,err:=hex.DecodeString(proposalID);if err!=nil{t.Fatal(err)}
	if _,ok:=ledger.EconomicStateSnapshot().Governance.Proposals[proposalID];!ok{t.Fatal("proposal absent from canonical state")}
	if ledger.Account(AccountID(alicePub)).Balance>=9_900{t.Fatal("proposal deposit was not debited")}

	voteAlice:=Transaction{Recipient:proposalBytes,Amount:uint64(economics.VoteYes),Nonce:3}
	if err:=voteAlice.SignGovernanceForChain(alicePriv,chainID,ActionVote,proposalBytes,uint64(economics.VoteYes),nil,1000,0);err!=nil{t.Fatal(err)}
	voteBob:=Transaction{Recipient:proposalBytes,Amount:uint64(economics.VoteYes),Nonce:2}
	if err:=voteBob.SignGovernanceForChain(bobPriv,chainID,ActionVote,proposalBytes,uint64(economics.VoteYes),nil,1000,0);err!=nil{t.Fatal(err)}
	block,err=producer.Produce([]Transaction{voteAlice,voteBob},3);if err!=nil{t.Fatalf("produce governance votes: %v",err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatalf("apply governance votes: %v",err)}
	if got:=len(ledger.EconomicStateSnapshot().Governance.Votes[proposalID]);got!=2{t.Fatalf("canonical vote count=%d",got)}

	block,err=producer.Produce(nil,4);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	state:=ledger.EconomicStateSnapshot()
	if state.Governance.Proposals[proposalID].Status!=economics.ProposalPassed{t.Fatalf("proposal did not finalize from block height: %+v",state.Governance.Proposals[proposalID])}
	balanceBeforeActivation:=ledger.Account(AccountID(alicePub)).Balance
	if balanceBeforeActivation>=9_900{t.Fatal("passed proposal deposit refunded before timelock")}

	block,err=producer.Produce(nil,5);if err!=nil{t.Fatal(err)}
	if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
	state=ledger.EconomicStateSnapshot()
	if state.Governance.Proposals[proposalID].Status!=economics.ProposalActivated{t.Fatalf("proposal did not activate at committed timelock: %+v",state.Governance.Proposals[proposalID])}
	if got:=ledger.Account(AccountID(alicePub)).Balance;got!=balanceBeforeActivation+10{t.Fatalf("proposal deposit refund mismatch: got %d want %d",got,balanceBeforeActivation+10)}
	if ledger.Blocks()[5].Header().EconomicStateRoot!=ledger.EconomicStateRoot(){t.Fatal("block header does not commit canonical governance state")}
}

func TestCanonicalGovernanceStateRecoversFromJSONAndBolt(t *testing.T) {
	alicePub,alicePriv,_,_:=economicTestKeys(t)
	bobPub,bobPriv,_,_:=economicTestKeys(t)
	chainID:="genesis-governance-recovery"
	policy:=economics.NoIssuancePolicy()
	policy.GovernanceDeposit=10
	policy.GovernanceVotingBlocks=2
	policy.GovernanceQuorumPPM=500_000
	policy.GovernancePassPPM=600_000
	policy.GovernanceTimelockBlocks=2
	genesis:=map[string]uint64{AccountID(alicePub):10_000,AccountID(bobPub):10_000}
	applyFixture:=func(t *testing.T,ledger LedgerStore)string{
		t.Helper()
		producer:=BlockProducer{Ledger:ledger,ChainID:chainID,ProducerPublicKey:alicePub,FeePolicy:DefaultFeePolicy()}
		aliceBond:=Transaction{Recipient:alicePub,Amount:100,Nonce:1}
		if err:=aliceBond.SignEconomicForChain(alicePriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
		bobBond:=Transaction{Recipient:bobPub,Amount:100,Nonce:1}
		if err:=bobBond.SignEconomicForChain(bobPriv,chainID,ActionBond,1000,0);err!=nil{t.Fatal(err)}
		block,err:=producer.Produce([]Transaction{aliceBond,bobBond},1);if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
		payload:=[]byte("upgrade-proposal:parameter=42")
		proposal:=Transaction{Nonce:2}
		if err:=proposal.SignGovernanceForChain(alicePriv,chainID,ActionSubmitProposal,alicePub,10,payload,1000,0);err!=nil{t.Fatal(err)}
		block,err=producer.Produce([]Transaction{proposal},2);if err!=nil{t.Fatal(err)}
		if err=ledger.ApplyBlock(block);err!=nil{t.Fatal(err)}
		return ledger.EconomicStateRoot()
	}
	t.Run("json",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"governance.json")
		ledger,err:=OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		root:=applyFixture(t,ledger)
		reopened,err:=OpenPersistentLedgerForGenesisWithPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		if reopened.EconomicStateRoot()!=root||reopened.Height()!=2{t.Fatal("JSON recovery lost canonical governance commitment")}
	})
	t.Run("bolt",func(t *testing.T){
		path:=filepath.Join(t.TempDir(),"governance.db")
		ledger,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		root:=applyFixture(t,ledger)
		if err=ledger.Close();err!=nil{t.Fatal(err)}
		reopened,err:=OpenBoltLedgerForGenesisWithEconomicPolicy(path,chainID,"",genesis,policy);if err!=nil{t.Fatal(err)}
		defer reopened.Close()
		if reopened.EconomicStateRoot()!=root||reopened.Height()!=2{t.Fatal("bbolt recovery lost canonical governance commitment")}
	})
}
