package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"encoding/binary"
	"math"
)

var (
 ErrReceiptProofNotFound = errors.New("receipt not found in block")
 ErrReceiptProofUnavailable = errors.New("full receipt data is unavailable for this block")
)

// ReceiptMerkleProof proves the complete deterministic execution receipt
// against the receipt root committed by its block header.
type ReceiptMerkleProof struct {
	TransactionID string `json:"transaction_id"`
	Code string `json:"code"`
	Receipt TransactionReceipt `json:"receipt"`
	Index uint64 `json:"index"`
	TotalLeaves uint64 `json:"total_leaves"`
	Siblings []MerkleSibling `json:"siblings"`
}

func receiptLeafHash(receipt TransactionReceipt) [32]byte {
 data:=append([]byte("GENESIS-RECEIPT-LEAF-v2"),0)
 appendString:=func(value string){var size [4]byte;binary.BigEndian.PutUint32(size[:],uint32(len(value)));data=append(data,size[:]...);data=append(data,[]byte(value)...)}
 appendUint:=func(value uint64){var raw [8]byte;binary.BigEndian.PutUint64(raw[:],value);data=append(data,raw[:]...)}
 appendString(receipt.TransactionID);appendUint(receipt.BlockHeight);appendUint(uint64(receipt.TransactionIndex))
 appendString(receipt.Status);appendString(receipt.Code);appendString(receipt.Sender);appendString(receipt.Recipient)
 appendUint(receipt.Amount);appendUint(receipt.ResourceUnits);appendUint(receipt.SenderBalanceBefore);appendUint(receipt.SenderBalanceAfter)
 appendUint(receipt.RecipientBalanceBefore);appendUint(receipt.RecipientBalanceAfter);appendUint(receipt.FeeCharged);appendUint(receipt.BaseFeeBurned);appendUint(receipt.PriorityFeePaid)
 return sha256.Sum256(data)
}
func receiptNodeHash(left,right [32]byte) [32]byte {
	data:=append([]byte("GENESIS-RECEIPT-NODE-v2"),left[:]...)
	data=append(data,right[:]...)
	return sha256.Sum256(data)
}

func emptyReceiptRoot() [32]byte { return sha256.Sum256([]byte("GENESIS-RECEIPT-EMPTY-v2")) }

func receiptRootForReceipts(receipts []TransactionReceipt) string {
	if len(receipts)==0 { root:=emptyReceiptRoot();return hex.EncodeToString(root[:]) }
	level:=make([][32]byte,len(receipts))
	for i,r:=range receipts { level[i]=receiptLeafHash(r) }
	for len(level)>1 {
		next:=make([][32]byte,0,(len(level)+1)/2)
		for i:=0;i<len(level);i+=2 { right:=level[i];if i+1<len(level){right=level[i+1]};next=append(next,receiptNodeHash(level[i],right)) }
		level=next
	}
	return hex.EncodeToString(level[0][:])
}

func receiptRootForTransactions(txs []Transaction) string {
	receipts:=make([]TransactionReceipt,len(txs))
	for i,tx:=range txs {
		code:=ReceiptCodeApplied
		if AccountID(tx.Sender)==AccountID(tx.Recipient) { code=ReceiptCodeSelfTransfer }
		receipts[i]=TransactionReceipt{TransactionID:tx.ID(),Code:code}
	}
	return receiptRootForReceipts(receipts)
}

func blockReceiptRoot(block Block) string {
	if len(block.Transactions)==0 { return receiptRootForReceipts(nil) }
	if len(block.Receipts)==len(block.Transactions) { return receiptRootForReceipts(block.Receipts) }
	return receiptRootForTransactions(block.Transactions)
}

func (b Block) ReceiptProof(id string) (ReceiptMerkleProof,error) {
	if len(b.Receipts)!=len(b.Transactions) || len(b.Transactions)==0 { return ReceiptMerkleProof{},ErrReceiptProofUnavailable }
	index:=-1
	for i,r:=range b.Receipts { if r.TransactionID==id { index=i } }
	if index<0 { return ReceiptMerkleProof{},ErrReceiptProofNotFound }
	level:=make([][32]byte,len(b.Receipts))
	for i,r:=range b.Receipts { level[i]=receiptLeafHash(r) }
	proof:=ReceiptMerkleProof{TransactionID:id,Code:b.Receipts[index].Code,Receipt:b.Receipts[index],Index:uint64(index),TotalLeaves:uint64(len(b.Receipts)),Siblings:make([]MerkleSibling,0)}
	position:=index
	for len(level)>1 {
		sibling:=position^1;if sibling>=len(level){sibling=position}
		proof.Siblings=append(proof.Siblings,MerkleSibling{Hash:hex.EncodeToString(level[sibling][:]),Left:sibling<position})
		next:=make([][32]byte,0,(len(level)+1)/2)
		for i:=0;i<len(level);i+=2 { right:=level[i];if i+1<len(level){right=level[i+1]};next=append(next,receiptNodeHash(level[i],right)) }
		position/=2;level=next
	}
	return proof,nil
}

func VerifyReceiptProof(header BlockHeader, proof ReceiptMerkleProof) bool {
	if !header.VerifyHash() || proof.TotalLeaves!=uint64(header.TransactionCount) || proof.TotalLeaves==0 || proof.Index>=proof.TotalLeaves { return false }
	id,err:=hex.DecodeString(proof.TransactionID)
	if err!=nil || len(id)!=32 || hex.EncodeToString(id)!=proof.TransactionID { return false }
	if proof.Code!=ReceiptCodeApplied && proof.Code!=ReceiptCodeSelfTransfer { return false }
	width:=proof.TotalLeaves;depth:=0
	for width>1 { depth++;width=(width+1)/2 }
	if len(proof.Siblings)!=depth { return false }
	if proof.Receipt.TransactionID!=proof.TransactionID || proof.Receipt.Code!=proof.Code || proof.Receipt.BlockHeight!=header.Height || proof.Receipt.TransactionIndex!=uint32(proof.Index) || proof.Receipt.Status!=ReceiptStatusSuccess { return false }
	if !canonicalReceiptAddress(proof.Receipt.Sender) || !canonicalReceiptAddress(proof.Receipt.Recipient) { return false }
	self:=proof.Receipt.Sender==proof.Receipt.Recipient
	expectedUnits:=ExecutionBaseUnits+ExecutionSignatureUnits+ExecutionTransferUnits
	if proof.Code==ReceiptCodeSelfTransfer { if !self { return false };expectedUnits=ExecutionBaseUnits+ExecutionSignatureUnits+ExecutionSelfTransferUnits } else if self { return false }
	if proof.Receipt.ResourceUnits!=expectedUnits || header.BaseFeePerUnit>math.MaxUint64/expectedUnits { return false }
	expectedBurn:=header.BaseFeePerUnit*expectedUnits
	if proof.Receipt.BaseFeeBurned!=expectedBurn || math.MaxUint64-expectedBurn<proof.Receipt.PriorityFeePaid || proof.Receipt.FeeCharged!=expectedBurn+proof.Receipt.PriorityFeePaid { return false }
	producerID:=AccountID(header.ProducerPublicKey)
	tipToSender:=producerID==proof.Receipt.Sender
	tipToRecipient:=!self && producerID==proof.Receipt.Recipient
	if proof.Receipt.PriorityFeePaid>0 && len(header.ProducerPublicKey)!=32 { return false }
	if self {
		if proof.Receipt.SenderBalanceBefore<proof.Receipt.FeeCharged { return false }
		expectedAfter:=proof.Receipt.SenderBalanceBefore-proof.Receipt.FeeCharged
		if tipToSender {
			if math.MaxUint64-expectedAfter<proof.Receipt.PriorityFeePaid { return false }
			expectedAfter+=proof.Receipt.PriorityFeePaid
		}
		if proof.Receipt.SenderBalanceAfter!=expectedAfter || proof.Receipt.RecipientBalanceAfter!=expectedAfter { return false }
	} else {
		debit:=proof.Receipt.Amount
		if math.MaxUint64-debit<proof.Receipt.FeeCharged { return false }
		debit+=proof.Receipt.FeeCharged
		if proof.Receipt.SenderBalanceBefore<debit { return false }
		expectedSender:=proof.Receipt.SenderBalanceBefore-debit
		if tipToSender {
			if math.MaxUint64-expectedSender<proof.Receipt.PriorityFeePaid { return false }
			expectedSender+=proof.Receipt.PriorityFeePaid
		}
		if proof.Receipt.SenderBalanceAfter!=expectedSender || math.MaxUint64-proof.Receipt.RecipientBalanceBefore<proof.Receipt.Amount { return false }
		expectedRecipient:=proof.Receipt.RecipientBalanceBefore+proof.Receipt.Amount
		if tipToRecipient {
			if math.MaxUint64-expectedRecipient<proof.Receipt.PriorityFeePaid { return false }
			expectedRecipient+=proof.Receipt.PriorityFeePaid
		}
		if proof.Receipt.RecipientBalanceAfter!=expectedRecipient { return false }
	}
	current:=receiptLeafHash(proof.Receipt)
	position:=proof.Index;width=proof.TotalLeaves
	for _,s:=range proof.Siblings {
		raw,e:=hex.DecodeString(s.Hash);if e!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=s.Hash{return false}
		var sibling [32]byte;copy(sibling[:],raw)
		if s.Left!=(position%2==1){return false}
		if position%2==0 && position+1>=width && sibling!=current{return false}
		if s.Left {current=receiptNodeHash(sibling,current)} else {current=receiptNodeHash(current,sibling)}
		position/=2;width=(width+1)/2
	}
	return position==0 && width==1 && hex.EncodeToString(current[:])==header.ReceiptRoot
}

func canonicalReceiptAddress(value string) bool {
	raw,err:=hex.DecodeString(value)
	return err==nil && len(raw)==32 && hex.EncodeToString(raw)==value
}
