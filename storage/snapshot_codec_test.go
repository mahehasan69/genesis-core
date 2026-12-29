package storage

import (
	"encoding/json"
	"testing"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

func snapshotCodecFixture(t *testing.T) StateSnapshot {
	t.Helper()
	const chainID = "snapshot-codec-test"
	ledger, err := core.NewLedgerForChain(chainID, nil)
	if err != nil { t.Fatal(err) }
	genesis, err := ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(1, genesis.Hash, nil)
	block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
	block.AccountStateRoot, err = ledger.PreviewStateRoot(block)
	if err != nil { t.Fatal(err) }
	block.Hash = block.CalculateHash()
	snapshot, err := SealStateSnapshot(StateSnapshot{
		Version: 1, ChainID: chainID, Height: 1, Block: block,
		Certificate: consensus.CommitCertificate{ChainID: chainID, Height: 1, BlockHash: block.Hash},
		Accounts: map[string]core.Account{},
	})
	if err != nil { t.Fatal(err) }
	return snapshot
}

func TestSnapshotCodecRoundTrip(t *testing.T) {
	snapshot := snapshotCodecFixture(t)
	encoded, err := EncodeStateSnapshot(snapshot)
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeStateSnapshot(encoded)
	if err != nil { t.Fatal(err) }
	if decoded.SnapshotID != snapshot.SnapshotID || decoded.StateRoot != snapshot.StateRoot ||
		decoded.Block.Hash != snapshot.Block.Hash || decoded.Certificate.BlockHash != snapshot.Certificate.BlockHash {
		t.Fatal("snapshot round trip changed authenticated fields")
	}
}

func TestDecodeStateSnapshotRejectsUnknownFieldsAndTrailingJSON(t *testing.T) {
	encoded, err := EncodeStateSnapshot(snapshotCodecFixture(t))
	if err != nil { t.Fatal(err) }

	unknown := append([]byte(nil), encoded[:len(encoded)-1]...)
	unknown = append(unknown, []byte(`, "unexpected": true}`)...)
	if _, err := DecodeStateSnapshot(unknown); err == nil { t.Fatal("unknown snapshot field accepted") }

	trailing := append(append([]byte(nil), encoded...), []byte(" {}")...)
	if _, err := DecodeStateSnapshot(trailing); err == nil { t.Fatal("trailing JSON value accepted") }
}

func TestSnapshotCodecRejectsTamperedCommitments(t *testing.T) {
	encoded, err := EncodeStateSnapshot(snapshotCodecFixture(t))
	if err != nil { t.Fatal(err) }
	var raw map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil { t.Fatal(err) }
	raw["snapshot_id"] = "00"
	tampered, err := json.Marshal(raw)
	if err != nil { t.Fatal(err) }
	if _, err := DecodeStateSnapshot(tampered); err == nil { t.Fatal("tampered snapshot ID accepted") }
}
