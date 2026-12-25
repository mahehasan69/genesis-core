package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func TestCreateAppendAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chain", "blocks.jsonl")
	genesis := core.NewBlock(0, "", nil)
	store, err := Create(path, genesis)
	if err != nil { t.Fatal(err) }

	next := core.NewBlock(1, genesis.Hash, nil)
	if err := store.Append(next); err != nil { t.Fatal(err) }
	if err := store.Close(); err != nil { t.Fatal(err) }

	reopened, err := Open(path)
	if err != nil { t.Fatal(err) }
	defer reopened.Close()
	blocks := reopened.Blocks()
	if len(blocks) != 2 || blocks[1].Hash != next.Hash {
		t.Fatalf("unexpected restored chain: %#v", blocks)
	}
}

func TestOpenRejectsCorruptRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.jsonl")
	if err := os.WriteFile(path, []byte("{not-json}\n"), 0o600); err != nil { t.Fatal(err) }
	_, err := Open(path)
	if !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("expected ErrCorruptRecord, got %v", err)
	}
}

func TestOpenRejectsBrokenLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.jsonl")
	genesis := core.NewBlock(0, "", nil)
	broken := core.NewBlock(1, "not-the-genesis-hash", nil)
	f, err := os.Create(path)
	if err != nil { t.Fatal(err) }
	if err := writeJSONLine(f, genesis); err != nil { t.Fatal(err) }
	if err := writeJSONLine(f, broken); err != nil { t.Fatal(err) }
	if err := f.Close(); err != nil { t.Fatal(err) }
	_, err = Open(path)
	if !errors.Is(err, ErrBrokenChain) {
		t.Fatalf("expected ErrBrokenChain, got %v", err)
	}
}

func TestCreateDoesNotOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "blocks.jsonl")
	genesis := core.NewBlock(0, "", nil)
	first, err := Create(path, genesis)
	if err != nil { t.Fatal(err) }
	defer first.Close()
	_, err = Create(path, genesis)
	if err == nil { t.Fatal("expected existing file to be protected") }
}

func writeJSONLine(f *os.File, block core.Block) error {
	data, err := json.Marshal(block)
	if err != nil { return err }
	data = append(data, '\n')
	_, err = f.Write(data)
	return err
}
