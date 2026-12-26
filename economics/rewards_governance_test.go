package economics

import (
	"math"
	"testing"
	"encoding/hex"
)

func TestRewardDistributionIsDeterministicAndConservesMintedAmount(t *testing.T){
	a:=make([]byte,32);a[31]=2
	b:=make([]byte,32);b[31]=1
	shares:=[]RewardShare{{PublicKey:a,Power:2,CommissionPPM:100_000},{PublicKey:b,Power:1,CommissionPPM:200_000}}
	result,err:=CalculateBlockRewards(1000,100_000,shares);if err!=nil{t.Fatal(err)}
	if result.TotalMinted!=1000||len(result.Allocations)!=2{t.Fatal("wrong reward distribution shape")}
	if result.Allocations[0].ValidatorPublicKey!=hex.EncodeToString(b){t.Fatal("reward allocations are not sorted by validator key")}
	var allocated=result.CommunityPool
	for _,item:=range result.Allocations{
		if item.Commission+item.DelegatorPool!=item.Gross{t.Fatal("commission split does not conserve gross reward")}
		allocated+=item.Gross
	}
	if allocated!=1000{t.Fatalf("reward distribution created or lost units: %d",allocated)}
	reversed,err:=CalculateBlockRewards(1000,100_000,[]RewardShare{shares[1],shares[0]});if err!=nil{t.Fatal(err)}
	if reversed.Allocations[0]!=result.Allocations[0]||reversed.Allocations[1]!=result.Allocations[1]||reversed.CommunityPool!=result.CommunityPool{t.Fatal("reward distribution depends on input order")}
}

func TestRewardDistributionRejectsInvalidPowerAndOverflow(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	if _,err:=CalculateBlockRewards(1,0,nil);err==nil{t.Fatal("reward without validators accepted")}
	if _,err:=CalculateBlockRewards(1,1_000_001,[]RewardShare{{PublicKey:pub,Power:1}});err==nil{t.Fatal("invalid community tax accepted")}
	if _,err:=CalculateBlockRewards(1,0,[]RewardShare{{PublicKey:pub,Power:math.MaxUint64},{PublicKey:append([]byte(nil),pub...),Power:1}});err==nil{t.Fatal("duplicate validator accepted")}
	pub2:=make([]byte,32);pub2[0]=2
	if _,err:=CalculateBlockRewards(math.MaxUint64,0,[]RewardShare{{PublicKey:pub,Power:math.MaxUint64},{PublicKey:pub2,Power:math.MaxUint64}});err==nil{t.Fatal("total voting power overflow accepted")}
}

func TestGovernanceTallyUsesQuorumAndExcludesAbstainFromPassRatio(t *testing.T){
	votes:=[]WeightedVote{
		{Voter:"a",Power:40,Option:VoteYes},
		{Voter:"b",Power:20,Option:VoteNo},
		{Voter:"c",Power:20,Option:VoteAbstain},
	}
	result,err:=TallyGovernanceVotes(votes,100,500_000,600_000);if err!=nil{t.Fatal(err)}
	if !result.QuorumReached||!result.Passed{t.Fatalf("unexpected governance result: %+v",result)}
	result,err=TallyGovernanceVotes(votes,100,900_000,600_000);if err!=nil{t.Fatal(err)}
	if result.QuorumReached||result.Passed{t.Fatal("proposal passed without quorum")}
	result,err=TallyGovernanceVotes([]WeightedVote{{Voter:"a",Power:20,Option:VoteYes},{Voter:"b",Power:20,Option:VoteNo},{Voter:"c",Power:60,Option:VoteAbstain}},100,500_000,600_000);if err!=nil{t.Fatal(err)}
	if result.Passed{t.Fatal("abstentions incorrectly counted as yes votes")}
}

func TestGovernanceRejectsDuplicateVotesAndOverflow(t *testing.T){
	if _,err:=TallyGovernanceVotes([]WeightedVote{{Voter:"a",Power:10,Option:VoteYes},{Voter:"a",Power:10,Option:VoteNo}},100,500_000,500_000);err==nil{t.Fatal("duplicate voter accepted")}
	if _,err:=TallyGovernanceVotes([]WeightedVote{{Voter:"a",Power:80,Option:VoteYes},{Voter:"b",Power:30,Option:VoteNo}},100,500_000,500_000);err==nil{t.Fatal("votes above bonded power accepted")}
	if _,err:=TallyGovernanceVotes([]WeightedVote{{Voter:"a",Power:math.MaxUint64,Option:VoteYes},{Voter:"b",Power:1,Option:VoteNo}},math.MaxUint64,500_000,500_000);err==nil{t.Fatal("tally overflow accepted")}
}

func TestGovernanceProposalWindowAndOverflow(t *testing.T){
	window,err:=NewProposalWindow(100,50,50,20,10);if err!=nil{t.Fatal(err)}
	if window.StartHeight!=101||window.EndHeight!=120||window.ActivationHeight!=130{t.Fatalf("unexpected proposal window: %+v",window)}
	if _,err:=NewProposalWindow(100,49,50,20,10);err==nil{t.Fatal("underfunded proposal accepted")}
	if _,err:=NewProposalWindow(math.MaxUint64-2,50,50,2,1);err==nil{t.Fatal("proposal window overflow accepted")}
}


func TestEconomicSupplyReconcilesEveryCompartment(t *testing.T){
	if err:=CheckEconomicSupply(1000,101,0,990,100,0,11,1200);err!=nil{t.Fatalf("valid supply rejected: %v",err)}
	if err:=CheckEconomicSupply(1000,101,4,900,80,10,107,1200);err==nil{t.Fatal("unbalanced economic supply accepted")}
	if err:=CheckEconomicSupply(1000,300,0,900,100,0,300,1200);err!=ErrMaximumSupplyExceeded{t.Fatalf("expected max supply error, got %v",err)}
	if err:=CheckEconomicSupply(math.MaxUint64,1,0,0,0,0,0,0);err!=ErrArithmeticOverflow{t.Fatalf("expected overflow, got %v",err)}
}

func TestEconomicSupplyIncludesBondedUnbondingCommunityAndBurned(t *testing.T){
	// 80 initially issued: 72 remains bonded, 4 was burned, 4 moved to community.
	if err:=CheckEconomicSupply(80,0,4,0,54,18,4,80);err!=nil{t.Fatalf("slash supply did not reconcile: %v",err)}
}
