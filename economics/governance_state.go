package economics

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
)

type ProposalStatus uint8
const (
	ProposalVoting ProposalStatus = iota+1
	ProposalPassed
	ProposalRejected
	ProposalActivated
)

type Proposal struct {
	ID string
	Proposer string
	Payload []byte
	PayloadHash string
	Window ProposalWindow
	Deposit uint64
	Status ProposalStatus
}

type GovernanceState struct {
	Proposals map[string]Proposal
	Votes map[string]map[string]WeightedVote
}

func NewGovernanceState()GovernanceState{
	return GovernanceState{Proposals:make(map[string]Proposal),Votes:make(map[string]map[string]WeightedVote)}
}

func (g GovernanceState) clone()GovernanceState{
	out:=NewGovernanceState()
	for id,proposal:=range g.Proposals{proposal.Payload=append([]byte(nil),proposal.Payload...);out.Proposals[id]=proposal}
	for id,votes:=range g.Votes{copyVotes:=make(map[string]WeightedVote,len(votes));for voter,vote:=range votes{copyVotes[voter]=vote};out.Votes[id]=copyVotes}
	return out
}

func (g GovernanceState) SubmitProposal(policy Policy,currentHeight uint64,proposer string,payload []byte,deposit uint64)(GovernanceState,string,BalanceChanges,error){
	if proposer==""||len(payload)==0||policy.GovernanceDeposit==0{return GovernanceState{},"",BalanceChanges{},ErrInvalidGovernanceTally}
	window,err:=NewProposalWindow(currentHeight,deposit,policy.GovernanceDeposit,policy.GovernanceVotingBlocks,policy.GovernanceTimelockBlocks)
	if err!=nil{return GovernanceState{},"",BalanceChanges{},err}
	sum:=sha256.Sum256(payload);id:=hex.EncodeToString(sum[:])
	if _,exists:=g.Proposals[id];exists{return GovernanceState{},"",BalanceChanges{},ErrInvalidGovernanceTally}
	next:=g.clone()
	next.Proposals[id]=Proposal{ID:id,Proposer:proposer,Payload:append([]byte(nil),payload...),PayloadHash:id,Window:window,Deposit:deposit,Status:ProposalVoting}
	next.Votes[id]=make(map[string]WeightedVote)
	return next,id,BalanceChanges{Debits:map[string]uint64{proposer:deposit},Credits:map[string]uint64{}},nil
}

func (g GovernanceState) CastVote(staking State,proposalID,voter string,option VoteOption,height uint64)(GovernanceState,error){
	proposal,ok:=g.Proposals[proposalID]
	if !ok||proposal.Status!=ProposalVoting||height<proposal.Window.StartHeight||height>proposal.Window.EndHeight||voter==""{return GovernanceState{},ErrInvalidGovernanceTally}
	power,err:=staking.PowerForOwner(voter);if err!=nil||power==0{return GovernanceState{},ErrInvalidGovernanceTally}
	if option<VoteYes||option>VoteAbstain{return GovernanceState{},ErrInvalidGovernanceTally}
	next:=g.clone()
	if next.Votes[proposalID]==nil{next.Votes[proposalID]=make(map[string]WeightedVote)}
	if _,exists:=next.Votes[proposalID][voter];exists{return GovernanceState{},ErrInvalidGovernanceTally}
	next.Votes[proposalID][voter]=WeightedVote{Voter:voter,Power:power,Option:option}
	return next,nil
}

func (g GovernanceState) FinalizeProposal(staking State,policy Policy,proposalID string,height uint64)(GovernanceState,GovernanceTally,error){
	proposal,ok:=g.Proposals[proposalID]
	if !ok||proposal.Status!=ProposalVoting||height<=proposal.Window.EndHeight{return GovernanceState{},GovernanceTally{},ErrInvalidGovernanceTally}
	totalBonded,err:=staking.TotalBonded();if err!=nil{return GovernanceState{},GovernanceTally{},err}
	votes:=make([]WeightedVote,0,len(g.Votes[proposalID]))
	for _,vote:=range g.Votes[proposalID]{votes=append(votes,vote)}
	sort.Slice(votes,func(i,j int)bool{return votes[i].Voter<votes[j].Voter})
	tally,err:=TallyGovernanceVotes(votes,totalBonded,policy.GovernanceQuorumPPM,policy.GovernancePassPPM);if err!=nil{return GovernanceState{},GovernanceTally{},err}
	next:=g.clone()
	if tally.Passed{proposal.Status=ProposalPassed}else{proposal.Status=ProposalRejected}
	next.Proposals[proposalID]=proposal
	return next,tally,nil
}

func (g GovernanceState) ActivateProposal(proposalID string,height uint64)(GovernanceState,[]byte,BalanceChanges,error){
	proposal,ok:=g.Proposals[proposalID]
	if !ok||proposal.Status!=ProposalPassed||height<proposal.Window.ActivationHeight{return GovernanceState{},nil,BalanceChanges{},ErrInvalidGovernanceTally}
	next:=g.clone();proposal.Status=ProposalActivated;next.Proposals[proposalID]=proposal
	return next,append([]byte(nil),proposal.Payload...),BalanceChanges{Debits:map[string]uint64{},Credits:map[string]uint64{proposal.Proposer:proposal.Deposit}},nil
}

func (g GovernanceState) Validate()error{
	for id,proposal:=range g.Proposals{
		sum:=sha256.Sum256(proposal.Payload)
		if id==""||id!=proposal.ID||id!=proposal.PayloadHash||hex.EncodeToString(sum[:])!=id||proposal.Proposer==""||len(proposal.Payload)==0||
			proposal.Deposit==0||proposal.Window.StartHeight==0||proposal.Window.EndHeight<proposal.Window.StartHeight||
			proposal.Window.ActivationHeight<proposal.Window.EndHeight||proposal.Status<ProposalVoting||proposal.Status>ProposalActivated{return ErrInvalidGovernanceTally}
		for voter,vote:=range g.Votes[id]{if voter==""||vote.Voter!=voter||vote.Power==0||vote.Option<VoteYes||vote.Option>VoteAbstain{return ErrInvalidGovernanceTally}}
	}
	for id:=range g.Votes{if _,ok:=g.Proposals[id];!ok{return ErrInvalidGovernanceTally}}
	return nil
}

func (g GovernanceState) Root()(string,error){
	if err:=g.Validate();err!=nil{return "",err}
	data:=[]byte("GENESIS-GOVERNANCE-STATE-v1")
	ids:=make([]string,0,len(g.Proposals));for id:=range g.Proposals{ids=append(ids,id)};sort.Strings(ids)
	data=appendUint64(data,uint64(len(ids)))
	for _,id:=range ids{
		p:=g.Proposals[id]
		data=appendBytes(data,[]byte(id));data=appendBytes(data,[]byte(p.Proposer));data=appendBytes(data,p.Payload)
		data=appendUint64(data,p.Deposit);data=appendUint64(data,p.Window.StartHeight);data=appendUint64(data,p.Window.EndHeight);data=appendUint64(data,p.Window.ActivationHeight);data=append(data,byte(p.Status))
		voters:=make([]string,0,len(g.Votes[id]));for voter:=range g.Votes[id]{voters=append(voters,voter)};sort.Strings(voters)
		data=appendUint64(data,uint64(len(voters)))
		for _,voter:=range voters{vote:=g.Votes[id][voter];data=appendBytes(data,[]byte(voter));data=appendUint64(data,vote.Power);data=append(data,byte(vote.Option))}
	}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}

var _ = bytes.Compare
var _ = math.MaxUint64
