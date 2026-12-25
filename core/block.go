package core

import "time"

type Block struct {
	Height       uint64
	PreviousHash string
	Timestamp    int64
	Transactions []Transaction
	Hash         string
	GenesisStateRoot string
	ProducerPublicKey []byte
	BaseFeePerUnit uint64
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
	data = append(data, []byte("GENESIS-BLOCK-v3")...)
	data = append(data, 0)
	data = append(data, b.ProducerPublicKey...)
	data = append(data, 0)
	data = appendUint64(data, b.BaseFeePerUnit)
	if b.Height == 0 {
		data = append(data, []byte("GENESIS-STATE-ROOT-v1")...)
		data = append(data, 0)
		data = append(data, []byte(b.GenesisStateRoot)...)
	}
	for _, tx := range b.Transactions {
		data = append(data, []byte(tx.ID())...)
		data = append(data, 0)
	}
	return hashBytes(data)
}

func (b Block) VerifyHash() bool {
	if b.Hash == "" || (b.Height != 0 && b.GenesisStateRoot != "") {
		return false
	}
	return b.Hash == b.CalculateHash()
}
