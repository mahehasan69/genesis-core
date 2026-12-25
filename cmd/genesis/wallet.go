package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const walletKDFIterations = 600000

var ErrWalletFormat = errors.New("invalid encrypted Genesis wallet")

type encryptedWallet struct {
	Version int `json:"version"`
	KDF string `json:"kdf"`
	Iterations int `json:"iterations"`
	PublicKey string `json:"public_key"`
	Salt string `json:"salt"`
	Nonce string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func pbkdf2SHA256(password string, salt []byte, iterations, keyLength int) []byte {
	hLen := sha256.Size
	blocks := (keyLength + hLen - 1) / hLen
	derived := make([]byte, 0, blocks*hLen)
	for block := 1; block <= blocks; block++ {
		mac := hmac.New(sha256.New, []byte(password))
		_, _ = mac.Write(salt)
		var index [4]byte
		binary.BigEndian.PutUint32(index[:], uint32(block))
		_, _ = mac.Write(index[:])
		u := mac.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			mac = hmac.New(sha256.New, []byte(password))
			_, _ = mac.Write(u)
			u = mac.Sum(nil)
			for j := range t { t[j] ^= u[j] }
		}
		derived = append(derived, t...)
	}
	return derived[:keyLength]
}

func encryptWallet(privateKey ed25519.PrivateKey, password string) ([]byte, string, error) {
	if len(privateKey) != ed25519.PrivateKeySize || len(password) < 12 { return nil, "", errors.New("wallet password must contain at least 12 characters") }
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil { return nil, "", err }
	key := pbkdf2SHA256(password, salt, walletKDFIterations, 32)
	defer wipeBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil { return nil, "", err }
	aead, err := cipher.NewGCM(block)
	if err != nil { return nil, "", err }
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil { return nil, "", err }
	publicKey := privateKey.Public().(ed25519.PublicKey)
	publicHex := hex.EncodeToString(publicKey)
	aad := []byte("GENESIS-WALLET-v1:" + publicHex)
	ciphertext := aead.Seal(nil, nonce, privateKey, aad)
	wallet := encryptedWallet{Version:1,KDF:"PBKDF2-HMAC-SHA256",Iterations:walletKDFIterations,PublicKey:publicHex,Salt:hex.EncodeToString(salt),Nonce:hex.EncodeToString(nonce),Ciphertext:hex.EncodeToString(ciphertext)}
	data, err := json.MarshalIndent(wallet,"","  ")
	return data, publicHex, err
}

func decryptWallet(data []byte, password string) (ed25519.PrivateKey, error) {
	if len(password) < 12 || len(data)==0 || len(data)>64<<10 { return nil, ErrWalletFormat }
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var wallet encryptedWallet
	if err := dec.Decode(&wallet); err != nil { return nil, ErrWalletFormat }
	if err := dec.Decode(new(any)); err != io.EOF { return nil, ErrWalletFormat }
	if wallet.Version != 1 || wallet.KDF != "PBKDF2-HMAC-SHA256" || wallet.Iterations < 100000 || wallet.Iterations > 2000000 { return nil, ErrWalletFormat }
	publicKey, err := hex.DecodeString(wallet.PublicKey)
	if err != nil || len(publicKey) != ed25519.PublicKeySize || hex.EncodeToString(publicKey) != wallet.PublicKey { return nil, ErrWalletFormat }
	salt, err := hex.DecodeString(wallet.Salt)
	if err != nil || len(salt) != 16 { return nil, ErrWalletFormat }
	nonce, err := hex.DecodeString(wallet.Nonce)
	if err != nil || len(nonce) != 12 { return nil, ErrWalletFormat }
	ciphertext, err := hex.DecodeString(wallet.Ciphertext)
	if err != nil || len(ciphertext) != ed25519.PrivateKeySize+16 { return nil, ErrWalletFormat }
	key := pbkdf2SHA256(password,salt,wallet.Iterations,32)
	defer wipeBytes(key)
	block, err := aes.NewCipher(key)
	if err != nil { return nil, ErrWalletFormat }
	aead, err := cipher.NewGCM(block)
	if err != nil { return nil, ErrWalletFormat }
	privateKey, err := aead.Open(nil,nonce,ciphertext,[]byte("GENESIS-WALLET-v1:"+wallet.PublicKey))
	if err != nil || len(privateKey)!=ed25519.PrivateKeySize { return nil, errors.New("wallet password is incorrect or wallet data was modified") }
	derivedPublic := ed25519.PrivateKey(privateKey).Public().(ed25519.PublicKey)
	if !hmac.Equal(derivedPublic,publicKey) { return nil, ErrWalletFormat }
	return ed25519.PrivateKey(privateKey),nil
}

func writeWalletFile(path string, data []byte) error {
	if path=="" { return ErrWalletFormat }
	if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{return err}
	file,err:=os.OpenFile(path,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
	if err!=nil{return err}
	ok:=false
	defer func(){if !ok{_ = os.Remove(path)}}()
	if _,err=file.Write(data);err!=nil{_ = file.Close();return err}
	if err=file.Sync();err!=nil{_ = file.Close();return err}
	if err=file.Close();err!=nil{return err}
	// Directory sync is best-effort because some operating systems do not
	// permit opening or syncing directory handles.
	if directory,openErr:=os.Open(filepath.Dir(path));openErr==nil {
		_ = directory.Sync()
		_ = directory.Close()
	}
	ok=true
	return nil
}

func passwordFromEnv(name string) (string,error) {
	if name=="" { return "",fmt.Errorf("password environment variable name is required") }
	password:=os.Getenv(name)
	if len(password)<12 { return "",fmt.Errorf("%s must be set and contain at least 12 characters",name) }
	return password,nil
}

 
func wipeBytes(value []byte) {
	for i := range value { value[i] = 0 }
}
