package core

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
		"math"

	"github.com/mahehasan69/genesis-core/economics"
)

func economicOperationsFromTransactions(transactions []Transaction)([]economics.StakingOperation,error){
	operations:=make([]economics.StakingOperation,0)
	for _,tx:=range transactions{
		if tx.Action==ActionTransfer||tx.Action==ActionSubmitProposal||tx.Action==ActionVote||tx.Action==ActionReportDoubleSign{continue}
		if tx.Version!=TransactionVersionEconomic{return nil,ErrUnsupportedTransactionAction}
		var action economics.StakingAction
		switch tx.Action{
		case ActionBond: action=economics.StakingBond
		case ActionUnbond: action=economics.StakingUnbond
		case ActionWithdraw: action=economics.StakingWithdraw
		case ActionSetCommission: action=economics.StakingSetCommission
		case ActionUnjail: action=economics.StakingUnjail
		default:return nil,ErrUnsupportedTransactionAction
		}
		operations=append(operations,economics.StakingOperation{
			Owner:AccountID(tx.Sender),
			ValidatorPublicKey:append([]byte(nil),tx.Recipient...),
			Action:action,
			Amount:tx.Amount,
		})
	}
	return operations,nil
}

func governanceOperationsFromTransactions(transactions []Transaction)([]economics.GovernanceOperation,error){
	operations:=make([]economics.GovernanceOperation,0)
	for _,tx:=range transactions {
		if tx.Action!=ActionSubmitProposal&&tx.Action!=ActionVote{continue}
		if tx.Version!=TransactionVersionGovernance{return nil,ErrUnsupportedTransactionAction}
		operation:=economics.GovernanceOperation{Owner:AccountID(tx.Sender)}
		if tx.Action==ActionSubmitProposal {
			if AccountID(tx.Recipient)!=operation.Owner{return nil,ErrUnsupportedTransactionAction}
			operation.Action=economics.GovernanceSubmitProposal
			operation.Deposit=tx.Amount
			operation.Payload=append([]byte(nil),tx.Payload...)
		} else {
			operation.Action=economics.GovernanceCastVote
			operation.ProposalID=hex.EncodeToString(tx.Recipient)
			operation.Option=economics.VoteOption(tx.Amount)
		}
		operations=append(operations,operation)
	}
	return operations,nil
}

func doubleSignEvidenceFromTransactions(transactions []Transaction,chainID string,height uint64)([]economics.DoubleSignEvidence,error){
	evidence:=make([]economics.DoubleSignEvidence,0)
	for _,tx:=range transactions{
		if tx.Action!=ActionReportDoubleSign{continue}
		if tx.Version!=TransactionVersionEvidence||tx.ChainID!=chainID{return nil,ErrUnsupportedTransactionAction}
		item,err:=tx.DoubleSignEvidencePayload();if err!=nil{return nil,err}
		if err=economics.VerifyDoubleSignEvidence(item,chainID,height);err!=nil{return nil,err}
		evidence=append(evidence,item)
	}
	return evidence,nil
}

func applyEconomicBalanceChanges(accounts map[string]Account,changes economics.BalanceChanges)error{
	for owner,amount:=range changes.Debits{
		account:=accounts[owner]
		if account.Balance<amount{return ErrInsufficientFunds}
		account.Balance-=amount
		accounts[owner]=account
	}
	for owner,amount:=range changes.Credits{
		account:=accounts[owner]
		if math.MaxUint64-account.Balance<amount{return ErrFeeOverflow}
		account.Balance+=amount
		accounts[owner]=account
	}
	return nil
}

func mergeCoreEconomicChanges(total *economics.BalanceChanges,next economics.BalanceChanges)error{
	if total.Debits==nil{total.Debits=make(map[string]uint64)}
	if total.Credits==nil{total.Credits=make(map[string]uint64)}
	for owner,amount:=range next.Debits{
		if math.MaxUint64-total.Debits[owner]<amount{return ErrFeeOverflow}
		total.Debits[owner]+=amount
	}
	for owner,amount:=range next.Credits{
		if math.MaxUint64-total.Credits[owner]<amount{return ErrFeeOverflow}
		total.Credits[owner]+=amount
	}
	return nil
}

func genesisInitialSupply(allocations map[string]uint64)(uint64,error){
	var supply uint64
	for _,amount:=range allocations{
		if math.MaxUint64-supply<amount{return 0,ErrSupplyOverflow}
		supply+=amount
	}
	return supply,nil
}

func economicStateForTransactions(state economics.State,policy economics.Policy,chainID string,height,initialSupply uint64,transactions []Transaction)(economics.State,economics.BalanceChanges,error){
	operations,err:=economicOperationsFromTransactions(transactions)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	next,changes,err:=economics.ApplyStakingBlock(state,policy,height,operations)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	governanceOperations,err:=governanceOperationsFromTransactions(transactions)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	next,governanceChanges,err:=economics.ApplyGovernanceBlock(next,policy,height,governanceOperations)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	if err=mergeCoreEconomicChanges(&changes,governanceChanges);err!=nil{return economics.State{},economics.BalanceChanges{},err}
	evidenceItems,err:=doubleSignEvidenceFromTransactions(transactions,chainID,height)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	for _,evidence:=range evidenceItems{
		slashed,_,slashErr:=next.SlashDoubleSigner(evidence,policy,chainID,height)
		if slashErr!=nil{return economics.State{},economics.BalanceChanges{},slashErr}
		next=slashed
	}
	shares:=make([]economics.RewardShare,0)
	if policy.BlockReward>0{
		stakes,stakeErr:=next.ValidatorStakes()
		if stakeErr!=nil{return economics.State{},economics.BalanceChanges{},stakeErr}
		selected,selectErr:=economics.ValidatorSetFromStake(stakes,policy)
		if selectErr!=nil{return economics.State{},economics.BalanceChanges{},selectErr}
		for _,validator:=range selected{
			publicKey,decodeErr:=hex.DecodeString(validator.PublicKey)
			if decodeErr!=nil||len(publicKey)!=32{return economics.State{},economics.BalanceChanges{},economics.ErrInvalidReward}
			shares=append(shares,economics.RewardShare{PublicKey:publicKey,Power:validator.Power,CommissionPPM:validator.CommissionPPM})
		}
	}
	rewarded,rewardChanges,_,err:=next.DistributeBlockReward(policy,initialSupply,shares)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	if err=mergeCoreEconomicChanges(&changes,rewardChanges);err!=nil{return economics.State{},economics.BalanceChanges{},err}
	return rewarded,changes,nil
}

func economicChangesAffect(changes economics.BalanceChanges,owner string)bool{
	return changes.Debits[owner]>0||changes.Credits[owner]>0
}

func (l *Ledger) economicTransitionForTransactions(transactions []Transaction,height uint64)(economics.State,economics.BalanceChanges,error){
	if l==nil{return economics.State{},economics.BalanceChanges{},ErrInvalidBlock}
	currentRoot,err:=l.economicState.Root()
	if err!=nil||currentRoot!=l.EconomicStateRoot(){return economics.State{},economics.BalanceChanges{},ErrInvalidBlock}
	initialSupply,err:=genesisInitialSupply(l.genesisAllocations)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	evidenceItems,err:=doubleSignEvidenceFromTransactions(transactions,l.chainID,height)
	if err!=nil{return economics.State{},economics.BalanceChanges{},err}
	for _,evidence:=range evidenceItems{expected:=l.validatorSetFingerprintAtHeight(evidence.First.Height);if expected==""||expected!=evidence.ValidatorSetFingerprint{return economics.State{},economics.BalanceChanges{},economics.ErrInvalidDoubleSignEvidence}}
	return economicStateForTransactions(l.economicState,l.economicPolicy,l.chainID,height,initialSupply,transactions)
}

// EconomicExecutionForTransactions previews both the committed post-block
// economic root and the liquid balance changes required by canonical execution.
func (l *Ledger) EconomicExecutionForTransactions(transactions []Transaction,height uint64)(string,economics.BalanceChanges,error){
	next,changes,err:=l.economicTransitionForTransactions(transactions,height)
	if err!=nil{return "",economics.BalanceChanges{},err}
	root,err:=next.Root()
	if err!=nil{return "",economics.BalanceChanges{},err}
	return root,changes,nil
}

// EconomicStateRootForTransactions is the root-only compatibility wrapper.
func (l *Ledger) EconomicStateRootForTransactions(transactions []Transaction,height uint64)(string,error){
	root,_,err:=l.EconomicExecutionForTransactions(transactions,height)
	return root,err
}

func (l *Ledger) EconomicStateSnapshot()economics.State{
	if l==nil{return economics.NewState()}
	return l.economicState.Clone()
}

func validatorSetFromEconomicState(state economics.State,policy economics.Policy)([]GenesisValidator,string,error){
	stakes,err:=state.ValidatorStakes();if err!=nil{return nil,"",err}
	if len(stakes)==0{return nil,"",nil}
	selected,err:=economics.ValidatorSetFromStake(stakes,policy)
	if errors.Is(err,economics.ErrNoEligibleValidators){return nil,"",nil}
	if err!=nil{return nil,"",err}
	validators:=make([]GenesisValidator,0,len(selected))
	for _,item:=range selected{pub,decodeErr:=hex.DecodeString(item.PublicKey);if decodeErr!=nil||len(pub)!=ed25519.PublicKeySize{return nil,"",economics.ErrInvalidStake};validators=append(validators,GenesisValidator{PublicKey:pub,Power:item.Power})}
	fingerprint,err:=CalculateValidatorSetFingerprint(validators);if err!=nil{return nil,"",err}
	return validators,fingerprint,nil
}

// ValidatorSetForTransactions previews the deterministic stake-derived set
// that should become active after the candidate block is committed.
func (l *Ledger) ValidatorSetForTransactions(transactions []Transaction,height uint64)([]GenesisValidator,string,error){
	next,_,err:=l.economicTransitionForTransactions(transactions,height);if err!=nil{return nil,"",err}
	return validatorSetFromEconomicState(next,l.economicPolicy)
}
