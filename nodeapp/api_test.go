package nodeapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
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
