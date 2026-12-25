package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"
)

func testValidator(t *testing.T, power uint64) (Validator, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	return Validator{PublicKey: pub, Power: power}, priv
}

func TestWeightedProposerIsDeterministic(t *testing.T) {
	a, _ := testValidator(t, 1)
	b, _ := testValidator(t, 2)
	set, err := NewValidatorSet([]Validator{b, a})
	if err != nil { t.Fatal(err) }
	again, err := NewValidatorSet([]Validator{a, b})
	if err != nil { t.Fatal(err) }
	for h := uint64(0); h < 20; h++ {
		for r := uint64(0); r < 3; r++ {
			if string(set.Proposer(h,r).PublicKey) != string(again.Proposer(h,r).PublicKey) { t.Fatal("non-deterministic proposer") }
		}
	}
}

func TestQuorumStrictlyExceedsTwoThirds(t *testing.T) {
	a, ka := testValidator(t,1); b, kb := testValidator(t,1); c, kc := testValidator(t,1)
	set,err:=NewValidatorSet([]Validator{a,b,c}); if err!=nil { t.Fatal(err) }
	var votes []Vote
	for _,key:=range []ed25519.PrivateKey{ka,kb} {
		v:=Vote{ChainID:"genesis-dev",Height:1,Step:Prevote,BlockHash:"block-A"}
		if err:=SignVote(&v,key);err!=nil { t.Fatal(err) }; votes=append(votes,v)
	}
	ok,err:=set.HasQuorum(votes,"genesis-dev",1,0,Prevote,"block-A")
	if err!=nil { t.Fatal(err) }
	if ok { t.Fatal("exactly two-thirds must not satisfy a strictly-greater-than-two-thirds quorum") }
	v:=Vote{ChainID:"genesis-dev",Height:1,Step:Prevote,BlockHash:"block-A"}
	if err:=SignVote(&v,kc);err!=nil { t.Fatal(err) }; votes=append(votes,v)
	ok,err=set.HasQuorum(votes,"genesis-dev",1,0,Prevote,"block-A")
	if err!=nil || !ok { t.Fatalf("three of three should satisfy quorum: ok=%v err=%v",ok,err) }
}

func TestDuplicateVoteCannotIncreasePower(t *testing.T) {
	a,ka:=testValidator(t,1); b,_:=testValidator(t,1); c,_:=testValidator(t,1)
	set,err:=NewValidatorSet([]Validator{a,b,c}); if err!=nil { t.Fatal(err) }
	v:=Vote{ChainID:"genesis-dev",Height:1,Step:Prevote,BlockHash:"block-A"}
	if err:=SignVote(&v,ka);err!=nil { t.Fatal(err) }
	_,err=set.HasQuorum([]Vote{v,v},"genesis-dev",1,0,Prevote,"block-A")
	if !errors.Is(err,ErrDuplicateVote) { t.Fatalf("expected duplicate vote error, got %v",err) }
}

func TestVoteRejectsWrongContext(t *testing.T) {
	a,ka:=testValidator(t,1); set,err:=NewValidatorSet([]Validator{a}); if err!=nil { t.Fatal(err) }
	v:=Vote{ChainID:"genesis-dev",Height:1,Step:Prevote,BlockHash:"block-A"}
	if err:=SignVote(&v,ka);err!=nil { t.Fatal(err) }
	_,err=set.HasQuorum([]Vote{v},"another-chain",1,0,Prevote,"block-A")
	if !errors.Is(err,ErrInvalidVote) { t.Fatalf("expected context rejection, got %v",err) }
}

func TestValidatorSetRejectsDuplicateAndZeroPower(t *testing.T) {
	a,_:=testValidator(t,1)
	if _,err:=NewValidatorSet([]Validator{a,a});!errors.Is(err,ErrDuplicateValidator){t.Fatalf("expected duplicate error, got %v",err)}
	a.Power=0
	if _,err:=NewValidatorSet([]Validator{a});!errors.Is(err,ErrInvalidValidator){t.Fatalf("expected invalid error, got %v",err)}
}
