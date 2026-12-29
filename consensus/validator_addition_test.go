package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
)

func TestNewValidatorSetAdditionBuildsAuthorizedNextSet(t *testing.T) {
	const chainID = "validator-addition-test"
	keys := make([]ed25519.PrivateKey, 3)
	validators := make([]Validator, 2)
	for i := range keys {
		pub, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil { t.Fatal(err) }
		keys[i] = private
		if i < 2 { validators[i] = Validator{PublicKey: pub, Power: uint64(i+1)} }
	}
	current, err := NewValidatorSet(validators)
	if err != nil { t.Fatal(err) }

	transition, candidate, err := NewValidatorSetAddition(current, 2, []Validator{{
		PublicKey: keys[2].Public().(ed25519.PublicKey), Power: 3,
	}})
	if err != nil { t.Fatalf("build validator addition: %v", err) }
	if candidate.Len() != 3 || transition.ActivationHeight != 2 {
		t.Fatalf("unexpected candidate set or activation: len=%d height=%d", candidate.Len(), transition.ActivationHeight)
	}
	if transition.PreviousValidatorSetFingerprint != current.Fingerprint() ||
		transition.NextValidatorSetFingerprint != candidate.Fingerprint() {
		t.Fatal("transition fingerprints do not match the current and candidate sets")
	}
	for _, validator := range current.Validators() {
		if added, ok := candidate.Validator(validator.PublicKey); !ok || added.Power != validator.Power {
			t.Fatal("addition did not preserve an existing validator and its power")
		}
	}
	if _, ok := candidate.Validator(keys[2].Public().(ed25519.PublicKey)); !ok {
		t.Fatal("new validator is missing from candidate set")
	}

	ledger := core.NewLedger(nil)
	genesis, err := ledger.BlockByHeight(0)
	if err != nil { t.Fatal(err) }
	block := core.NewBlock(1, genesis.Hash, nil)
	block.BaseFeePerUnit = core.DefaultFeePolicy().BaseFeePerUnit
	block.NextValidatorSetFingerprint = candidate.Fingerprint()
	block.Hash = block.CalculateHash()

	votes := make([]Vote, 0, 2)
	for i := 0; i < 2; i++ {
		vote := Vote{ChainID: chainID, Height: 1, Round: 0, Step: Precommit, BlockHash: block.Hash}
		if err := SignVote(&vote, keys[i]); err != nil { t.Fatal(err) }
		votes = append(votes, vote)
	}
	certificate, err := BuildCommitCertificate(votes, current, chainID, 1, 0, block.Hash)
	if err != nil { t.Fatalf("build current-set certificate: %v", err) }
	verified, err := transition.Verify(block.Header(), certificate, chainID, current)
	if err != nil { t.Fatalf("verify validator addition: %v", err) }
	if verified.Fingerprint() != candidate.Fingerprint() {
		t.Fatal("verified transition returned a different validator set")
	}
}

func TestNewValidatorSetAdditionRejectsInvalidOrDuplicateMembers(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil { t.Fatal(err) }
	current, err := NewValidatorSet([]Validator{{PublicKey: pub, Power: 1}})
	if err != nil { t.Fatal(err) }

	if _, _, err := NewValidatorSetAddition(current, 2, nil); err == nil {
		t.Fatal("empty addition was accepted")
	}
	if _, _, err := NewValidatorSetAddition(current, 0, []Validator{{PublicKey: pub, Power: 1}}); err == nil {
		t.Fatal("zero activation height was accepted")
	}
	if _, _, err := NewValidatorSetAddition(current, 2, []Validator{{PublicKey: pub, Power: 2}}); err == nil {
		t.Fatal("duplicate existing validator was accepted")
	}
	if _, _, err := NewValidatorSetAddition(current, 2, []Validator{{PublicKey: pub[:ed25519.PublicKeySize-1], Power: 1}}); err == nil {
		t.Fatal("invalid public key was accepted")
	}
	if _, _, err := NewValidatorSetAddition(current, 2, []Validator{{PublicKey: pub, Power: 0}}); err == nil {
		t.Fatal("zero voting power was accepted")
	}
}
