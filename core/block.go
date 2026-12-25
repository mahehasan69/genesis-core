package core

import "time"

type Block struct {
	Height       uint64
	PreviousHash string
	Timestamp    int64
	Transactions []Transaction
	Hash         string
}

func NewBlock(height uint64, previousHash string, txs []Transaction) Block {
	block := Block{
		Height:       height,
		PreviousHash: previousHash,
		Timestamp:    time.Now().UTC().Unix(),
		Transactions: make([]Transaction, len(txs)),
	}
	for i, tx := range txs { block.Transactions[i] = cloneTransactionData(tx) }
	block.Hash = block.CalculateHash()
	return block
}

func (b Block) CalculateHash() string {
	data := make([]byte, 0, 64+len(b.Transactions)*128)
	data = appendUint64(data, b.Height)
	data = append(data, []byte(b.PreviousHash)...)
	data = append(data, 0)
	data = appendUint64(data, uint64(b.Timestamp))
	for _, tx := range b.Transactions {
		data = append(data, []byte(tx.ID())...)
		data = append(data, 0)
	}
	return hashBytes(data)
}

func (b Block) VerifyHash() bool {
	return b.Hash != "" && b.Hash == b.CalculateHash()
}
