package core

import (
	"errors"
	"math"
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
	genesis := NewBlock(0, "", nil)
	l.blocks = append(l.blocks, genesis)
	return l
}

func (l *Ledger) Account(id string) Account {
	return l.accounts[id]
}

func (l *Ledger) Blocks() []Block {
	out := make([]Block, len(l.blocks))
	copy(out, l.blocks)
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
	l.blocks = append(l.blocks, block)
	return nil
}
