package consensus

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRoundSnapshotRestoresSafetyBoundary(t *testing.T) {
	engine,keys,validators:=makeEngine(t)
	engine.lockedHash="block-A"
	for round:=uint64(0);round<3;round++ {
		for i:=0;i<3;i++ {
			_,advanced,err:=engine.AddTimeout(makeTimeout(t,keys[i],round))
			if err!=nil { t.Fatal(err) }
			if advanced != (i==2) { t.Fatalf("round %d timeout advancement at signer %d: %v",round,i,advanced) }
		}
	}
	path:=filepath.Join(t.TempDir(),"round.json")
	if err:=engine.SaveSnapshot(path);err!=nil{t.Fatal(err)}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	restored,err:=LoadRoundEngine(path,set);if err!=nil{t.Fatal(err)}
	if restored.Height()!=engine.Height()||restored.Round()!=engine.Round(){t.Fatal("height/round not restored")}
	hash,round:=restored.LockedBlock();if hash!="block-A"||round!=0{t.Fatalf("lock not restored: %s/%d",hash,round)}
}

func TestRoundSnapshotRejectsCorruptionAndWrongValidatorSet(t *testing.T) {
	engine,_,validators:=makeEngine(t)
	path:=filepath.Join(t.TempDir(),"round.json")
	if err:=engine.SaveSnapshot(path);err!=nil{t.Fatal(err)}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	data,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)}
	data[len(data)/2]^=1
	if err=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
	if _,err=LoadRoundEngine(path,set);err==nil{t.Fatal("expected checksum failure")}
	if err=engine.SaveSnapshot(path);err!=nil{t.Fatal(err)}
	other:=append([]Validator(nil),validators...);other[0].Power++
	otherSet,err:=NewValidatorSet(other);if err!=nil{t.Fatal(err)}
	if _,err=LoadRoundEngine(path,otherSet);err==nil{t.Fatal("expected validator-set mismatch")}
}

func TestRoundSnapshotPreservesCommitState(t *testing.T){
	engine,_,validators:=makeEngine(t)
	engine.lockedHash="block-A";engine.committedHash="block-A"
	path:=filepath.Join(t.TempDir(),"round.json")
	if err:=engine.SaveSnapshot(path);err!=nil{t.Fatal(err)}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	restored,err:=LoadRoundEngine(path,set);if err!=nil{t.Fatal(err)}
	if restored.CommittedBlock()!="block-A"{t.Fatal("commit marker not restored")}
}

func TestValidatorFingerprintIsOrderIndependent(t *testing.T) {
	_,_,validators:=makeEngine(t)
	forward,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	reversed:=append([]Validator(nil),validators...)
	for i,j:=0,len(reversed)-1;i<j;i,j=i+1,j-1{reversed[i],reversed[j]=reversed[j],reversed[i]}
	backward,err:=NewValidatorSet(reversed);if err!=nil{t.Fatal(err)}
	if forward.Fingerprint()!=backward.Fingerprint(){t.Fatal("canonical validator set fingerprint changed with input order")}
}
