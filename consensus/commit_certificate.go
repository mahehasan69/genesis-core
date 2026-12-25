package consensus

import (
	"bytes"
	"crypto/sha256"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"sort"
)

var ErrInvalidCommitCertificate = errors.New("invalid commit certificate")

// CommitCertificate is a canonical set of signed precommits for one block.
// The validator-set fingerprint prevents interpreting signatures under a
// different voting-power configuration.
type CommitCertificate struct {
	ChainID string
	Height uint64
	Round uint64
	BlockHash string
	ValidatorSetFingerprint string
	Votes []Vote
}

func cloneCertificateVote(v Vote) Vote {
	v.ValidatorPublicKey=append([]byte(nil),v.ValidatorPublicKey...)
	v.Signature=append([]byte(nil),v.Signature...)
	return v
}

// BuildCommitCertificate sorts and defensively copies precommits, then checks
// that they prove a strict greater-than-two-thirds weighted quorum.
func BuildCommitCertificate(votes []Vote,set *ValidatorSet,chainID string,height,round uint64,blockHash string)(CommitCertificate,error){
	if set==nil || len(votes)==0 { return CommitCertificate{},ErrInvalidCommitCertificate }
	c:=CommitCertificate{ChainID:chainID,Height:height,Round:round,BlockHash:blockHash,ValidatorSetFingerprint:set.Fingerprint(),Votes:make([]Vote,len(votes))}
	for i,v:=range votes { c.Votes[i]=cloneCertificateVote(v) }
	sort.Slice(c.Votes,func(i,j int)bool{return bytes.Compare(c.Votes[i].ValidatorPublicKey,c.Votes[j].ValidatorPublicKey)<0})
	if err:=c.Verify(set);err!=nil{return CommitCertificate{},err}
	return c,nil
}

// Verify rejects non-canonical ordering, duplicate signers, wrong context,
// non-precommit votes, unknown validators, invalid signatures, and insufficient
// voting power.
func(c CommitCertificate)Verify(set *ValidatorSet)error{
	if set==nil || c.ChainID=="" || uint64(len(c.ChainID))>math.MaxUint32 || c.Height==0 || len(c.Votes)==0 ||
		c.ValidatorSetFingerprint!=set.Fingerprint() || len(c.BlockHash)!=64 {
		return ErrInvalidCommitCertificate
	}
	raw,err:=hex.DecodeString(c.BlockHash)
	if err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=c.BlockHash{return ErrInvalidCommitCertificate}
	var power uint64
	var previous []byte
	for _,v:=range c.Votes{
		if v.Step!=Precommit || v.ChainID!=c.ChainID || v.Height!=c.Height || v.Round!=c.Round || v.BlockHash!=c.BlockHash || v.Verify(set)!=nil {
			return ErrInvalidCommitCertificate
		}
		if previous!=nil && bytes.Compare(previous,v.ValidatorPublicKey)>=0{return ErrInvalidCommitCertificate}
		validator,ok:=set.Validator(v.ValidatorPublicKey);if !ok{return ErrInvalidCommitCertificate}
		if math.MaxUint64-power<validator.Power{return ErrVotingPowerOverflow}
		power+=validator.Power
		previous=append(previous[:0],v.ValidatorPublicKey...)
	}
	if power<set.QuorumPower(){return ErrInsufficientQuorum}
	return nil
}

// Digest returns a deterministic identifier for the exact certificate,
// including its validator-set fingerprint and every signature.
func(c CommitCertificate)Digest()(string,error){
	if c.ChainID=="" || uint64(len(c.ChainID))>math.MaxUint32 || c.Height==0 || len(c.BlockHash)!=64 || len(c.ValidatorSetFingerprint)!=64 || len(c.Votes)==0{return "",ErrInvalidCommitCertificate}
	if raw,err:=hex.DecodeString(c.BlockHash);err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=c.BlockHash{return "",ErrInvalidCommitCertificate}
	if raw,err:=hex.DecodeString(c.ValidatorSetFingerprint);err!=nil || len(raw)!=32 || hex.EncodeToString(raw)!=c.ValidatorSetFingerprint{return "",ErrInvalidCommitCertificate}
	var previous []byte
	for _,vote:=range c.Votes{
		if vote.ChainID!=c.ChainID || vote.Height!=c.Height || vote.Round!=c.Round || vote.Step!=Precommit || vote.BlockHash!=c.BlockHash || len(vote.ValidatorPublicKey)!=ed25519.PublicKeySize || len(vote.Signature)!=ed25519.SignatureSize{return "",ErrInvalidCommitCertificate}
		if previous!=nil && bytes.Compare(previous,vote.ValidatorPublicKey)>=0{return "",ErrInvalidCommitCertificate}
		previous=append(previous[:0],vote.ValidatorPublicKey...)
	}
	data:=append([]byte("GENESIS-COMMIT-CERTIFICATE-v1"),0)
	data=appendField(data,[]byte(c.ChainID))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:],c.Height);data=append(data,n[:]...)
	binary.BigEndian.PutUint64(n[:],c.Round);data=append(data,n[:]...)
	data=appendField(data,[]byte(c.BlockHash))
	data=appendField(data,[]byte(c.ValidatorSetFingerprint))
	for _,v:=range c.Votes{
		data=appendField(data,v.signingBytes())
		data=appendField(data,v.Signature)
	}
	sum:=sha256.Sum256(data)
	return hex.EncodeToString(sum[:]),nil
}
