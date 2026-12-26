package mempool
import("crypto/ed25519";"crypto/rand";"errors";"sync";"sync/atomic";"testing";"github.com/mahehasan69/genesis-core/core")
func TestMempoolRejectsSignatureSpamAndEnforcesHardCapacity(t *testing.T){
 const capacity=24
 pool,err:=New(capacity,nil);if err!=nil{t.Fatal(err)}
 for i:=0;i<capacity+40;i++{_,sender,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};tx:=makeTx(t,sender,recipient,1,1);if i<capacity{if err:=pool.Add(tx);err!=nil{t.Fatalf("valid tx %d: %v",i,err)}}else if err:=pool.Add(tx);!errors.Is(err,ErrFull){t.Fatalf("over-capacity result %v",err)}}
 if pool.Len()!=capacity{t.Fatalf("pool length %d",pool.Len())}
 _,sender,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 invalid:=makeTx(t,sender,recipient,1,1);invalid.Signature[0]^=0xff
 if err:=pool.Add(invalid);err==nil{t.Fatal("invalid signature accepted")};if pool.Len()!=capacity{t.Fatal("invalid tx changed occupancy")}
}
func TestMempoolConcurrentSameNonceHasSingleWinner(t *testing.T){
 pool,err:=New(64,nil);if err!=nil{t.Fatal(err)}
 _,sender,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)};recipient,_,err:=ed25519.GenerateKey(rand.Reader);if err!=nil{t.Fatal(err)}
 txs:=make([]core.Transaction,16)
 for i:=range txs{txs[i]=makeTx(t,sender,recipient,1,uint64(i+1))}
 var accepted atomic.Int32;var wg sync.WaitGroup
 for _,tx:=range txs{wg.Add(1);go func(tx core.Transaction){defer wg.Done();if pool.Add(tx)==nil{accepted.Add(1)}}(tx)}
 wg.Wait();if accepted.Load()!=1||pool.Len()!=1{t.Fatalf("accepted=%d pool=%d",accepted.Load(),pool.Len())}
}
