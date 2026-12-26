package economics

import (
	"encoding/hex"
	"path/filepath"
	"testing"
)

func TestEconomicStoreApplyBlockAdvancesAndRecoversCanonicalStakingState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "economic.json")
	policy := NoIssuancePolicy()
	store, err := OpenStoreWithPolicy(path, policy)
	if err != nil { t.Fatal(err) }
	pub := make([]byte, 32)
	pub[0] = 7
	owner := hex.EncodeToString(pub)

	changes, rewards, err := store.ApplyBlock(1, 100, []StakingOperation{{
		Owner: owner, ValidatorPublicKey: pub, Action: StakingBond, Amount: 25,
	}}, nil)
	if err != nil { t.Fatal(err) }
	if changes.Debits[owner] != 25 || rewards.TotalMinted != 0 { t.Fatal("unexpected economic block outputs") }
	state, _, err := store.Snapshot()
	if err != nil { t.Fatal(err) }
	if state.Height != 1 || state.Delegations[owner][owner] != 25 { t.Fatal("economic block was not applied") }
	before, err := state.Root()
	if err != nil { t.Fatal(err) }

	reopened, err := OpenStoreWithPolicy(path, policy)
	if err != nil { t.Fatal(err) }
	recovered, _, err := reopened.Snapshot()
	if err != nil { t.Fatal(err) }
	after, err := recovered.Root()
	if err != nil { t.Fatal(err) }
	if before != after { t.Fatal("economic block state changed after restart") }

	if _, _, err = reopened.ApplyBlock(3, 100, nil, nil); err == nil {
		t.Fatal("economic store accepted a skipped block height")
	}
	unchanged, _, err := reopened.Snapshot()
	if err != nil { t.Fatal(err) }
	if unchanged.Height != 1 { t.Fatal("rejected height changed persisted state") }
}
