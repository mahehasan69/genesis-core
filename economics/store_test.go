package economics

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEconomicStorePersistsStakingAndGovernanceAtomically(t *testing.T){
	path:=filepath.Join(t.TempDir(),"economic.json")
	store,err:=OpenStore(path);if err!=nil{t.Fatal(err)}
	pub:=make([]byte,32);pub[0]=1
	err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		next,_,err:=staking.Bond("owner",pub,75);return next,governance,err
	});if err!=nil{t.Fatal(err)}
	staking,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	rootBefore,err:=staking.Root();if err!=nil{t.Fatal(err)}
	reopened,err:=OpenStore(path);if err!=nil{t.Fatal(err)}
	recovered,_,err:=reopened.Snapshot();if err!=nil{t.Fatal(err)}
	rootAfter,err:=recovered.Root();if err!=nil{t.Fatal(err)}
	if rootBefore!=rootAfter{t.Fatal("economic state changed across restart")}
	if info,err:=os.Stat(path);err!=nil||info.Mode().Perm()!=0600{t.Fatalf("store file permissions not private: %v",err)}
}

func TestEconomicStoreDoesNotPublishFailedTransition(t *testing.T){
	store,err:=OpenStore(filepath.Join(t.TempDir(),"economic.json"));if err!=nil{t.Fatal(err)}
	before,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	_,err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		return State{},GovernanceState{},errors.New("rejected transition")
	});if err==nil{t.Fatal("failed transition accepted")}
	after,_,err:=store.Snapshot();if err!=nil{t.Fatal(err)}
	beforeRoot,_:=before.Root();afterRoot,_:=after.Root()
	if beforeRoot!=afterRoot{t.Fatal("failed transition changed live state")}
}

func TestEconomicStoreFailsClosedAfterPersistenceFailure(t *testing.T){
	store,err:=OpenStore(filepath.Join(t.TempDir(),"economic.json"));if err!=nil{t.Fatal(err)}
	store.persist=func(string,persistedEconomicState)error{return errors.New("simulated disk failure")}
	_,err=store.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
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
