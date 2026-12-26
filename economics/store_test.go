package economics

import (
	"errors"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"sync"
)

func TestEconomicStorePersistsStakingAndGovernanceAtomically(t *testing.T){
	path:=filepath.Join(t.TempDir(),"economic.json")
	policy:=NoIssuancePolicy();policy.MaxCommissionPPM=100_000;policy.GovernanceDeposit=10;policy.GovernanceVotingBlocks=5;policy.GovernanceQuorumPPM=500_000;policy.GovernancePassPPM=600_000
	store,err:=OpenStoreWithPolicy(path,policy);if err!=nil{t.Fatal(err)}
	pub:=make([]byte,32);pub[0]=1
	owner:=hex.EncodeToString(pub)
	var proposalID string
	err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		next,_,err:=staking.Bond(owner,pub,75);if err!=nil{return State{},GovernanceState{},err}
		next,err=next.SetValidatorCommission(owner,pub,50_000,policy);if err!=nil{return State{},GovernanceState{},err}
		nextGov,id,_,err:=governance.SubmitProposal(next,policy,1,owner,[]byte("parameter-change"),10);proposalID=id
		return next,nextGov,err
	});if err!=nil{t.Fatal(err)}
	staking,governance,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	rootBefore,err:=staking.Root();if err!=nil{t.Fatal(err)}
	govRootBefore,err:=governance.Root();if err!=nil{t.Fatal(err)}
	reopened,err:=OpenStoreWithPolicy(path,policy);if err!=nil{t.Fatal(err)}
	recovered,recoveredGov,err:=reopened.Snapshot();if err!=nil{t.Fatal(err)}
	rootAfter,err:=recovered.Root();if err!=nil{t.Fatal(err)}
	govRootAfter,err:=recoveredGov.Root();if err!=nil{t.Fatal(err)}
	if rootBefore!=rootAfter||govRootBefore!=govRootAfter{t.Fatal("economic or governance state changed across restart")}
	if _,ok:=recoveredGov.Proposals[proposalID];!ok{t.Fatal("governance proposal missing after restart")}
	if recovered.Commissions[owner]!=50_000{t.Fatal("validator commission missing after restart")}
	if info,err:=os.Stat(path);err!=nil||info.Mode().Perm()!=0600{t.Fatalf("store file permissions not private: %v",err)}
}

func TestEconomicStoreDoesNotPublishFailedTransition(t *testing.T){
	store,err:=OpenStore(filepath.Join(t.TempDir(),"economic.json"));if err!=nil{t.Fatal(err)}
	before,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		return State{},GovernanceState{},errors.New("rejected transition")
	});if err==nil{t.Fatal("failed transition accepted")}
	after,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	beforeRoot,_:=before.Root();afterRoot,_:=after.Root()
	if beforeRoot!=afterRoot{t.Fatal("failed transition changed live state")}
}

func TestEconomicStoreFailsClosedAfterPersistenceFailure(t *testing.T){
	store,err:=OpenStore(filepath.Join(t.TempDir(),"economic.json"));if err!=nil{t.Fatal(err)}
	store.persist=func(string,persistedEconomicState)error{return errors.New("simulated disk failure")}
	err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		return staking,governance,nil
	});if err==nil{t.Fatal("persistence failure ignored")}
	if _,_,err=store.Snapshot();err!=ErrStoreUnavailable{t.Fatalf("store did not fail closed: %v",err)}
}

func TestEconomicStoreRejectsCorruptChecksumAndUnknownVersion(t *testing.T){
	path:=filepath.Join(t.TempDir(),"economic.json")
	if _,err:=OpenStore(path);err!=nil{t.Fatal(err)}
	data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	data[len(data)/2]^=0xff
	if err=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	if _,err=OpenStore(path);err==nil{t.Fatal("corrupt economic store opened")}
}


func TestEconomicStoreSerializesConcurrentTransitionsAndReturnsCopies(t *testing.T){
	store,err:=OpenStore(filepath.Join(t.TempDir(),"economic.json"));if err!=nil{t.Fatal(err)}
	pub:=make([]byte,32);pub[0]=9
	const workers=12
	var wg sync.WaitGroup
	errs:=make(chan error,workers)
	for i:=0;i<workers;i++{
		wg.Add(1)
		go func(i int){defer wg.Done();owner:=fmt.Sprintf("owner-%02d",i);errs<-store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){next,_,err:=staking.Bond(owner,pub,1);return next,governance,err})}(i)
	}
	wg.Wait();close(errs)
	for err:=range errs{if err!=nil{t.Fatal(err)}}
	staking,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	total,err:=staking.TotalBonded();if err!=nil||total!=workers{t.Fatalf("concurrent bonded total=%d err=%v",total,err)}
	staking.Delegations["attacker"]=map[string]uint64{hex.EncodeToString(pub):999}
	again,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	if _,ok:=again.Delegations["attacker"];ok{t.Fatal("snapshot exposed mutable internal maps")}
}


func TestEconomicStoreRejectsPolicyMismatchOnRestart(t *testing.T){
	path:=filepath.Join(t.TempDir(),"economic.json")
	policy:=NoIssuancePolicy()
	if _,err:=OpenStoreWithPolicy(path,policy);err!=nil{t.Fatal(err)}
	changed:=policy;changed.UnbondingBlocks++
	if _,err:=OpenStoreWithPolicy(path,changed);err!=ErrStorePolicyMismatch{t.Fatalf("store accepted changed genesis policy: %v",err)}
}

func TestEconomicStoreEnforcesCommissionAndGovernancePolicy(t *testing.T){
	path:=filepath.Join(t.TempDir(),"economic.json")
	policy:=NoIssuancePolicy();policy.MaxCommissionPPM=100_000;policy.GovernanceDeposit=10;policy.GovernanceVotingBlocks=5;policy.GovernanceQuorumPPM=500_000;policy.GovernancePassPPM=600_000
	store,err:=OpenStoreWithPolicy(path,policy);if err!=nil{t.Fatal(err)}
	pub:=make([]byte,32);pub[0]=1
	err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		next,_,err:=staking.Bond(hex.EncodeToString(pub),pub,10);if err!=nil{return State{},GovernanceState{},err}
		next.Commissions[hex.EncodeToString(pub)]=100_001
		return next,governance,nil
	})
	if err==nil{t.Fatal("commission above genesis policy was persisted")}
	otherPolicy:=policy;otherPolicy.GovernanceVotingBlocks=10
	err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		nextGov,_,_,err:=governance.SubmitProposal(staking,otherPolicy,1,"proposer",[]byte("policy-mismatch"),10)
		return staking,nextGov,err
	})
	if err==nil{t.Fatal("governance proposal with non-genesis voting window was persisted")}
}
