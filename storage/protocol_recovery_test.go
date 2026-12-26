package storage
import("encoding/json";"errors";"os";"path/filepath";"testing";"github.com/mahehasan69/genesis-core/core")
func TestCrashRecoveryRejectsTruncatedFinalBlockRecord(t *testing.T){
 path:=filepath.Join(t.TempDir(),"blocks.jsonl");genesis:=core.NewBlock(0,"",nil)
 data,err:=json.Marshal(genesis);if err!=nil{t.Fatal(err)};data=append(data,'\n');data=append(data,[]byte("{\"height\":1,\"previous_hash\":")...)
 if err:=os.WriteFile(path,data,0600);err!=nil{t.Fatal(err)}
 if _,err:=Open(path);!errors.Is(err,ErrCorruptRecord){t.Fatalf("truncated tail error %v",err)}
}
func TestForkAnalysisRetainsBothCompetingTips(t *testing.T){
 local,remote:=forkHistories();report,err:=AnalyzeFork(local,remote);if err!=nil{t.Fatal(err)}
 if !report.HasFork||report.CommonAncestorHeight!=1||report.DivergenceHeight!=2{t.Fatalf("fork report %+v",report)}
 if report.LocalTipHash!=local[len(local)-1].Hash||report.RemoteTipHash!=remote[len(remote)-1].Hash{t.Fatalf("competing tips lost: %+v",report)}
}
