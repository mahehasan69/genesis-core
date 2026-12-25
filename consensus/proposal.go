package consensus

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"math"
	"sort"
)

var ErrInvalidProposal = errors.New("invalid proposal")

type Proposal struct {
	ChainID string
	Height uint64
	Round uint64
	BlockHash string
	ValidRound int64
	ValidRoundVotes []Vote
	ProposerPublicKey ed25519.PublicKey
	Signature []byte
}

func (p Proposal) signingBytes() []byte {
	out := []byte("GENESIS-CONSENSUS-PROPOSAL-v0.5")
	out = appendField(out, []byte(p.ChainID))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], p.Height); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], p.Round); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], uint64(p.ValidRound)); out = append(out, n[:]...)
	out = appendField(out, []byte(p.BlockHash))
	out = appendField(out, p.ProposerPublicKey)
	var count [4]byte
	binary.BigEndian.PutUint32(count[:], uint32(len(p.ValidRoundVotes)))
	out = append(out, count[:]...)
	for _, vote := range p.ValidRoundVotes {
		out = appendField(out, vote.signingBytes())
		out = appendField(out, vote.Signature)
	}
	return out
}

func (p Proposal) validateFields() error {
	if p.ChainID == "" || p.Height == 0 || p.BlockHash == "" ||
		len(p.ProposerPublicKey) != ed25519.PublicKeySize ||
		len(p.ChainID) > math.MaxUint32 || len(p.BlockHash) > math.MaxUint32 ||
		p.ValidRound < -1 || (p.ValidRound >= 0 && uint64(p.ValidRound) >= p.Round) ||
		(p.ValidRound == -1 && len(p.ValidRoundVotes) != 0) ||
		(p.ValidRound >= 0 && len(p.ValidRoundVotes) == 0) {
		return ErrInvalidProposal
	}
	for i, vote := range p.ValidRoundVotes {
		if vote.ChainID != p.ChainID || vote.Height != p.Height ||
			vote.Round != uint64(p.ValidRound) || vote.Step != Prevote ||
			vote.BlockHash != p.BlockHash || len(vote.ValidatorPublicKey) != ed25519.PublicKeySize ||
			(i > 0 && string(p.ValidRoundVotes[i-1].ValidatorPublicKey) >= string(vote.ValidatorPublicKey)) {
			return ErrInvalidProposal
		}
	}
	return nil
}

func SignProposal(p *Proposal, privateKey ed25519.PrivateKey) error {
	if p == nil || len(privateKey) != ed25519.PrivateKeySize { return ErrInvalidProposal }
	p.ProposerPublicKey = append(ed25519.PublicKey(nil), privateKey.Public().(ed25519.PublicKey)...)
	p.ValidRoundVotes = append([]Vote(nil), p.ValidRoundVotes...)
	for i := range p.ValidRoundVotes {
		p.ValidRoundVotes[i] = cloneVote(p.ValidRoundVotes[i])
	}
	sort.Slice(p.ValidRoundVotes, func(i, j int) bool {
		return string(p.ValidRoundVotes[i].ValidatorPublicKey) < string(p.ValidRoundVotes[j].ValidatorPublicKey)
	})
	if err := p.validateFields(); err != nil { return err }
	p.Signature = ed25519.Sign(privateKey, p.signingBytes())
	return nil
}

func (p Proposal) Verify(set *ValidatorSet, chainID string, height uint64) error {
	if err := p.validateFields(); err != nil { return err }
	if set == nil || p.ChainID != chainID || p.Height != height { return ErrInvalidProposal }
	expected := set.Proposer(p.Height, p.Round)
	if string(expected.PublicKey) != string(p.ProposerPublicKey) { return ErrInvalidProposal }
	if len(p.Signature) != ed25519.SignatureSize ||
		!ed25519.Verify(p.ProposerPublicKey, p.signingBytes(), p.Signature) {
		return ErrInvalidProposal
	}
	if p.ValidRound >= 0 {
		ok, err := set.HasQuorum(p.ValidRoundVotes, p.ChainID, p.Height, uint64(p.ValidRound), Prevote, p.BlockHash)
		if err != nil || !ok { return ErrInvalidProposal }
	}
	return nil
}
