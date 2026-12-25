package core

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
)

var (
	ErrInvalidPublicKey = errors.New("invalid public key")
	ErrInvalidSignature = errors.New("invalid transaction signature")
	ErrInvalidAmount    = errors.New("amount must be greater than zero")
)

type Transaction struct {
	Sender    []byte
	Recipient []byte
	Amount    uint64
	Nonce     uint64
	Signature []byte
}

func (tx Transaction) signingBytes() []byte {
	out := make([]byte, 0, len(tx.Sender)+len(tx.Recipient)+16)
	out = append(out, tx.Sender...)
	out = append(out, tx.Recipient...)
	out = appendUint64(out, tx.Amount)
	out = appendUint64(out, tx.Nonce)
	return out
}

func (tx *Transaction) Sign(privateKey ed25519.PrivateKey) error {
	if len(privateKey) != ed25519.PrivateKeySize {
		return ErrInvalidSignature
	}
	tx.Sender = append([]byte(nil), privateKey.Public().(ed25519.PublicKey)...)
	tx.Signature = ed25519.Sign(privateKey, tx.signingBytes())
	return nil
}

func (tx Transaction) Verify() error {
	if len(tx.Sender) != ed25519.PublicKeySize || len(tx.Recipient) != ed25519.PublicKeySize {
		return ErrInvalidPublicKey
	}
	if tx.Amount == 0 {
		return ErrInvalidAmount
	}
	if len(tx.Signature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(tx.Sender), tx.signingBytes(), tx.Signature) {
		return ErrInvalidSignature
	}
	return nil
}

func (tx Transaction) ID() string {
	return hashBytes(append(tx.signingBytes(), tx.Signature...))
}

func AccountID(publicKey []byte) string {
	return hex.EncodeToString(publicKey)
}
