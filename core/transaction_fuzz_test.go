package core
import("encoding/json";"testing")
func FuzzTransactionDecodeAndVerify(f *testing.F) {
 f.Add([]byte("{}"));f.Add([]byte("{\"sender\":null,\"recipient\":null,\"signature\":null}"));f.Add([]byte("not-json"))
 f.Fuzz(func(t *testing.T,raw []byte){var tx Transaction;if err:=json.Unmarshal(raw,&tx);err!=nil{return};_ = tx.Verify()})
}
