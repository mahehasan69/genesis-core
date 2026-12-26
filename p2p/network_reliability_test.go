package p2p
import("testing";"time")
func TestAuthenticatedPeerDisconnectIsRemovedFromRoutingTable(t *testing.T){
 left:=testNode(t,"disconnect-recovery",nil);right:=testNode(t,"disconnect-recovery",nil)
 if err:=right.Start("127.0.0.1:0");err!=nil{t.Fatal(err)};defer left.Close();defer right.Close()
 if err:=left.Connect(right.Addr());err!=nil{t.Fatal(err)};if left.PeerCount()!=1{t.Fatal("peer not registered")}
 if err:=right.Close();err!=nil{t.Fatal(err)}
 deadline:=time.Now().Add(2*time.Second);for time.Now().Before(deadline)&&left.PeerCount()!=0{time.Sleep(5*time.Millisecond)}
 if left.PeerCount()!=0{t.Fatal("disconnected peer remains routable")}
}
func TestClosedPeerCannotReceiveFurtherDirectMessages(t *testing.T){
 received:=make(chan struct{},1);left:=testNode(t,"closed-peer-send",nil);right:=testNode(t,"closed-peer-send",func(Message){received<-struct{}{}})
 if err:=right.Start("127.0.0.1:0");err!=nil{t.Fatal(err)};defer left.Close()
 if err:=left.Connect(right.Addr());err!=nil{t.Fatal(err)};if err:=right.Close();err!=nil{t.Fatal(err)}
 if err:=left.SendToPeer(right.ID(),"application",map[string]int{"n":1});err==nil{t.Fatal("send to disconnected peer succeeded")}
 select{case <-received:t.Fatal("closed peer received a message");case <-time.After(20*time.Millisecond):}
}
