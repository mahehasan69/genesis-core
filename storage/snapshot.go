package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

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
	domain := append([]byte("GENESIS-AUTHENTICATED-SNAPSHOT-v1\\x00"), encoded...)
	sum := sha256.Sum256(domain)
	return hex.EncodeToString(sum[:]), nil
}

// validateSnapshotEnvelope checks self-consistency only. It does not establish
// finality: callers must separately verify the certificate against the
// validator set active at this height.
func validateSnapshotEnvelope(snapshot StateSnapshot) error {
	if snapshot.Version != 1 || snapshot.ChainID == "" || snapshot.Height == 0 ||
		snapshot.Block.Height != snapshot.Height || !snapshot.Block.VerifyHash() ||
		snapshot.Block.AccountStateRoot == "" || snapshot.StateRoot == "" ||
		snapshot.StateRoot != core.AccountStateRoot(snapshot.Accounts) ||
		snapshot.Block.AccountStateRoot != snapshot.StateRoot ||
		snapshot.Certificate.ChainID != snapshot.ChainID ||
		snapshot.Certificate.Height != snapshot.Height ||
		snapshot.Certificate.BlockHash != snapshot.Block.Hash {
		return ErrInvalidSnapshot
	}
	expected, err := snapshotDigest(snapshot)
	if err != nil { return fmt.Errorf("%w: %v", ErrInvalidSnapshot, err) }
	if snapshot.SnapshotID == "" || snapshot.SnapshotID != expected { return ErrInvalidSnapshot }
	return nil
}

// SealStateSnapshot fills the deterministic account root and snapshot ID.
// It does not authenticate finality; callers must still verify the certificate.
func SealStateSnapshot(snapshot StateSnapshot) (StateSnapshot, error) {
	if snapshot.Version != 1 || snapshot.ChainID == "" || snapshot.Height == 0 ||
		snapshot.Block.Height != snapshot.Height || !snapshot.Block.VerifyHash() ||
		snapshot.Block.AccountStateRoot == "" {
		return StateSnapshot{}, ErrInvalidSnapshot
	}
	snapshot.StateRoot = core.AccountStateRoot(snapshot.Accounts)
	if snapshot.Block.AccountStateRoot != snapshot.StateRoot { return StateSnapshot{}, ErrInvalidSnapshot }
	id, err := snapshotDigest(snapshot)
	if err != nil { return StateSnapshot{}, err }
	snapshot.SnapshotID = id
	if err = validateSnapshotEnvelope(snapshot); err != nil { return StateSnapshot{}, err }
	return snapshot, nil
}

// EncodeStateSnapshot serializes a self-consistent snapshot using the canonical
// JSON representation. Certificate authenticity remains the caller's duty.
func EncodeStateSnapshot(snapshot StateSnapshot) ([]byte, error) {
	if err := validateSnapshotEnvelope(snapshot); err != nil { return nil, err }
	encoded, err := json.Marshal(snapshot)
	if err != nil { return nil, err }
	if len(encoded) > maxSnapshotBytes { return nil, ErrSnapshotTooLarge }
	return encoded, nil
}

// DecodeStateSnapshot strictly decodes a bounded snapshot and checks its
// internal commitments. Unknown fields and trailing JSON are rejected to
// prevent ambiguous encodings across implementations.
func DecodeStateSnapshot(data []byte) (StateSnapshot, error) {
	if len(data) > maxSnapshotBytes { return StateSnapshot{}, ErrSnapshotTooLarge }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var snapshot StateSnapshot
	if err := decoder.Decode(&snapshot); err != nil { return StateSnapshot{}, fmt.Errorf("%w: %v", ErrInvalidSnapshot, err) }
	if err := decoder.Decode(new(any)); err != io.EOF { return StateSnapshot{}, ErrInvalidSnapshot }
	if err := validateSnapshotEnvelope(snapshot); err != nil { return StateSnapshot{}, err }
	return snapshot, nil
}

// VerifyStateSnapshot authenticates both the snapshot contents and its
// certificate against the validator set active at the checkpoint height.
func VerifyStateSnapshot(snapshot StateSnapshot, chainID string, validators *consensus.ValidatorSet) error {
	if validators == nil || chainID == "" || snapshot.ChainID != chainID {
		return ErrInvalidSnapshot
	}
	if err := validateSnapshotEnvelope(snapshot); err != nil { return err }
	if snapshot.Certificate.Verify(validators) != nil { return ErrInvalidSnapshot }
	return nil
}
