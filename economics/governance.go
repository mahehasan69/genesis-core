package economics

import (
	"math"
	"math/big"
)

type VoteOption uint8
const (
	VoteYes VoteOption = iota+1
	VoteNo
	VoteAbstain
)

type WeightedVote struct {
	Voter string `json:"voter"`
	Power uint64 `json:"power"`
	Option VoteOption `json:"option"`
	Height uint64 `json:"height"`
}

type GovernanceTally struct {
	Yes uint64
	No uint64
	Abstain uint64
	Participating uint64
	QuorumReached bool
	Passed bool
}

func addPower(total,value uint64)(uint64,error){
	if math.MaxUint64-total<value{return 0,ErrArithmeticOverflow}
	return total+value,nil
}

func ratioAtLeast(numerator,denominator uint64,thresholdPPM uint32)bool{
	if denominator==0{return false}
	left:=new(big.Int).Mul(new(big.Int).SetUint64(numerator),new(big.Int).SetUint64(PartsPerMillion))
	right:=new(big.Int).Mul(new(big.Int).SetUint64(denominator),new(big.Int).SetUint64(uint64(thresholdPPM)))
	return left.Cmp(right)>=0
}

// TallyGovernanceVotes uses bonded voting power, counts abstentions toward
// quorum but excludes them from the yes/no passage ratio.
func TallyGovernanceVotes(votes []WeightedVote,totalBonded uint64,quorumPPM,passPPM uint32)(GovernanceTally,error){
	if totalBonded==0 || quorumPPM==0 || uint64(quorumPPM)>PartsPerMillion || passPPM<500000 || uint64(passPPM)>PartsPerMillion{return GovernanceTally{},ErrInvalidGovernanceTally}
	seen:=make(map[string]struct{},len(votes))
	var tally GovernanceTally
	for _,vote:=range votes{
		if vote.Voter=="" || vote.Power==0 || vote.Option<VoteYes || vote.Option>VoteAbstain{return GovernanceTally{},ErrInvalidGovernanceTally}
		if _,ok:=seen[vote.Voter];ok{return GovernanceTally{},ErrInvalidGovernanceTally};seen[vote.Voter]=struct{}{}
		var err error
		switch vote.Option{
		case VoteYes:tally.Yes,err=addPower(tally.Yes,vote.Power)
		case VoteNo:tally.No,err=addPower(tally.No,vote.Power)
		case VoteAbstain:tally.Abstain,err=addPower(tally.Abstain,vote.Power)
		}
		if err!=nil{return GovernanceTally{},err}
		tally.Participating,err=addPower(tally.Participating,vote.Power)
		if err!=nil{return GovernanceTally{},err}
	}
	if tally.Participating>totalBonded{return GovernanceTally{},ErrInvalidGovernanceTally}
	tally.QuorumReached=ratioAtLeast(tally.Participating,totalBonded,quorumPPM)
	decisive,err:=addPower(tally.Yes,tally.No);if err!=nil{return GovernanceTally{},err}
	tally.Passed=tally.QuorumReached && ratioAtLeast(tally.Yes,decisive,passPPM)
	return tally,nil
}

type ProposalWindow struct {
	Deposit uint64 `json:"deposit"`
	StartHeight uint64 `json:"start_height"`
	EndHeight uint64 `json:"end_height"`
	ActivationHeight uint64 `json:"activation_height"`
}

func NewProposalWindow(currentHeight,deposit,requiredDeposit,votingBlocks,timelockBlocks uint64)(ProposalWindow,error){
	if requiredDeposit==0 || deposit<requiredDeposit || votingBlocks==0 || math.MaxUint64-currentHeight<votingBlocks{return ProposalWindow{},ErrInvalidGovernanceTally}
	end:=currentHeight+votingBlocks
	if math.MaxUint64-end<timelockBlocks{return ProposalWindow{},ErrArithmeticOverflow}
	return ProposalWindow{Deposit:deposit,StartHeight:currentHeight+1,EndHeight:end,ActivationHeight:end+timelockBlocks},nil
}
