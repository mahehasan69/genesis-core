package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

var ErrTransactionProofNotFound = errors.New("transaction not found in block")

type TransactionMerkleProof struct {
	TransactionID string `json:"transaction_id"`
	Index uint64 `json:"index"`
	TotalLeaves uint64 `json:"total_leaves"`
	Siblings []MerkleSibling `json:"siblings"`
}

func transactionLeafHash(id string) [32]byte {
	data:=append([]byte("GENESIS-TRANSACTION-LEAF-v1"),[]byte(id)...)
	return sha256.Sum256(data)
}

func transactionNodeHash(left,right [32]byte) [32]byte {
	data:=make([]byte,0,len("GENESIS-TRANSACTION-NODE-v1")+64)
	data=append(data,[]byte("GENESIS-TRANSACTION-NODE-v1")...)
	data=append(data,left[:]...)
	data=append(data,right[:]...)
	return sha256.Sum256(data)
}

func emptyTransactionRoot() [32]byte {
	return sha256.Sum256([]byte("GENESIS-TRANSACTION-EMPTY-v1"))
}

func transactionMerkleRoot(transactions []Transaction) string {
	if len(transactions)==0 { root:=emptyTransactionRoot();return hex.EncodeToString(root[:]) }
	level:=make([][32]byte,len(transactions))
	for i,tx:=range transactions { level[i]=transactionLeafHash(tx.ID()) }
	for len(level)>1 {
		next:=make([][32]byte,0,(len(level)+1)/2)
		for i:=0;i<len(level);i+=2 {
			right:=level[i]
			if i+1<len(level) { right=level[i+1] }
			next=append(next,transactionNodeHash(level[i],right))
		}
		level=next
	}
	return hex.EncodeToString(level[0][:])
}

func (b Block) TransactionProof(id string) (TransactionMerkleProof,error) {
	index:=-1
	for i,tx:=range b.Transactions { if tx.ID()==id { index=i;break } }
	if index<0 { return TransactionMerkleProof{},ErrTransactionProofNotFound }
	level:=make([][32]byte,len(b.Transactions))
	for i,tx:=range b.Transactions { level[i]=transactionLeafHash(tx.ID()) }
	proof:=TransactionMerkleProof{TransactionID:id,Index:uint64(index),TotalLeaves:uint64(len(level)),Siblings:make([]MerkleSibling,0)}
	position:=index
	for len(level)>1 {
		sibling:=position^1
		if sibling>=len(level) { sibling=position }
		proof.Siblings=append(proof.Siblings,MerkleSibling{Hash:hex.EncodeToString(level[sibling][:]),Left:sibling<position})
		next:=make([][32]byte,0,(len(level)+1)/2)
		for i:=0;i<len(level);i+=2 {
			right:=level[i]
			if i+1<len(level) { right=level[i+1] }
			next=append(next,transactionNodeHash(level[i],right))
		}
		position/=2
		level=next
	}
	return proof,nil
}

func VerifyTransactionMerkleProof(root string,proof TransactionMerkleProof) bool {
	idBytes,err:=hex.DecodeString(proof.TransactionID)
	if err!=nil || len(idBytes)!=32 || hex.EncodeToString(idBytes)!=proof.TransactionID { return false }
	rootBytes,err:=hex.DecodeString(root)
	if err!=nil || len(rootBytes)!=32 || hex.EncodeToString(rootBytes)!=root { return false }
	if proof.TotalLeaves==0 || proof.Index>=proof.TotalLeaves { return false }
	width:=proof.TotalLeaves
	expectedDepth:=0
	for width>1 { expectedDepth++;width=(width+1)/2 }
	if len(proof.Siblings)!=expectedDepth { return false }
	current:=transactionLeafHash(proof.TransactionID)
	position:=proof.Index
	width=proof.TotalLeaves
	for _,sibling:=range proof.Siblings {
		raw,decodeErr:=hex.DecodeString(sibling.Hash)
		if decodeErr!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=sibling.Hash { return false }
		var siblingHash [32]byte
		copy(siblingHash[:],raw)
		expectedLeft:=position%2==1
		if sibling.Left!=expectedLeft { return false }
		if position%2==0 && position+1>=width && siblingHash!=current { return false }
		if sibling.Left { current=transactionNodeHash(siblingHash,current) } else { current=transactionNodeHash(current,siblingHash) }
		position/=2
		width=(width+1)/2
	}
	return position==0 && width==1 && hex.EncodeToString(current[:])==root
}

func VerifyTransactionProof(header BlockHeader,proof TransactionMerkleProof) bool {
	return header.VerifyHash() && proof.TotalLeaves==uint64(header.TransactionCount) && VerifyTransactionMerkleProof(header.TransactionRoot,proof)
}
