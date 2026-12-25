package nodeapp

import (
	"context"
	"testing"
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
