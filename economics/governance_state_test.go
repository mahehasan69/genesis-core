package economics

import "testing"

func governanceFixture(t *testing.T)(State,Policy){
	t.Helper()
	a:=make([]byte,32);a[0]=1
	b:=make([]byte,32);b[0]=2
	staking:=NewState()
	var err error
	staking,_,err=staking.Bond("alice",a,60);if err!=nil{t.Fatal(err)}
	staking,_,err=staking.Bond("bob",b,40);if err!=nil{t.Fatal(err)}
	policy:=NoIssuancePolicy()
	policy.GovernanceDeposit=10
	policy.GovernanceVotingBlocks=2
	policy.GovernanceQuorumPPM=500_000
	policy.GovernancePassPPM=600_000
	policy.GovernanceTimelockBlocks=2
	return staking,policy
}

func TestGovernanceProposalSnapshotsPowerAndActivatesAfterTimelock(t *testing.T){
	staking,policy:=governanceFixture(t)
	gov:=NewGovernanceState()
	gov,id,deposit,err:=gov.SubmitProposal(staking,policy,10,"alice",[]byte("set-max-validators=80"),10)
	if err!=nil{t.Fatal(err)}
	if deposit.Debits["alice"]!=10{t.Fatal("proposal deposit debit missing")}
	// Changes in stake after proposal creation do not change its voting snapshot.
	b:=make([]byte,32);b[0]=2
	staking,_,err=staking.Bond("bob",b,100);if err!=nil{t.Fatal(err)}
	gov,err=gov.CastVote(id,"alice",VoteYes,11);if err!=nil{t.Fatal(err)}
	gov,err=gov.CastVote(id,"bob",VoteNo,12);if err!=nil{t.Fatal(err)}
	if _,err=gov.CastVote(id,"alice",VoteNo,12);err==nil{t.Fatal("duplicate governance vote accepted")}
	gov,tally,refund,err:=gov.FinalizeProposal(policy,id,13);if err!=nil{t.Fatal(err)}
	if !tally.QuorumReached||!tally.Passed||tally.Yes!=60||tally.No!=40{t.Fatalf("wrong snapshot tally: %+v",tally)}
	if len(refund.Credits)!=0{t.Fatal("passed proposal deposit refunded before activation")}
	if _,_,_,err:=gov.ActivateProposal(id,13);err==nil{t.Fatal("proposal activated before timelock")}
	gov,payload,refund,err:=gov.ActivateProposal(id,14);if err!=nil{t.Fatal(err)}
	if string(payload)!="set-max-validators=80"||refund.Credits["alice"]!=10{t.Fatal("proposal activation payload or deposit refund incorrect")}
	if err:=gov.Validate();err!=nil{t.Fatal(err)}
	if _,err:=gov.Root();err!=nil{t.Fatal(err)}
}

func TestRejectedGovernanceProposalRefundsDeposit(t *testing.T){
	staking,policy:=governanceFixture(t)
	gov:=NewGovernanceState()
	var id string
	var changes BalanceChanges
	var err error
	gov,id,changes,err=gov.SubmitProposal(staking,policy,10,"alice",[]byte("change-fees"),10);if err!=nil{t.Fatal(err)}
	if changes.Debits["alice"]!=10{t.Fatal("deposit debit missing")}
	gov,err=gov.CastVote(id,"alice",VoteNo,11);if err!=nil{t.Fatal(err)}
	gov,err=gov.CastVote(id,"bob",VoteYes,11);if err!=nil{t.Fatal(err)}
	gov,tally,refund,err:=gov.FinalizeProposal(policy,id,13);if err!=nil{t.Fatal(err)}
	if tally.Passed{t.Fatal("rejected proposal passed")}
	if refund.Credits["alice"]!=10{t.Fatal("rejected proposal deposit not refunded")}
	if _,_,_,err:=gov.ActivateProposal(id,14);err==nil{t.Fatal("rejected proposal activated")}
}

func TestGovernanceStateRejectsCorruptSnapshotAndDuplicatePayload(t *testing.T){
	staking,policy:=governanceFixture(t)
	gov:=NewGovernanceState()
	gov,id,_,err:=gov.SubmitProposal(staking,policy,10,"alice",[]byte("same payload"),10);if err!=nil{t.Fatal(err)}
	if _,_,_,err:=gov.SubmitProposal(staking,policy,10,"bob",[]byte("same payload"),10);err==nil{t.Fatal("duplicate proposal payload accepted")}
	gov.VotingPowerSnapshots[id]["alice"]++
	if err:=gov.Validate();err==nil{t.Fatal("corrupt voting power snapshot accepted")}
}


func TestGovernanceStateRequiresVotingPowerSnapshot(t *testing.T){
	staking,policy:=governanceFixture(t)
	gov,id,_,err:=NewGovernanceState().SubmitProposal(staking,policy,10,"alice",[]byte("snapshot-required"),10);if err!=nil{t.Fatal(err)}
	delete(gov.VotingPowerSnapshots,id)
	if err:=gov.Validate();err==nil{t.Fatal("proposal without a voting-power snapshot accepted")}
}


func TestGovernanceRejectsInvalidNetworkPolicy(t *testing.T){
	staking,policy:=governanceFixture(t)
	policy.GovernancePassPPM=100_000
	if _,_,_,err:=NewGovernanceState().SubmitProposal(staking,policy,10,"alice",[]byte("invalid-policy"),10);err==nil{t.Fatal("proposal accepted under invalid governance policy")}
}


func TestGovernanceStateRejectsVotesOutsideCommittedWindow(t *testing.T){
	staking,policy:=governanceFixture(t)
	gov,id,_,err:=NewGovernanceState().SubmitProposal(staking,policy,10,"alice",[]byte("vote-height"),10);if err!=nil{t.Fatal(err)}
	gov,err=gov.CastVote(id,"alice",VoteYes,11);if err!=nil{t.Fatal(err)}
	vote:=gov.Votes[id]["alice"];vote.Height=999;gov.Votes[id]["alice"]=vote
	if err:=gov.Validate();err==nil{t.Fatal("vote outside proposal window accepted in persisted state")}
}
