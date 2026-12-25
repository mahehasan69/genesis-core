package nodeapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"github.com/mahehasan69/genesis-core/core"
	"github.com/mahehasan69/genesis-core/core"
)

func TestOperatorAPIRejectsNonLoopbackBind(t *testing.T) {
	api:=NewAPIServer(&Runtime{})
	if err:=api.Start("0.0.0.0:0");err==nil {
		_ = api.Close(nil)
		t.Fatal("expected unauthenticated API to reject a non-loopback bind")
	}
}

func TestOperatorAPIBindsLoopbackOnly(t *testing.T) {
	api:=NewAPIServer(&Runtime{})
	if err:=api.Start("127.0.0.1:0");err!=nil{t.Fatalf("loopback bind rejected: %v",err)}
	if api.Addr()==""{t.Fatal("API did not expose its bound address")}
	if err:=api.Close(context.Background());err!=nil{t.Fatal(err)}
}

 
func TestOperatorAPIReturnsConsensusFeeSchedule(t *testing.T) {
	api := NewAPIServer(&Runtime{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/fees", nil)
	api.handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("fee schedule endpoint returned %d", recorder.Code) }
	var policy core.FeePolicy
	if err := json.Unmarshal(recorder.Body.Bytes(), &policy); err != nil { t.Fatal(err) }
	if policy != core.DefaultFeePolicy() { t.Fatalf("API fee policy mismatch: %+v", policy) }
}

 
func TestOperatorAPIReturnsSupplyInvariant(t *testing.T) {
	ledger, err := core.OpenBoltLedger(filepath.Join(t.TempDir(),"ledger.db"), map[string]uint64{"genesis-account":123})
	if err != nil { t.Fatal(err) }
	defer ledger.Close()
	api := NewAPIServer(&Runtime{Ledger:ledger})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/supply", nil)
	api.handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK { t.Fatalf("supply endpoint returned %d: %s", recorder.Code, recorder.Body.String()) }
	var summary core.SupplySummary
	if err := json.Unmarshal(recorder.Body.Bytes(), &summary); err != nil { t.Fatal(err) }
	if summary.InitialSupply != 123 || summary.CirculatingSupply != 123 || summary.BurnedSupply != 0 || !summary.InvariantValid {
		t.Fatalf("unexpected supply API result: %+v", summary)
	}
}
