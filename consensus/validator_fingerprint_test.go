package consensus

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/economics"
)

func TestValidatorSetFingerprintMatchesCoreAndEconomicEvidenceCommitments(t *testing.T){
	validators:=make([]Validator,3)
	genesis:=make([]core.GenesisValidator,3)
	evidenceSet:=make([]economics.ValidatorSetEntry,3)
	for i:=range validators{
		pub,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
		power:=uint64(i+2)
		validators[i]=Validator{PublicKey:pub,Power:power}
		genesis[i]=core.GenesisValidator{PublicKey:pub,Power:power}
		evidenceSet[i]=economics.ValidatorSetEntry{PublicKey:pub,Power:power}
	}
	set,err:=NewValidatorSet(validators);if err!=nil{t.Fatal(err)}
	coreFingerprint,err:=core.CalculateValidatorSetFingerprint(genesis);if err!=nil{t.Fatal(err)}
	economicFingerprint,err:=economics.CalculateValidatorSetFingerprint(evidenceSet);if err!=nil{t.Fatal(err)}
	if set.Fingerprint()!=coreFingerprint||set.Fingerprint()!=economicFingerprint{t.Fatalf("validator fingerprint mismatch: consensus=%s core=%s economics=%s",set.Fingerprint(),coreFingerprint,economicFingerprint)}
}
