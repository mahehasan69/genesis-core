package consensus

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"math"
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
	out := []byte("GENESIS-CONSENSUS-PROPOSAL-v0.4")
	out = appendField(out, []byte(p.ChainID))
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], p.Height); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], p.Round); out = append(out, n[:]...)
	binary.BigEndian.PutUint64(n[:], uint64(p.ValidRound)); out = append(out, n[:]...)
	out = appendField(out, []byte(p.BlockHash))
	out = appendField(out, p.ProposerPublicKey)
	return out
}

func (p Proposal) validateFields() error {
	if p.ChainID == "" || p.Height == 0 || p.BlockHash == "" ||
		len(p.ProposerPublicKey) != ed25519.PublicKeySize ||
		len(p.ChainID) > math.MaxUint32 || len(p.BlockHash) > math.MaxUint32 ||
		p.ValidRound < -1 || (p.ValidRound >= 0 && uint64(p.ValidRound) >= p.Round) ||
		(p.ValidRound == -1 && len(p.ValidRoundVotes) != 0) {
		return ErrInvalidProposal
	}
	return nil
}

func SignProposal(p *Proposal, privateKey ed25519.PrivateKey) error {
	if p == nil || len(privateKey) != ed25519.PrivateKeySize { return ErrInvalidProposal }
	p.ProposerPublicKey = append(ed25519.PublicKey(nil), privateKey.Public().(ed25519.PublicKey)...)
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
