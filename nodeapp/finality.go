package nodeapp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/mahehasan69/genesis-core/consensus"
)

type certificateEnvelope struct { Payload json.RawMessage; SHA256 string }

func certificatePath(dir string,height uint64) string {
	return filepath.Join(dir,strconv.FormatUint(height,10)+".json")
}

func persistCommitCertificate(dir string,certificate consensus.CommitCertificate) error {
	if dir=="" {return errors.New("finality archive directory is required")}
	payload,err:=json.Marshal(certificate);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	data,err:=json.Marshal(certificateEnvelope{Payload:payload,SHA256:hex.EncodeToString(sum[:])});if err!=nil{return err}
	if err=os.MkdirAll(dir,0700);err!=nil{return err}
	path:=certificatePath(dir,certificate.Height)
	if existing,readErr:=loadCommitCertificate(dir,certificate.Height);readErr==nil {
		if existing.ChainID!=certificate.ChainID||existing.BlockHash!=certificate.BlockHash||existing.ValidatorSetFingerprint!=certificate.ValidatorSetFingerprint {
			return consensus.ErrCommitMismatch
		}
		return nil
	} else if !errors.Is(readErr,os.ErrNotExist) { return readErr }
	tmp,err:=os.CreateTemp(dir,".genesis-finality-*");if err!=nil{return err}
	name:=tmp.Name();defer os.Remove(name)
	if err=tmp.Chmod(0600);err!=nil{_ = tmp.Close();return err}
	if _,err=tmp.Write(data);err!=nil{_ = tmp.Close();return err}
	if err=tmp.Sync();err!=nil{_ = tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	if err=os.Rename(name,path);err!=nil{return err}
	d,err:=os.Open(dir);if err!=nil{return err};defer d.Close();return d.Sync()
}

func loadCommitCertificate(dir string,height uint64)(consensus.CommitCertificate,error){
	data,err:=os.ReadFile(certificatePath(dir,height));if err!=nil{return consensus.CommitCertificate{},err}
	dec:=json.NewDecoder(bytes.NewReader(data));dec.DisallowUnknownFields()
	var envelope certificateEnvelope
	if err=dec.Decode(&envelope);err!=nil{return consensus.CommitCertificate{},err}
	if err=dec.Decode(new(any));err!=io.EOF{return consensus.CommitCertificate{},errors.New("invalid finality archive envelope")}
	sum:=sha256.Sum256(envelope.Payload)
	if envelope.SHA256!=hex.EncodeToString(sum[:]){return consensus.CommitCertificate{},errors.New("finality archive checksum mismatch")}
	pd:=json.NewDecoder(bytes.NewReader(envelope.Payload));pd.DisallowUnknownFields()
	var certificate consensus.CommitCertificate
	if err=pd.Decode(&certificate);err!=nil{return consensus.CommitCertificate{},err}
	if err=pd.Decode(new(any));err!=io.EOF{return consensus.CommitCertificate{},errors.New("invalid finality certificate payload")}
	return certificate,nil
}
