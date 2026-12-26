package economics
import "testing"
func TestDoubleSignEvidenceCannotBeAppliedAtOffenceHeight(t *testing.T){
 state,policy,evidence,_:=slashingFixture(t)
 if err:=VerifyDoubleSignEvidence(evidence,"genesis-test",10);err==nil{t.Fatal("evidence accepted at offence height")}
 if _,_,err:=state.SlashDoubleSigner(evidence,policy,"genesis-test",10);err==nil{t.Fatal("slashing applied before offence height finalized")}
}
