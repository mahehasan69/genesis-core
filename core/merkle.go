package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
)

var ErrAccountProofNotFound = errors.New("account not found in state")

type MerkleSibling struct {
	Hash string `json:"hash"`
	Left bool `json:"left"`
}

// AccountProof is a membership proof against the canonical account-state root.
type AccountProof struct {
	AccountID string `json:"account_id"`
	Account Account `json:"account"`
	Index uint64 `json:"index"`
	TotalLeaves uint64 `json:"total_leaves"`
	Siblings []MerkleSibling `json:"siblings"`
}

func accountLeafHash(id string, account Account) [32]byte {
	data:=[]byte("GENESIS-ACCOUNT-LEAF-v1")
	data=appendUint64(data,uint64(len(id)))
	data=append(data,[]byte(id)...)
	data=appendUint64(data,account.Balance)
	data=appendUint64(data,account.Nonce)
	return sha256.Sum256(data)
}

func accountNodeHash(left,right [32]byte) [32]byte {
	data:=make([]byte,0, len("GENESIS-ACCOUNT-NODE-v1")+64)
	data=append(data,[]byte("GENESIS-ACCOUNT-NODE-v1")...)
	data=append(data,left[:]...)
	data=append(data,right[:]...)
	return sha256.Sum256(data)
}

func emptyAccountRoot() [32]byte {
	return sha256.Sum256([]byte("GENESIS-ACCOUNT-EMPTY-v1"))
}

func sortedAccountIDs(accounts map[string]Account) []string {
	ids:=make([]string,0,len(accounts))
	for id:=range accounts { ids=append(ids,id) }
	sort.Strings(ids)
	return ids
}

func accountMerkleRoot(accounts map[string]Account) string {
	ids:=sortedAccountIDs(accounts)
	if len(ids)==0 { root:=emptyAccountRoot();return hex.EncodeToString(root[:]) }
	level:=make([][32]byte,len(ids))
	for i,id:=range ids { level[i]=accountLeafHash(id,accounts[id]) }
	for len(level)>1 {
		next:=make([][32]byte,0,(len(level)+1)/2)
		for i:=0;i<len(level);i+=2 {
			right:=level[i]
			if i+1<len(level) { right=level[i+1] }
			next=append(next,accountNodeHash(level[i],right))
		}
		level=next
	}
	return hex.EncodeToString(level[0][:])
}

// AccountStateRoot computes the canonical account-state Merkle root for a snapshot.\nfunc AccountStateRoot(accounts map[string]Account) string { return accountMerkleRoot(accounts) }\n\nfunc (l *Ledger) StateRoot() string { return accountMerkleRoot(l.accounts) }

// AccountProof builds a deterministic Merkle membership proof for an account.
func (l *Ledger) AccountProof(id string) (AccountProof,error) {
	ids:=sortedAccountIDs(l.accounts)
	index:=-1
	for i,key:=range ids { if key==id { index=i;break } }
	if index<0 { return AccountProof{},ErrAccountProofNotFound }
	level:=make([][32]byte,len(ids))
	for i,key:=range ids { level[i]=accountLeafHash(key,l.accounts[key]) }
	proof:=AccountProof{AccountID:id,Account:l.accounts[id],Index:uint64(index),TotalLeaves:uint64(len(ids)),Siblings:make([]MerkleSibling,0)}
	position:=index
	for len(level)>1 {
		sibling:=position^1
		if sibling>=len(level) { sibling=position }
		hash:=hex.EncodeToString(level[sibling][:])
		proof.Siblings=append(proof.Siblings,MerkleSibling{Hash:hash,Left:sibling<position})
		next:=make([][32]byte,0,(len(level)+1)/2)
		for i:=0;i<len(level);i+=2 {
			right:=level[i]
			if i+1<len(level) { right=level[i+1] }
			next=append(next,accountNodeHash(level[i],right))
		}
		position/=2
		level=next
	}
	return proof,nil
}

// VerifyAccountProof validates membership and all sibling directions against root.
func VerifyAccountProof(root string,proof AccountProof) bool {
	if proof.TotalLeaves==0 || proof.Index>=proof.TotalLeaves || proof.AccountID=="" { return false }
	rootBytes,err:=hex.DecodeString(root)
	if err!=nil || len(rootBytes)!=32 || hex.EncodeToString(rootBytes)!=root { return false }
	current:=accountLeafHash(proof.AccountID,proof.Account)
	position:=proof.Index
	width:=proof.TotalLeaves
	expectedDepth:=0
	for width>1 { expectedDepth++;width=(width+1)/2 }
	if len(proof.Siblings)!=expectedDepth { return false }
	width=proof.TotalLeaves
	for _,sibling:=range proof.Siblings {
		siblingBytes,decodeErr:=hex.DecodeString(sibling.Hash)
		if decodeErr!=nil || len(siblingBytes)!=32 || hex.EncodeToString(siblingBytes)!=sibling.Hash { return false }
		var siblingHash [32]byte
		copy(siblingHash[:],siblingBytes)
		expectedLeft:=position%2==1
		if sibling.Left!=expectedLeft { return false }
		if position%2==0 && position+1>=width && siblingHash!=current { return false }
		if sibling.Left { current=accountNodeHash(siblingHash,current) } else { current=accountNodeHash(current,siblingHash) }
		position/=2
		width=(width+1)/2
	}
	return position==0 && width==1 && hex.EncodeToString(current[:])==root
}
