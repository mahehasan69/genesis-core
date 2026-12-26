package economics

import (
	"testing"
)

func TestEconomicStateRootIsDeterministicAcrossMapOrder(t *testing.T){
	a:=make([]byte,32);a[0]=1
	b:=make([]byte,32);b[0]=2
	state1:=NewState()
	state1,_,_ = state1.Bond("owner-a",a,30)
	state1,_,_ = state1.Bond("owner-b",b,40)
	state1,err:=state1.Unbond("owner-a",a,10,5,10);if err!=nil{t.Fatal(err)}
	state1.CommunityPool=7;state1.MintedSupply=100;state1.BurnedSupply=3;state1.Height=20
	state2:=NewState()
	state2,_,_ = state2.Bond("owner-b",b,40)
	state2,_,_ = state2.Bond("owner-a",a,30)
	state2,err=state2.Unbond("owner-a",a,10,5,10);if err!=nil{t.Fatal(err)}
	state2.CommunityPool=7;state2.MintedSupply=100;state2.BurnedSupply=3;state2.Height=20
	root1,err:=state1.Root();if err!=nil{t.Fatal(err)}
	root2,err:=state2.Root();if err!=nil{t.Fatal(err)}
	if root1!=root2{t.Fatal("economic state root depends on map insertion order")}
	state2.CommunityPool++
	root3,err:=state2.Root();if err!=nil{t.Fatal(err)}
	if root3==root1{t.Fatal("economic state root ignored community pool change")}
}

func TestEconomicStateRootRejectsMalformedPositions(t *testing.T){
	state:=NewState()
	state.Delegations["owner"]=map[string]uint64{"not-a-public-key":1}
	if _,err:=state.Root();err==nil{t.Fatal("malformed validator key accepted in state commitment")}
	state=NewState()
	state.Unbondings=[]UnbondingEntry{{Owner:"owner",ValidatorPublicKey:make([]byte,32),Amount:1,CreatedHeight:10,ReleaseHeight:10}}
	if _,err:=state.Root();err==nil{t.Fatal("invalid unbonding release height accepted")}
}
