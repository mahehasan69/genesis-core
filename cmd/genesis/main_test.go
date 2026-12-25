package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestPBKDF2SHA256KnownVector(t *testing.T) {
	got:=hex.EncodeToString(pbkdf2SHA256("password",[]byte("salt"),1,32))
	want:="120fb6cffcf8b32c43e7225256c4f837a86548c92ccc35480805987cb70be17b"
	if got!=want { t.Fatalf("PBKDF2 mismatch: %s",got) }
}

func TestEncryptedWalletRoundTripAndWrongPassword(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	data,address,err:=encryptWallet(privateKey,"correct horse battery staple")
	if err!=nil { t.Fatal(err) }
	if len(address)!=64 { t.Fatalf("unexpected wallet address: %s",address) }
	decrypted,err:=decryptWallet(data,"correct horse battery staple")
	if err!=nil { t.Fatal(err) }
	if !bytes.Equal(decrypted,privateKey) { t.Fatal("decrypted wallet key differs from original") }
	if _,err:=decryptWallet(data,"incorrect password");err==nil { t.Fatal("wrong wallet password was accepted") }
}

func TestEncryptedWalletRejectsTamperingAndMalformedFormat(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	data,_,err:=encryptWallet(privateKey,"correct horse battery staple")
	if err!=nil { t.Fatal(err) }
	var wallet encryptedWallet
	if err:=json.Unmarshal(data,&wallet);err!=nil { t.Fatal(err) }
	wallet.Ciphertext="0"+wallet.Ciphertext[1:]
	tampered,err:=json.Marshal(wallet)
	if err!=nil { t.Fatal(err) }
	if _,err:=decryptWallet(tampered,"correct horse battery staple");err==nil { t.Fatal("tampered wallet was accepted") }
	if _,err:=decryptWallet([]byte(`{"version":99}`),"correct horse battery staple");err==nil { t.Fatal("unsupported wallet format was accepted") }
}

func TestWalletFileUsesPrivatePermissionsAndRefusesOverwrite(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"wallet","wallet.json")
	if err:=writeWalletFile(path,[]byte("encrypted"));err!=nil { t.Fatal(err) }
	info,err:=os.Stat(path)
	if err!=nil { t.Fatal(err) }
	if info.Mode().Perm()!=0600 { t.Fatalf("wallet file mode is %o, want 600",info.Mode().Perm()) }
	if err:=writeWalletFile(path,[]byte("replacement"));err==nil { t.Fatal("wallet file overwrite was allowed") }
	data,err:=os.ReadFile(path)
	if err!=nil { t.Fatal(err) }
	if string(data)!="encrypted" { t.Fatal("existing wallet was modified") }
}

func TestWalletRequiresStrongPasswordLength(t *testing.T) {
	_,privateKey,err:=ed25519.GenerateKey(rand.Reader)
	if err!=nil { t.Fatal(err) }
	if _,_,err:=encryptWallet(privateKey,"short");err==nil { t.Fatal("short wallet password was accepted") }
}
