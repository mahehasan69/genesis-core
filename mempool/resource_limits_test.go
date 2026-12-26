package mempool

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"path/filepath"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func TestPoolEnforcesPerTransactionAndAggregateByteLimits(t *testing.T) {
	_, sender, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	recipient, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	tx1 := makeTx(t, sender, recipient, 1, 1)
	tx2 := makeTx(t, sender, recipient, 2, 2)
	size1, _ := transactionSize(tx1)
	p, err := NewWithLimits(10, nil, PoolLimits{MaxTransactionBytes: size1 - 1, MaxTotalBytes: size1 * 4, MaxPerSenderTransactions: 10, MaxPerSenderBytes: size1 * 4})
	if err != nil { t.Fatal(err) }
	if err = p.Add(tx1); !errors.Is(err, ErrResourceLimit) { t.Fatalf("oversized transaction accepted: %v", err) }

	p, err = NewWithLimits(10, nil, PoolLimits{MaxTransactionBytes: size1 + 1, MaxTotalBytes: size1 + 1, MaxPerSenderTransactions: 10, MaxPerSenderBytes: size1 + 1})
	if err != nil { t.Fatal(err) }
	if err = p.Add(tx1); err != nil { t.Fatal(err) }
	if err = p.Add(tx2); !errors.Is(err, ErrResourceLimit) { t.Fatalf("aggregate byte limit not enforced: %v", err) }
	total, count, senderBytes := p.ResourceUsage(core.AccountID(sender.Public().(ed25519.PublicKey)))
	if total != size1 || count != 1 || senderBytes != size1 { t.Fatalf("incorrect resource accounting: total=%d count=%d sender=%d want=%d", total, count, senderBytes, size1) }
}

func TestPoolEnforcesPerSenderQuotaAndReleasesUsage(t *testing.T) {
	_, sender, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	recipient, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	tx1 := makeTx(t, sender, recipient, 1, 1)
	tx2 := makeTx(t, sender, recipient, 2, 2)
	p, err := NewWithLimits(10, nil, PoolLimits{MaxTransactionBytes: 1 << 20, MaxTotalBytes: 4 << 20, MaxPerSenderTransactions: 1, MaxPerSenderBytes: 2 << 20})
	if err != nil { t.Fatal(err) }
	if err = p.Add(tx1); err != nil { t.Fatal(err) }
	if err = p.Add(tx2); !errors.Is(err, ErrResourceLimit) { t.Fatalf("sender quota not enforced: %v", err) }
	block := core.NewBlock(1, "prev", []core.Transaction{tx1})
	if err = p.RemoveIncluded(block); err != nil { t.Fatal(err) }
	if err = p.Add(tx2); err != nil { t.Fatalf("quota was not released after inclusion: %v", err) }
}

func TestPersistentPoolRejectsStateAboveConfiguredByteLimit(t *testing.T) {
	_, sender, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	recipient, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	tx := makeTx(t, sender, recipient, 1, 7)
	size, _ := transactionSize(tx)
	path := filepath.Join(t.TempDir(), "pending.json")
	p, err := OpenWithLimits(path, 10, nil, PoolLimits{MaxTransactionBytes: size + 1, MaxTotalBytes: size + 1, MaxPerSenderTransactions: 2, MaxPerSenderBytes: size + 1})
	if err != nil { t.Fatal(err) }
	if err = p.Add(tx); err != nil { t.Fatal(err) }
	if _, err = OpenWithLimits(path, 10, nil, PoolLimits{MaxTransactionBytes: size - 1, MaxTotalBytes: size + 1, MaxPerSenderTransactions: 2, MaxPerSenderBytes: size + 1}); !errors.Is(err, ErrResourceLimit) {
		t.Fatalf("recovery ignored stricter resource limit: %v", err)
	}
}
