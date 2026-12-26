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
	TimeoutCertificate *TimeoutCertificate
	ProposerPublicKey ed25519.PublicKey
	Signature []byte
}

func cloneProposalValue(p Proposal) Proposal {
	out := p
	out.ProposerPublicKey = append([]byte(nil), p.ProposerPublicKey...)
	out.Signature = append([]byte(nil), p.Signature...)
	out.ValidRoundVotes = make([]Vote, len(p.ValidRoundVotes))
	for i, vote := range p.ValidRoundVotes { out.ValidRoundVotes[i] = cloneVote(vote) }
	if p.TimeoutCertificate != nil {
		cert := cloneTimeoutCertificate(*p.TimeoutCertificate)
		out.TimeoutCertificate = &cert
	}
	return out
}

func (p Proposal) signingBytes() []byte {
	out := []byte("GENESIS-CONSENSUS-PROPOSAL-v0.6")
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
	if p.TimeoutCertificate == nil {
		out = append(out, 0)
	} else {
		out = append(out, 1)
		tc := p.TimeoutCertificate
		out = appendField(out, []byte(tc.ChainID))
		binary.BigEndian.PutUint64(n[:], tc.Height); out = append(out, n[:]...)
		binary.BigEndian.PutUint64(n[:], tc.Round); out = append(out, n[:]...)
		binary.BigEndian.PutUint32(count[:], uint32(len(tc.Messages)))
		out = append(out, count[:]...)
		for _, m := range tc.Messages {
			out = appendField(out, m.signingBytes())
			out = appendField(out, m.Signature)
		}
	}
	return out
}

func (p Proposal) validateFields() error {
	if p.ChainID == "" || p.Height == 0 || p.BlockHash == "" ||
		len(p.ProposerPublicKey) != ed25519.PublicKeySize ||
		len(p.ChainID) > math.MaxUint32 || len(p.BlockHash) > math.MaxUint32 ||
		p.ValidRound < -1 || (p.ValidRound >= 0 && uint64(p.ValidRound) >= p.Round) ||
		(p.ValidRound == -1 && len(p.ValidRoundVotes) != 0) ||
		(p.ValidRound >= 0 && len(p.ValidRoundVotes) == 0) ||
		(p.Round == 0 && p.TimeoutCertificate != nil) ||
		(p.Round > 0 && p.TimeoutCertificate == nil) {
		return ErrInvalidProposal
	}
	if p.TimeoutCertificate != nil {
		tc := p.TimeoutCertificate
		if tc.ChainID != p.ChainID || tc.Height != p.Height || tc.Round == ^uint64(0) || tc.Round+1 != p.Round {
			return ErrInvalidProposal
		}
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
	if p.TimeoutCertificate != nil {
		tc := cloneTimeoutCertificate(*p.TimeoutCertificate)
		sort.Slice(tc.Messages, func(i, j int) bool {
			return string(tc.Messages[i].ValidatorPublicKey) < string(tc.Messages[j].ValidatorPublicKey)
		})
		p.TimeoutCertificate = &tc
	}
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
	if p.TimeoutCertificate != nil {
		if err := p.TimeoutCertificate.Verify(set, p.ChainID, p.Height); err != nil { return ErrInvalidProposal }
		highestHash, highestRound, err := p.TimeoutCertificate.HighestLock()
		if err != nil { return ErrInvalidProposal }
		if highestRound >= 0 {
			if p.BlockHash != highestHash {
				if p.ValidRound <= highestRound { return ErrInvalidProposal }
			} else if p.ValidRound >= 0 && p.ValidRound < highestRound {
				return ErrInvalidProposal
			}
		}
	}
	if p.ValidRound >= 0 {
		ok, err := set.HasQuorum(p.ValidRoundVotes, p.ChainID, p.Height, uint64(p.ValidRound), Prevote, p.BlockHash)
		if err != nil || !ok { return ErrInvalidProposal }
	}
	return nil
}

func (e ProposalEquivocationEvidence) Verify(set *ValidatorSet, chainID string, height uint64) error {
	a, b := e.First, e.Second
	if a.Verify(set, chainID, height) != nil || b.Verify(set, chainID, height) != nil ||
		a.Round != b.Round || string(a.ProposerPublicKey) != string(b.ProposerPublicKey) ||
		a.BlockHash == b.BlockHash {
		return ErrInvalidProposal
	}
	return nil
}
