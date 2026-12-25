package core

import (
	"errors"
	"math"
	"sort"
)

var (
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrInvalidNonce      = errors.New("invalid transaction nonce")
	ErrNonceOverflow     = errors.New("account nonce overflow")
	ErrInvalidBlock      = errors.New("invalid block")
)

type Account struct {
	Balance uint64
	Nonce   uint64
}

type Ledger struct {
	accounts map[string]Account
	blocks   []Block
}

func NewLedger(genesisAllocations map[string]uint64) *Ledger {
	l := &Ledger{accounts: make(map[string]Account), blocks: make([]Block, 0)}
	for id, balance := range genesisAllocations {
		l.accounts[id] = Account{Balance: balance}
	}
	genesis := Block{Height:0, PreviousHash:"", Timestamp:0}
	genesis.Hash = genesis.CalculateHash()
	l.blocks = append(l.blocks, genesis)
	return l
}

func (l *Ledger) Account(id string) Account {
	return l.accounts[id]
}

func (l *Ledger) Blocks() []Block {
	out := make([]Block, len(l.blocks))
	for i, block := range l.blocks { out[i] = cloneBlockData(block) }
	return out
}

func (l *Ledger) ApplyBlock(block Block) error {
	if len(l.blocks) == 0 || !block.VerifyHash() {
		return ErrInvalidBlock
	}
	last := l.blocks[len(l.blocks)-1]
	if block.Height != last.Height+1 || block.PreviousHash != last.Hash {
		return ErrInvalidBlock
	}

	// Validate against a copy so a failed transaction cannot partially mutate state.
	next := make(map[string]Account, len(l.accounts))
	for id, account := range l.accounts {
		next[id] = account
	}
	for _, tx := range block.Transactions {
		if err := tx.Verify(); err != nil {
			return err
		}
		senderID := AccountID(tx.Sender)
		recipientID := AccountID(tx.Recipient)
		sender := next[senderID]
		if sender.Nonce == math.MaxUint64 {
			return ErrNonceOverflow
		}
		if tx.Nonce != sender.Nonce+1 {
			return ErrInvalidNonce
		}
		if sender.Balance < tx.Amount {
			return ErrInsufficientFunds
		}
		if senderID == recipientID {
			sender.Nonce = tx.Nonce
			next[senderID] = sender
			continue
		}
		recipient := next[recipientID]
		if math.MaxUint64-recipient.Balance < tx.Amount {
			return ErrInvalidAmount
		}
		sender.Balance -= tx.Amount
		sender.Nonce = tx.Nonce
		recipient.Balance += tx.Amount
		next[senderID] = sender
		next[recipientID] = recipient
	}
	l.accounts = next
	l.blocks = append(l.blocks, cloneBlockData(block))
	return nil
}


// StateRoot returns a deterministic SHA-256 commitment to the complete
// account state. Account identifiers are sorted so map iteration order cannot
// affect the result.
func (l *Ledger) StateRoot() string {
	ids := make([]string, 0, len(l.accounts))
	for id := range l.accounts { ids = append(ids, id) }
	sort.Strings(ids)
	data := []byte("GENESIS-ACCOUNT-STATE-v1")
	for _, id := range ids {
		data = appendUint64(data, uint64(len(id)))
		data = append(data, []byte(id)...)
		account := l.accounts[id]
		data = appendUint64(data, account.Balance)
		data = appendUint64(data, account.Nonce)
	}
	return hashBytes(data)
}


func cloneTransactionData(tx Transaction) Transaction {
	tx.Sender = append([]byte(nil), tx.Sender...)
	tx.Recipient = append([]byte(nil), tx.Recipient...)
	tx.Signature = append([]byte(nil), tx.Signature...)
	return tx
}

func cloneBlockData(block Block) Block {
	txs := make([]Transaction, len(block.Transactions))
	for i, tx := range block.Transactions { txs[i] = cloneTransactionData(tx) }
	block.Transactions = txs
	return block
}
