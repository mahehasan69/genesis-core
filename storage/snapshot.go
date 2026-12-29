package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mahehasan69/genesis-core/consensus"
	"github.com/mahehasan69/genesis-core/core"
)

var (
	ErrInvalidSnapshot = errors.New("invalid authenticated state snapshot")
	ErrSnapshotTooLarge = errors.New("state snapshot exceeds size limit")
)

const maxSnapshotBytes = 256 << 20

// StateSnapshot is a portable account-state checkpoint. Its block and commit
// certificate authenticate the height; StateRoot authenticates the account map.
type StateSnapshot struct {
	Version uint32 `json:"version"`
	ChainID string `json:"chain_id"`
	Height uint64 `json:"height"`
	Block core.Block `json:"block"`
	Certificate consensus.CommitCertificate `json:"certificate"`
	Accounts map[string]core.Account `json:"accounts"`
	StateRoot string `json:"state_root"`
	SnapshotID string `json:"snapshot_id"`
}

func snapshotDigest(snapshot StateSnapshot) (string, error) {
	snapshot.SnapshotID = ""
	encoded, err := json.Marshal(snapshot)
	if err != nil { return "", err }
	if len(encoded) > maxSnapshotBytes { return "", ErrSnapshotTooLarge }
	domain := append([]byte("GENESIS-AUTHENTICATED-SNAPSHOT-v1\x00"), encoded...)
	sum := sha256.Sum256(domain)
	return hex.EncodeToString(sum[:]), nil
}

// SealStateSnapshot fills the deterministic account root and snapshot ID.
// It does not authenticate finality; callers must still verify the certificate.
func SealStateSnapshot(snapshot StateSnapshot) (StateSnapshot, error) {
	if snapshot.Version != 1 || snapshot.ChainID == "" || snapshot.Height == 0 ||
		snapshot.Block.Height != snapshot.Height || !snapshot.Block.VerifyHash() || snapshot.Block.AccountStateRoot=="" {
		return StateSnapshot{}, ErrInvalidSnapshot
	}
	snapshot.StateRoot = core.AccountStateRoot(snapshot.Accounts)
	if snapshot.Block.AccountStateRoot!=snapshot.StateRoot { return StateSnapshot{},ErrInvalidSnapshot }
	id, err := snapshotDigest(snapshot)
	if err != nil { return StateSnapshot{}, err }
	snapshot.SnapshotID = id
	return snapshot, nil
}

// VerifyStateSnapshot authenticates both the snapshot contents and its
// certificate against the validator set active at the checkpoint height.
func VerifyStateSnapshot(snapshot StateSnapshot, chainID string, validators *consensus.ValidatorSet) error {
	if snapshot.Version != 1 || chainID == "" || snapshot.ChainID != chainID ||
		snapshot.Height == 0 || snapshot.Block.Height != snapshot.Height ||
		!snapshot.Block.VerifyHash() || snapshot.Block.AccountStateRoot=="" || validators == nil {
		return ErrInvalidSnapshot
	}
	if snapshot.StateRoot != core.AccountStateRoot(snapshot.Accounts) || snapshot.Block.AccountStateRoot!=snapshot.StateRoot ||
		snapshot.Certificate.ChainID != chainID ||
		snapshot.Certificate.Height != snapshot.Height ||
		snapshot.Certificate.BlockHash != snapshot.Block.Hash ||
		snapshot.Certificate.Verify(validators) != nil {
		return ErrInvalidSnapshot
	}
	expected, err := snapshotDigest(snapshot)
	if err != nil { return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err) }
	if snapshot.SnapshotID == "" || snapshot.SnapshotID != expected {
		return ErrInvalidSnapshot
	}
	return nil
}
