// Package storage provides an append-only, crash-detectable JSONL block archive.
// It is a local prototype store, not a database or consensus mechanism.
package storage

import (
	"bufio"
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
	ErrEmptyChain       = errors.New("block store is empty")
	ErrInvalidGenesis   = errors.New("invalid genesis block")
	ErrBrokenChain      = errors.New("broken block chain")
	ErrCorruptRecord    = errors.New("corrupt block record")
	ErrUnexpectedHeight = errors.New("unexpected block height")
)

const maxRecordBytes = 16 << 20 // 16 MiB per block record

type Store struct {
	mu     sync.Mutex
	file   *os.File
	blocks []core.Block
}

// Create creates a new store and writes its genesis block. It refuses to
// overwrite an existing file.
func Create(path string, genesis core.Block) (*Store, error) {
	if err := validateGenesis(genesis); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create block store: %w", err)
	}
	encErr := json.NewEncoder(f).Encode(genesis)
	if encErr == nil {
		encErr = f.Sync()
	}
	closeErr := f.Close()
	if encErr != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("write genesis block: %w", encErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close genesis file: %w", closeErr)
	}
	return Open(path)
}

// Open loads every record, validates the full chain, and opens the file for
// subsequent appends. Any malformed or partial record causes a hard failure.
func Open(path string) (*Store, error) {
	blocks, err := readAndValidate(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open block store for append: %w", err)
	}
	return &Store{file: f, blocks: blocks}, nil
}

func (s *Store) Append(block core.Block) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return os.ErrClosed
	}
	if len(s.blocks) == 0 {
		return ErrEmptyChain
	}
	last := s.blocks[len(s.blocks)-1]
	if block.Height != last.Height+1 {
		return ErrUnexpectedHeight
	}
	if block.PreviousHash != last.Hash || !block.VerifyHash() {
		return ErrBrokenChain
	}
	for _, tx := range block.Transactions {
		if err := tx.Verify(); err != nil {
			return fmt.Errorf("invalid transaction in block %d: %w", block.Height, err)
		}
	}
	record, err := json.Marshal(block)
	if err != nil {
		return fmt.Errorf("encode block: %w", err)
	}
	if len(record) > maxRecordBytes {
		return fmt.Errorf("block record exceeds %d bytes", maxRecordBytes)
	}
	record = append(record, '\n')
	if _, err := s.file.Write(record); err != nil {
		return fmt.Errorf("append block: %w", err)
	}
	if err := s.file.Sync(); err != nil {
		return fmt.Errorf("sync block store: %w", err)
	}
	s.blocks = append(s.blocks, block)
	return nil
}

func (s *Store) Blocks() []core.Block {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.Block, len(s.blocks))
	copy(out, s.blocks)
	return out
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file == nil {
		return nil
	}
	err := s.file.Close()
	s.file = nil
	return err
}

func readAndValidate(path string) ([]core.Block, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open block store: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), maxRecordBytes)
	blocks := make([]core.Block, 0)
	for line := 1; scanner.Scan(); line++ {
		var block core.Block
		if err := json.Unmarshal(scanner.Bytes(), &block); err != nil {
			return nil, fmt.Errorf("%w at line %d: %v", ErrCorruptRecord, line, err)
		}
		if len(blocks) == 0 {
			if err := validateGenesis(block); err != nil {
				return nil, fmt.Errorf("%w at line %d: %v", ErrInvalidGenesis, line, err)
			}
		} else {
			last := blocks[len(blocks)-1]
			if block.Height != last.Height+1 || block.PreviousHash != last.Hash || !block.VerifyHash() {
				return nil, fmt.Errorf("%w at line %d", ErrBrokenChain, line)
			}
			for _, tx := range block.Transactions {
				if err := tx.Verify(); err != nil {
					return nil, fmt.Errorf("%w at line %d: invalid transaction: %v", ErrCorruptRecord, line, err)
				}
			}
		}
		blocks = append(blocks, block)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read block store: %w", err)
	}
	if len(blocks) == 0 {
		return nil, ErrEmptyChain
	}
	return blocks, nil
}

func validateGenesis(block core.Block) error {
	if block.Height != 0 || block.PreviousHash != "" || len(block.Transactions) != 0 || !block.VerifyHash() {
		return ErrInvalidGenesis
	}
	return nil
}

// Ensure the imported io package remains used for explicit EOF-related API
// compatibility if the scanner implementation changes.
var _ = io.EOF
