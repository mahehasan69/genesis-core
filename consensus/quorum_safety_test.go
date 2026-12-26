package consensus

import "testing"

// Strict greater-than-two-thirds weighted quorums must intersect in more than
// one-third of total voting power. Exhaustively checks every pair of subsets
// for several small weighted validator sets.
func TestWeightedQuorumsAlwaysIntersectAboveOneThird(t *testing.T) {
	powerSets := [][]uint64{
		{1, 1, 1},
		{1, 1, 1, 1},
		{4, 3, 2, 1},
		{7, 5, 3, 2, 1},
		{9, 1, 1, 1, 1, 1},
		{8, 8, 3, 2, 1, 1},
	}
	for _, powers := range powerSets {
		var total uint64
		for _, p := range powers { total += p }
		quorum := (total/3)*2 + ((total%3)*2)/3 + 1
		subsets := 1 << len(powers)
		var quorums []uint64
		for mask := 0; mask < subsets; mask++ {
			var sum uint64
			for i, p := range powers { if mask&(1<<i) != 0 { sum += p } }
			if sum >= quorum { quorums = append(quorums, uint64(mask)) }
		}
		for i, a := range quorums {
			for _, b := range quorums[i:] {
				var intersection uint64
				for bit, p := range powers {
					if a&(1<<bit) != 0 && b&(1<<bit) != 0 { intersection += p }
				}
				if intersection*3 <= total {
					t.Fatalf("quorum intersection too small: powers=%v a=%b b=%b intersection=%d total=%d", powers, a, b, intersection, total)
				}
			}
		}
	}
}


// TestConflictingQuorumsCannotAvoidHonestIntersection enumerates every
// Byzantine subset with at most one-third power and every pair of strict
// greater-than-two-thirds quorums for the bounded weighted fixtures.
func TestConflictingQuorumsCannotAvoidHonestIntersection(t *testing.T) {
	powerSets:=[][]uint64{{1,1,1},{1,1,1,1},{4,3,2,1},{7,5,3,2,1},{8,8,3,2,1,1}}
	for _,powers:=range powerSets{
		var total uint64
		for _,power:=range powers{total+=power}
		quorum:=(2*total)/3+1
		count:=1<<len(powers)
		var quorumMasks []int
		for mask:=0;mask<count;mask++{
			var power uint64
			for i,p:=range powers{if mask&(1<<i)!=0{power+=p}}
			if power>=quorum{quorumMasks=append(quorumMasks,mask)}
		}
		for aIndex,a:=range quorumMasks{
			for _,b:=range quorumMasks[aIndex:]{
				intersection:=a&b
				var intersectionPower uint64
				for i,p:=range powers{if intersection&(1<<i)!=0{intersectionPower+=p}}
				if intersectionPower*3<=total{t.Fatalf("quorums do not intersect above one-third: powers=%v a=%b b=%b intersection=%d",powers,a,b,intersectionPower)}
				for byzantine:=0;byzantine<count;byzantine++{
					var faultyPower uint64
					for i,p:=range powers{if byzantine&(1<<i)!=0{faultyPower+=p}}
					if faultyPower*3>total{continue}
					honestIntersection:=intersection &^ byzantine
					if honestIntersection==0{
						t.Fatalf("conflicting certificates could share only Byzantine signers: powers=%v a=%b b=%b byzantine=%b",powers,a,b,byzantine)
					}
				}
			}
		}
	}
}
