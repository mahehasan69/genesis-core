package core

import (
	"encoding/hex"
	"time"

	"github.com/mahehasan69/genesis-core/economics"
)

type Block struct {
	Height       uint64
	PreviousHash string
	Timestamp    int64
	Transactions []Transaction
	Hash         string
	GenesisStateRoot string
	ProducerPublicKey []byte
	BaseFeePerUnit uint64
	NextValidatorSetFingerprint string
	EconomicStateRoot string
	AccountStateRoot string
	Receipts []TransactionReceipt
}

func NewBlock(height uint64, previousHash string, txs []Transaction) Block {
	block := Block{
		Height:       height,
		PreviousHash: previousHash,
		Timestamp:    time.Now().UTC().Unix(),
		EconomicStateRoot: economicRootAtHeight(height),
		Transactions: make([]Transaction, len(txs)),
	}
	for i, tx := range txs { block.Transactions[i] = cloneTransactionData(tx) }
	block.Hash = block.CalculateHash()
	return block
}

// BlockHeader is the compact commitment required to verify transaction
// inclusion proofs without downloading the complete block body.
type BlockHeader struct {
	Height uint64 `json:"height"`
	PreviousHash string `json:"previous_hash"`
	Timestamp int64 `json:"timestamp"`
	TransactionCount uint32 `json:"transaction_count"`
	TransactionRoot string `json:"transaction_root"`
	ReceiptRoot string `json:"receipt_root"`
	Hash string `json:"hash"`
	GenesisStateRoot string `json:"genesis_state_root,omitempty"`
	ProducerPublicKey []byte `json:"producer_public_key,omitempty"`
	BaseFeePerUnit uint64 `json:"base_fee_per_unit"`
	NextValidatorSetFingerprint string `json:"next_validator_set_fingerprint,omitempty"`
	EconomicStateRoot string `json:"economic_state_root"`
	AccountStateRoot string `json:"account_state_root,omitempty"`
}

func emptyEconomicStateRoot()string{root,_:=economics.NewState().Root();return root}
func economicRootAtHeight(height uint64)string{state:=economics.NewState();state.Height=height;root,_:=state.Root();return root}

func (b Block) Header() BlockHeader {
	economicRoot:=b.EconomicStateRoot
	if economicRoot==""{economicRoot=economicRootAtHeight(b.Height)}
	return BlockHeader{Height:b.Height,PreviousHash:b.PreviousHash,Timestamp:b.Timestamp,
		TransactionCount:uint32(len(b.Transactions)),TransactionRoot:transactionMerkleRoot(b.Transactions),ReceiptRoot:blockReceiptRoot(b),
		Hash:b.Hash,GenesisStateRoot:b.GenesisStateRoot,ProducerPublicKey:append([]byte(nil),b.ProducerPublicKey...),
		BaseFeePerUnit:b.BaseFeePerUnit,NextValidatorSetFingerprint:b.NextValidatorSetFingerprint,EconomicStateRoot:economicRoot,AccountStateRoot:b.AccountStateRoot}
}

func (h BlockHeader) CalculateHash() string {
	data := make([]byte, 0, 192)
	data = appendUint64(data, h.Height)
	data = append(data, []byte(h.PreviousHash)...)
	data = append(data, 0)
	data = appendUint64(data, uint64(h.Timestamp))
	data = append(data, []byte("GENESIS-BLOCK-v10")...)
	data = append(data, 0)
	data = append(data, h.ProducerPublicKey...)
	data = append(data, 0)
	data = appendUint64(data, h.BaseFeePerUnit)
	data = append(data, []byte(h.NextValidatorSetFingerprint)...)
	data = append(data, 0)
	if h.Height == 0 {
		data = append(data, []byte("GENESIS-STATE-ROOT-v1")...)
		data = append(data, 0)
		data = append(data, []byte(h.GenesisStateRoot)...)
	}
	data = appendUint64(data,uint64(h.TransactionCount))
	data = append(data,[]byte(h.TransactionRoot)...)
	data = append(data,0)
	data = append(data,[]byte(h.ReceiptRoot)...)
	data = append(data,0)
	data = append(data,[]byte(h.EconomicStateRoot)...)
	data = append(data,0)
	if h.AccountStateRoot!="" {
		data = append(data,[]byte("GENESIS-ACCOUNT-STATE-ROOT-v1")...)
		data = append(data,0)
		data = append(data,[]byte(h.AccountStateRoot)...)
		data = append(data,0)
	}
	return hashBytes(data)
}

func validHashString(value string) bool { raw,err:=hex.DecodeString(value); return err==nil && len(raw)==32 && hex.EncodeToString(raw)==value }

func (h BlockHeader) VerifyHash() bool {
	root,err:=hex.DecodeString(h.TransactionRoot)
	receiptRoot,receiptErr:=hex.DecodeString(h.ReceiptRoot)
	if (h.NextValidatorSetFingerprint!="" && !validHashString(h.NextValidatorSetFingerprint)) || !validHashString(h.EconomicStateRoot) || (h.AccountStateRoot!="" && !validHashString(h.AccountStateRoot)) || h.Hash=="" || err!=nil || len(root)!=32 || hex.EncodeToString(root)!=h.TransactionRoot || receiptErr!=nil || len(receiptRoot)!=32 || hex.EncodeToString(receiptRoot)!=h.ReceiptRoot ||
		(h.TransactionCount==0 && h.TransactionRoot!=transactionMerkleRoot(nil)) ||
		(h.TransactionCount==0 && h.ReceiptRoot!=receiptRootForReceipts(nil)) ||
		(h.TransactionCount>0 && h.TransactionRoot==transactionMerkleRoot(nil)) ||
		(h.Height!=0 && h.GenesisStateRoot!="") { return false }
	return h.Hash==h.CalculateHash()
}

func (b Block) CalculateHash() string { return b.Header().CalculateHash() }

func (b Block) VerifyHash() bool {
	if b.Hash == "" || uint64(len(b.Transactions)) > uint64(^uint32(0)) || (b.Height != 0 && b.GenesisStateRoot != "") || (len(b.Receipts)>0 && len(b.Receipts)!=len(b.Transactions)) {
		return false
	}
	if len(b.Receipts)>0 { for i,receipt:=range b.Receipts { if receipt.TransactionID!=b.Transactions[i].ID() || receipt.TransactionIndex!=uint32(i) { return false } } }
	return b.Header().VerifyHash()
}
