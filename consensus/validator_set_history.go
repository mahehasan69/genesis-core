package consensus

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/mahehasan69/genesis-core/core"
)

var (
	ErrValidatorSetHistory = errors.New("invalid validator-set history")
	ErrValidatorSetHistoryClosed = errors.New("validator-set history is closed")
)

// ValidatorSetHistory is the durable, proof-carrying history of active validator
// sets. A transition committed in block H activates at consensus height H+1.
// The history verifies every link from the genesis set before exposing a set.
type ValidatorSetHistory struct {
	mu sync.RWMutex
	path string
	chainID string
	initial *ValidatorSet
	active *ValidatorSet
	lastTransitionHeight uint64
	records []ValidatorSetHistoryRecord
	closed bool
}

// ValidatorSetHistoryRecord retains all material needed to independently
// authenticate one validator-set activation.
type ValidatorSetHistoryRecord struct {
	Header core.BlockHeader `json:"header"`
	Certificate CommitCertificate `json:"certificate"`
	Transition ValidatorSetTransition `json:"transition"`
}

type validatorSetHistoryState struct {
	Version int `json:"version"`
	ChainID string `json:"chain_id"`
	InitialValidators []Validator `json:"initial_validators"`
	Records []ValidatorSetHistoryRecord `json:"records"`
}

type validatorSetHistoryEnvelope struct {
	Payload json.RawMessage `json:"payload"`
	SHA256 string `json:"sha256"`
}

const validatorSetHistoryVersion = 1

// OpenValidatorSetHistory creates or recovers a history anchored to the
// configured genesis validator set. Existing data is fully re-verified.
func OpenValidatorSetHistory(path, chainID string, initial *ValidatorSet) (*ValidatorSetHistory, error) {
	if path == "" || chainID == "" || initial == nil || initial.Len() == 0 {
		return nil, ErrValidatorSetHistory
	}
	h := &ValidatorSetHistory{path:path, chainID:chainID, initial:mustCloneValidatorSet(initial), active:mustCloneValidatorSet(initial)}
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return nil, ErrValidatorSetHistory
		}
		if err = h.recover(); err != nil { return nil, err }
		return h, nil
	}
	if !errors.Is(err, os.ErrNotExist) { return nil, err }
	if err = h.persistLocked(); err != nil { return nil, err }
	return h, nil
}

func mustCloneValidatorSet(set *ValidatorSet) *ValidatorSet {
	clone, _ := NewValidatorSet(set.Validators())
	return clone
}

func cloneValidatorSetHistoryRecord(record ValidatorSetHistoryRecord) ValidatorSetHistoryRecord {
	record.Header.ProducerPublicKey = append([]byte(nil), record.Header.ProducerPublicKey...)
	validators := record.Transition.Validators
	record.Transition.Validators = make([]Validator, len(validators))
	for i, validator := range validators {
		record.Transition.Validators[i] = Validator{PublicKey:append([]byte(nil), validator.PublicKey...), Power:validator.Power}
	}
	votes := record.Certificate.Votes
	record.Certificate.Votes = make([]Vote, len(votes))
	for i, vote := range votes { record.Certificate.Votes[i] = cloneCertificateVote(vote) }
	return record
}

func (h *ValidatorSetHistory) stateLocked() validatorSetHistoryState {
	records := make([]ValidatorSetHistoryRecord, len(h.records))
	for i, record := range h.records { records[i] = cloneValidatorSetHistoryRecord(record) }
	return validatorSetHistoryState{Version:validatorSetHistoryVersion, ChainID:h.chainID,
		InitialValidators:h.initial.Validators(), Records:records}
}

func (h *ValidatorSetHistory) persistLocked() error {
	payload, err := json.Marshal(h.stateLocked())
	if err != nil { return err }
	sum := sha256.Sum256(payload)
	data, err := json.Marshal(validatorSetHistoryEnvelope{Payload:payload, SHA256:hex.EncodeToString(sum[:])})
	if err != nil { return err }
	dir := filepath.Dir(h.path)
	if err = os.MkdirAll(dir, 0700); err != nil { return err }
	tmp, err := os.CreateTemp(dir, ".validator-history-*")
	if err != nil { return err }
	name := tmp.Name()
	defer os.Remove(name)
	if err = tmp.Chmod(0600); err != nil { _ = tmp.Close(); return err }
	if _, err = tmp.Write(data); err != nil { _ = tmp.Close(); return err }
	if err = tmp.Sync(); err != nil { _ = tmp.Close(); return err }
	if err = tmp.Close(); err != nil { return err }
	if err = os.Rename(name, h.path); err != nil { return err }
	d, err := os.Open(dir)
	if err != nil { return err }
	defer d.Close()
	return d.Sync()
}

func (h *ValidatorSetHistory) recover() error {
	data, err := os.ReadFile(h.path)
	if err != nil { return err }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var envelope validatorSetHistoryEnvelope
	if err = decoder.Decode(&envelope); err != nil { return fmt.Errorf("%w: %v", ErrValidatorSetHistory, err) }
	if err = decoder.Decode(new(any)); err != io.EOF { return ErrValidatorSetHistory }
	sum := sha256.Sum256(envelope.Payload)
	if envelope.SHA256 != hex.EncodeToString(sum[:]) { return ErrValidatorSetHistory }
	payloadDecoder := json.NewDecoder(bytes.NewReader(envelope.Payload))
	payloadDecoder.DisallowUnknownFields()
	var state validatorSetHistoryState
	if err = payloadDecoder.Decode(&state); err != nil { return fmt.Errorf("%w: %v", ErrValidatorSetHistory, err) }
	if err = payloadDecoder.Decode(new(any)); err != io.EOF { return ErrValidatorSetHistory }
	if state.Version != validatorSetHistoryVersion || state.ChainID != h.chainID {
		return ErrValidatorSetHistory
	}
	genesis, err := NewValidatorSet(state.InitialValidators)
	if err != nil || genesis.Fingerprint() != h.initial.Fingerprint() { return ErrValidatorSetHistory }
	current := genesis
	var lastHeight uint64
	for _, record := range state.Records {
		if record.Header.Height <= lastHeight { return ErrValidatorSetHistory }
		next, verifyErr := record.Transition.Verify(record.Header, record.Certificate, h.chainID, current)
		if verifyErr != nil { return fmt.Errorf("%w: %v", ErrValidatorSetHistory, verifyErr) }
		current = next
		lastHeight = record.Header.Height
	}
	h.initial = genesis
	h.active = current
	h.lastTransitionHeight = lastHeight
	h.records = make([]ValidatorSetHistoryRecord, len(state.Records))
	for i, record := range state.Records { h.records[i] = cloneValidatorSetHistoryRecord(record) }
	return nil
}

// Append verifies and durably records a transition before publishing the new
// active set in memory. Replays and non-monotonic transition heights are rejected.
func (h *ValidatorSetHistory) Append(record ValidatorSetHistoryRecord) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed { return ErrValidatorSetHistoryClosed }
	if record.Header.Height <= h.lastTransitionHeight { return ErrInvalidValidatorSetTransition }
	next, err := record.Transition.Verify(record.Header, record.Certificate, h.chainID, h.active)
	if err != nil { return err }
	record = cloneValidatorSetHistoryRecord(record)
	h.records = append(h.records, record)
	if err = h.persistLocked(); err != nil {
		h.records = h.records[:len(h.records)-1]
		// A failed fsync after rename can leave disk state uncertain. Require
		// reopen/recovery rather than accepting another transition in memory.
		h.closed = true
		return err
	}
	h.active = next
	h.lastTransitionHeight = record.Header.Height
	return nil
}

// ActiveSet returns a defensive copy of the set activated by the latest record.
func (h *ValidatorSetHistory) ActiveSet() *ValidatorSet {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed { return nil }
	return mustCloneValidatorSet(h.active)
}

// SetForHeight returns the validator set that was active to certify consensus
// height. A transition in block H first affects height H+1.
func (h *ValidatorSetHistory) SetForHeight(height uint64) (*ValidatorSet, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed || height == 0 { return nil, ErrUnknownValidator }
	set := h.initial
	for _, record := range h.records {
		if record.Transition.ActivationHeight > height { break }
		var err error
		set, err = NewValidatorSet(record.Transition.Validators)
		if err != nil { return nil, ErrValidatorSetHistory }
	}
	return mustCloneValidatorSet(set), nil
}

// RecordsFrom returns a bounded defensive copy of transition records whose
// committing block height is at least fromHeaderHeight.
func (h *ValidatorSetHistory) RecordsFrom(fromHeaderHeight uint64, limit int) ([]ValidatorSetHistoryRecord, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.closed { return nil, ErrValidatorSetHistoryClosed }
	if fromHeaderHeight == 0 || limit <= 0 || limit > 100 { return nil, ErrValidatorSetHistory }
	out := make([]ValidatorSetHistoryRecord, 0, limit)
	for _, record := range h.records {
		if record.Header.Height >= fromHeaderHeight {
			out = append(out, cloneValidatorSetHistoryRecord(record))
			if len(out) == limit { break }
		}
	}
	return out, nil
}

func (h *ValidatorSetHistory) LastTransitionHeight() uint64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.lastTransitionHeight
}

// Close prevents further access to the history object.
func (h *ValidatorSetHistory) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	return nil
}
