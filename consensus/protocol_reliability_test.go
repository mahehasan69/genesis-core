package consensus
import "testing"
func TestConsensusQuorumCommitsAcrossEveryVoteArrivalOrder(t *testing.T) {
 orders := [][3]int{{0,1,2},{0,2,1},{1,0,2},{1,2,0},{2,0,1},{2,1,0}}
 for _, order := range orders { t.Run(string(rune('a'+order[0]))+string(rune('a'+order[1]))+string(rune('a'+order[2])),func(t *testing.T){
  engine,keys,validators:=makeEngine(t)
  proposal:=proposalForRound(t,keys,validators,0,"reliable-block")
  if err:=engine.AcceptProposal(proposal,func(string)error{return nil});err!=nil{t.Fatal(err)}
  for _,i:=range order { action,err:=engine.AddVote(makeVote(t,keys[i],0,Prevote,"reliable-block"));if err!=nil{t.Fatal(err)};if i==order[2]&&action.Kind!=ActionPrecommit{t.Fatalf("prevote quorum: %+v",action)} }
  for _,i:=range order { action,err:=engine.AddVote(makeVote(t,keys[i],0,Precommit,"reliable-block"));if err!=nil{t.Fatal(err)};if i==order[2]&&action.Kind!=ActionCommit{t.Fatalf("precommit quorum: %+v",action)} }
  if engine.CommittedBlock()!="reliable-block"{t.Fatalf("committed %q",engine.CommittedBlock())}
 })}
}
