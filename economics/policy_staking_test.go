package economics

import (
	"testing"
	"encoding/hex"
)

func TestPolicyValidationAndNoIssuanceDefaults(t *testing.T){
	p:=NoIssuancePolicy()
	if err:=p.Validate(1000);err!=nil{t.Fatal(err)}
	p.BlockReward=1
	if err:=p.Validate(1000);err==nil{t.Fatal("reward policy without a supply cap accepted")}
	p.MaxSupply=999
	if err:=p.Validate(1000);err==nil{t.Fatal("maximum supply below initial supply accepted")}
	p.MaxSupply=2000
	p.SlashDoubleSignPPM=1_000_001
	if err:=p.Validate(1000);err==nil{t.Fatal("slash rate above one million ppm accepted")}
}

func TestValidatorSelectionDeterministicAndCapped(t *testing.T){
	pubs:=[][]byte{make([]byte,32),make([]byte,32),make([]byte,32)}
	pubs[0][31]=3;pubs[1][31]=1;pubs[2][31]=2
	p:=NoIssuancePolicy();p.MaxValidators=2;p.MaxPowerPerValidator=50;p.MaxCommissionPPM=200_000
	stakes:=[]ValidatorStake{
		{PublicKey:pubs[0],SelfBond:10,TotalBonded:100,CommissionPPM:100_000},
		{PublicKey:pubs[1],SelfBond:10,TotalBonded:100,CommissionPPM:200_000},
		{PublicKey:pubs[2],SelfBond:5,TotalBonded:40},
	}
	set,selected,err:=ValidatorSetFromStake(stakes,p);if err!=nil{t.Fatal(err)}
	if set.Len()!=2||len(selected)!=2{t.Fatalf("selected %d validators",len(selected))}
	if selected[0].PublicKey!=hex.EncodeToString(pubs[1])||selected[1].PublicKey!=hex.EncodeToString(pubs[0]){t.Fatal("equal-stake tie-break was not public-key ascending")}
	if selected[0].Power!=50||selected[1].Power!=50{t.Fatal("validator power cap not applied")}
}

func TestValidatorSelectionRejectsDuplicatesAndInvalidStake(t *testing.T){
	p:=NoIssuancePolicy()
	pub:=make([]byte,32);pub[0]=1
	_,_,err:=ValidatorSetFromStake([]ValidatorStake{{PublicKey:pub,SelfBond:1,TotalBonded:2},{PublicKey:pub,SelfBond:1,TotalBonded:2}},p)
	if err==nil{t.Fatal("duplicate validator key accepted")}
	_,_,err=ValidatorSetFromStake([]ValidatorStake{{PublicKey:pub,SelfBond:3,TotalBonded:2}},p)
	if err==nil{t.Fatal("self bond above total stake accepted")}
	_,_,err=ValidatorSetFromStake([]ValidatorStake{{PublicKey:pub,SelfBond:0,TotalBonded:2}},p)
	if err!=ErrNoEligibleValidators{t.Fatalf("expected no eligible validators, got %v",err)}
}

func TestUnbondingReleaseAndSlashingMath(t *testing.T){
	pub:=make([]byte,32);pub[0]=1
	entry,err:=NewUnbondingEntry("owner",pub,100,10,20);if err!=nil{t.Fatal(err)}
	if entry.Withdrawable(29)||!entry.Withdrawable(30){t.Fatal("unbonding release height incorrect")}
	if _,err:=NewUnbondingEntry("owner",pub,1,^uint64(0),1);err==nil{t.Fatal("unbonding height overflow accepted")}
	slashed,remaining,err:=SlashAmount(1000,50_000);if err!=nil{t.Fatal(err)}
	if slashed!=50||remaining!=950{t.Fatalf("slash result %d/%d",slashed,remaining)}
	slashed,remaining,err=SlashAmount(1000,1_000_000);if err!=nil{t.Fatal(err)}
	if slashed!=1000||remaining!=0{t.Fatal("full slash calculation incorrect")}
	if _,_,err:=SlashAmount(100,1_000_001);err==nil{t.Fatal("invalid slash rate accepted")}
}

func TestSupplyInvariantAndCap(t *testing.T){
	if err:=CheckSupply(1000,100,50,1050,1100);err!=nil{t.Fatal(err)}
	if err:=CheckSupply(1000,100,50,1049,1100);err==nil{t.Fatal("broken supply invariant accepted")}
	if err:=CheckSupply(1000,101,0,1101,1100);err==nil{t.Fatal("maximum supply exceeded")}
	if err:=CheckSupply(^uint64(0),1,0,0,0);err==nil{t.Fatal("supply arithmetic overflow accepted")}
}

func TestValidatorSelectionRejectsAggregateStakeOverflow(t *testing.T){
	p:=NoIssuancePolicy()
	a:=make([]byte,32);a[0]=1
	b:=make([]byte,32);b[0]=2
	_,_,err:=ValidatorSetFromStake([]ValidatorStake{{PublicKey:a,SelfBond:1,TotalBonded:^uint64(0)},{PublicKey:b,SelfBond:1,TotalBonded:1}},p)
	if err!=ErrArithmeticOverflow{t.Fatalf("expected aggregate stake overflow, got %v",err)}
}
