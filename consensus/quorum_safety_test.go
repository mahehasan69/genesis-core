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
