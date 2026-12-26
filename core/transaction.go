package core

import (
	"crypto/ed25519"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"

	"github.com/mahehasan69/genesis-core/economics"
	"errors"
)

var (
	ErrInvalidPublicKey = errors.New("invalid public key")
	ErrInvalidSignature = errors.New("invalid transaction signature")
	ErrInvalidAmount    = errors.New("amount must be greater than zero")
	ErrUnsupportedTransactionVersion = errors.New("unsupported transaction version")
	ErrInvalidFeeFields = errors.New("invalid transaction fee fields")
	ErrUnsupportedTransactionAction = errors.New("unsupported economic transaction action")
)

const (
	TransactionVersionLegacy uint8 = 0
	TransactionVersionFeeAware uint8 = 1
	TransactionVersionChainBound uint8 = 2
	TransactionVersionEconomic uint8 = 3
	TransactionVersionGovernance uint8 = 4
	TransactionVersionEvidence uint8 = 5
)

type TransactionAction uint8

const (
	ActionTransfer TransactionAction = iota
	ActionBond
	ActionUnbond
	ActionWithdraw
	ActionSetCommission
	ActionSubmitProposal
	ActionVote
	ActionReportDoubleSign
	ActionUnjail
)

type Transaction struct {
	Version uint8
	Action TransactionAction
	ChainID string
	FeeCapPerUnit uint64
	TipPerUnit uint64
	Sender    []byte
	Recipient []byte
	Amount    uint64
	Nonce     uint64
	Signature []byte
	Payload []byte
}

func (tx Transaction) signingBytes() []byte {
	out := make([]byte, 0, len(tx.Sender)+len(tx.Recipient)+64)
	if tx.Version == TransactionVersionFeeAware {
		out = append(out, []byte("GENESIS-TX-v1")...)
		out = append(out, tx.Version)
		out = appendUint64(out, tx.FeeCapPerUnit)
		out = appendUint64(out, tx.TipPerUnit)
	} else if tx.Version == TransactionVersionChainBound {
		out = append(out, []byte("GENESIS-TX-v2")...)
		out = append(out, tx.Version)
		out = appendUint64(out, uint64(len(tx.ChainID)))
		out = append(out, []byte(tx.ChainID)...)
		out = appendUint64(out, tx.FeeCapPerUnit)
		out = appendUint64(out, tx.TipPerUnit)
	} else if tx.Version == TransactionVersionEconomic || tx.Version == TransactionVersionGovernance || tx.Version == TransactionVersionEvidence {
		if tx.Version==TransactionVersionGovernance { out=append(out,[]byte("GENESIS-TX-v4")...) } else if tx.Version==TransactionVersionEvidence { out=append(out,[]byte("GENESIS-TX-v5")...) } else { out = append(out, []byte("GENESIS-TX-v3")...) }
		out = append(out, tx.Version, byte(tx.Action))
		out = appendUint64(out, uint64(len(tx.ChainID)))
		out = append(out, []byte(tx.ChainID)...)
		out = appendUint64(out, tx.FeeCapPerUnit)
		out = appendUint64(out, tx.TipPerUnit)
	}
	out = append(out, tx.Sender...)
	out = append(out, tx.Recipient...)
	out = appendUint64(out, tx.Amount)
	out = appendUint64(out, tx.Nonce)
	if tx.Version==TransactionVersionGovernance || tx.Version==TransactionVersionEvidence { out=appendUint64(out,uint64(len(tx.Payload)));out=append(out,tx.Payload...) }
	return out
}

func (tx *Transaction) Sign(privateKey ed25519.PrivateKey) error {
	tx.Version = TransactionVersionLegacy
	tx.Action = ActionTransfer
	tx.ChainID = ""
	tx.FeeCapPerUnit = 0
	tx.TipPerUnit = 0
	tx.Payload = nil
	if len(privateKey) != ed25519.PrivateKeySize {
		return ErrInvalidSignature
	}
	tx.Sender = append([]byte(nil), privateKey.Public().(ed25519.PublicKey)...)
	tx.Signature = ed25519.Sign(privateKey, tx.signingBytes())
	return nil
}

func validEconomicAction(action TransactionAction)bool{return action==ActionTransfer||action==ActionBond||action==ActionUnbond||action==ActionWithdraw||action==ActionSetCommission||action==ActionUnjail}

func (tx Transaction) Verify() error {
	if tx.Version > TransactionVersionEvidence { return ErrUnsupportedTransactionVersion }
	if tx.Version == TransactionVersionLegacy && (tx.ChainID != "" || tx.FeeCapPerUnit != 0 || tx.TipPerUnit != 0) { return ErrInvalidFeeFields }
	if tx.Version == TransactionVersionFeeAware && (tx.ChainID != "" || tx.TipPerUnit > tx.FeeCapPerUnit) { return ErrInvalidFeeFields }
	if tx.Version == TransactionVersionChainBound && (tx.ChainID == "" || len(tx.ChainID) > 256 || tx.TipPerUnit > tx.FeeCapPerUnit) { return ErrInvalidFeeFields }
	if tx.Version == TransactionVersionEconomic && (tx.ChainID == "" || len(tx.ChainID) > 256 || tx.TipPerUnit > tx.FeeCapPerUnit || !validEconomicAction(tx.Action)) { return ErrInvalidFeeFields }
	if tx.Version == TransactionVersionGovernance && (tx.ChainID==""||len(tx.ChainID)>256||tx.TipPerUnit>tx.FeeCapPerUnit||tx.Action<ActionSubmitProposal||tx.Action>ActionVote){return ErrInvalidFeeFields}
	if tx.Version == TransactionVersionEvidence && (tx.ChainID==""||len(tx.ChainID)>256||tx.TipPerUnit>tx.FeeCapPerUnit||tx.Action!=ActionReportDoubleSign||len(tx.Payload)==0||len(tx.Payload)>65536||tx.Amount!=1){return ErrInvalidFeeFields}
	if tx.Version != TransactionVersionEconomic && tx.Version != TransactionVersionGovernance && tx.Version != TransactionVersionEvidence && tx.Action != ActionTransfer { return ErrInvalidFeeFields }
	if tx.Version==TransactionVersionGovernance { if tx.Action==ActionSubmitProposal&&(len(tx.Payload)==0||len(tx.Payload)>65536||tx.Amount==0){return ErrInvalidFeeFields};if tx.Action==ActionVote&&(len(tx.Payload)!=0||tx.Amount<1||tx.Amount>3){return ErrInvalidFeeFields} } else if tx.Version!=TransactionVersionEvidence && len(tx.Payload)!=0 { return ErrInvalidFeeFields }
	if len(tx.Sender) != ed25519.PublicKeySize || len(tx.Recipient) != ed25519.PublicKeySize {
		return ErrInvalidPublicKey
	}
	if tx.Amount == 0 && tx.Action != ActionSetCommission && tx.Action != ActionUnjail {
		return ErrInvalidAmount
	}
	if len(tx.Signature) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(tx.Sender), tx.signingBytes(), tx.Signature) {
		return ErrInvalidSignature
	}
	if tx.Version==TransactionVersionEvidence { if _,err:=tx.DoubleSignEvidencePayload();err!=nil{return err} }
	return nil
}

// DoubleSignEvidencePayload strictly decodes and verifies the signed
// consensus votes carried by an evidence transaction. It performs signature,
// chain, context and offender-key checks without requiring the current block height.
func (tx Transaction) DoubleSignEvidencePayload()(economics.DoubleSignEvidence,error){
	if tx.Version!=TransactionVersionEvidence||tx.Action!=ActionReportDoubleSign||tx.ChainID==""||len(tx.Payload)==0||len(tx.Payload)>65536{return economics.DoubleSignEvidence{},economics.ErrInvalidDoubleSignEvidence}
	var evidence economics.DoubleSignEvidence
	decoder:=json.NewDecoder(bytes.NewReader(tx.Payload));decoder.DisallowUnknownFields()
	if err:=decoder.Decode(&evidence);err!=nil{return economics.DoubleSignEvidence{},economics.ErrInvalidDoubleSignEvidence}
	if err:=decoder.Decode(new(any));err!=io.EOF{return economics.DoubleSignEvidence{},economics.ErrInvalidDoubleSignEvidence}
	if evidence.First.Height==^uint64(0)||economics.VerifyDoubleSignEvidence(evidence,tx.ChainID,evidence.First.Height+1)!=nil||
		string(tx.Recipient)!=string(evidence.First.ValidatorPublicKey){return economics.DoubleSignEvidence{},economics.ErrInvalidDoubleSignEvidence}
	return evidence,nil
}

func (tx Transaction) ID() string {
	return hashBytes(append(tx.signingBytes(), tx.Signature...))
}

func AccountID(publicKey []byte) string {
	return hex.EncodeToString(publicKey)
}

func (tx *Transaction) SignFeeAware(privateKey ed25519.PrivateKey, feeCapPerUnit, tipPerUnit uint64) error {
	if len(privateKey)!=ed25519.PrivateKeySize { return ErrInvalidSignature }
	tx.ChainID = ""
	if tipPerUnit>feeCapPerUnit { return ErrInvalidFeeFields }
	tx.Version=TransactionVersionFeeAware
	tx.Action=ActionTransfer
	tx.FeeCapPerUnit=feeCapPerUnit
	tx.TipPerUnit=tipPerUnit
	tx.Payload=nil
	tx.Sender=append([]byte(nil),privateKey.Public().(ed25519.PublicKey)...)
	tx.Signature=ed25519.Sign(privateKey,tx.signingBytes())
	return nil
}

 
// SignForChain creates a fee-aware transaction whose signature is bound to one
// exact chain identifier, preventing cross-chain replay.
func (tx *Transaction) SignForChain(privateKey ed25519.PrivateKey, chainID string, feeCapPerUnit, tipPerUnit uint64) error {
	if len(privateKey) != ed25519.PrivateKeySize { return ErrInvalidSignature }
	if chainID == "" || len(chainID) > 256 || tipPerUnit > feeCapPerUnit { return ErrInvalidFeeFields }
	tx.Version = TransactionVersionChainBound
	tx.Action = ActionTransfer
	tx.ChainID = chainID
	tx.FeeCapPerUnit = feeCapPerUnit
	tx.TipPerUnit = tipPerUnit
	tx.Payload = nil
	tx.Sender = append([]byte(nil), privateKey.Public().(ed25519.PublicKey)...)
	tx.Signature = ed25519.Sign(privateKey, tx.signingBytes())
	return nil
}


// SignEconomicForChain creates a chain-bound transaction whose action is
// included in its signature. Bond/unbond/withdraw/commission use Recipient as the
// validator public key; commission Amount is parts per million.
func (tx *Transaction) SignEconomicForChain(privateKey ed25519.PrivateKey,chainID string,action TransactionAction,feeCapPerUnit,tipPerUnit uint64)error{
	if len(privateKey)!=ed25519.PrivateKeySize{return ErrInvalidSignature}
	if chainID==""||len(chainID)>256||tipPerUnit>feeCapPerUnit||!validEconomicAction(action){return ErrInvalidFeeFields}
	tx.Version=TransactionVersionEconomic
	tx.Action=action
	tx.ChainID=chainID
	tx.FeeCapPerUnit=feeCapPerUnit
	tx.TipPerUnit=tipPerUnit
	tx.Payload=nil
	tx.Sender=append([]byte(nil),privateKey.Public().(ed25519.PublicKey)...)
	tx.Signature=ed25519.Sign(privateKey,tx.signingBytes())
	return nil
}

func (tx *Transaction) SignGovernanceForChain(privateKey ed25519.PrivateKey,chainID string,action TransactionAction,recipient []byte,amount uint64,payload []byte,feeCapPerUnit,tipPerUnit uint64)error{
	if len(privateKey)!=ed25519.PrivateKeySize{return ErrInvalidSignature}
	if chainID==""||len(chainID)>256||tipPerUnit>feeCapPerUnit||(action!=ActionSubmitProposal&&action!=ActionVote){return ErrInvalidFeeFields}
	tx.Version=TransactionVersionGovernance
	tx.Action=action
	tx.ChainID=chainID
	tx.FeeCapPerUnit=feeCapPerUnit
	tx.TipPerUnit=tipPerUnit
	tx.Sender=append([]byte(nil),privateKey.Public().(ed25519.PublicKey)...)
	tx.Recipient=append([]byte(nil),recipient...)
	tx.Amount=amount
	tx.Payload=append([]byte(nil),payload...)
	tx.Signature=ed25519.Sign(privateKey,tx.signingBytes())
	return tx.Verify()
}

 
// SignDoubleSignReportForChain creates a fee-paying, chain-bound transaction
// that submits cryptographically verifiable conflicting votes for slashing.
func (tx *Transaction) SignDoubleSignReportForChain(privateKey ed25519.PrivateKey,chainID string,evidence economics.DoubleSignEvidence,feeCapPerUnit,tipPerUnit uint64)error{
	if len(privateKey)!=ed25519.PrivateKeySize||chainID==""||len(chainID)>256||tipPerUnit>feeCapPerUnit{return ErrInvalidFeeFields}
	if evidence.First.Height==^uint64(0){return ErrInvalidFeeFields}
	if err:=economics.VerifyDoubleSignEvidence(evidence,chainID,evidence.First.Height+1);err!=nil{return err}
	if string(evidence.First.ValidatorPublicKey)!=string(evidence.Second.ValidatorPublicKey){return ErrInvalidFeeFields}
	payload,err:=json.Marshal(evidence);if err!=nil||len(payload)>65536{return ErrInvalidFeeFields}
	tx.Version=TransactionVersionEvidence
	tx.Action=ActionReportDoubleSign
	tx.ChainID=chainID
	tx.FeeCapPerUnit=feeCapPerUnit
	tx.TipPerUnit=tipPerUnit
	tx.Sender=append([]byte(nil),privateKey.Public().(ed25519.PublicKey)...)
	tx.Recipient=append([]byte(nil),evidence.First.ValidatorPublicKey...)
	tx.Amount=1
	tx.Payload=payload
	tx.Signature=ed25519.Sign(privateKey,tx.signingBytes())
	return tx.Verify()
}
