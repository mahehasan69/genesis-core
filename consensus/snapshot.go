package consensus

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const roundSnapshotVersion = 1
var ErrInvalidSnapshot = errors.New("invalid consensus snapshot")

type RoundSnapshot struct {
	Version int
	ChainID string
	Height uint64
	Round uint64
	ValidatorSet string
	LockedHash string
	LockedRound uint64
	CommittedHash string
}
type snapshotEnvelope struct { Payload json.RawMessage; SHA256 string }

func (e *RoundEngine) Snapshot() RoundSnapshot {
	return RoundSnapshot{roundSnapshotVersion,e.chainID,e.height,e.round,e.set.Fingerprint(),e.lockedHash,e.lockedRound,e.committedHash}
}

// SaveSnapshot atomically writes a checksummed checkpoint. It is explicit
// checkpointing, not an automatic consensus write-ahead log.
func (e *RoundEngine) SaveSnapshot(path string) error {
	if path=="" { return ErrInvalidSnapshot }
	payload,err:=json.Marshal(e.Snapshot());if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	envelope,err:=json.Marshal(snapshotEnvelope{payload,hex.EncodeToString(sum[:])});if err!=nil{return err}
	dirPath:=filepath.Dir(path)
	if err=os.MkdirAll(dirPath,0700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dirPath,".genesis-consensus-*");if err!=nil{return err}
	tmpName:=tmp.Name();defer os.Remove(tmpName)
	if err=tmp.Chmod(0600);err!=nil{tmp.Close();return err}
	if _,err=tmp.Write(envelope);err!=nil{tmp.Close();return err}
	if err=tmp.Sync();err!=nil{tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	if err=os.Rename(tmpName,path);err!=nil{return err}
	dir,err:=os.Open(dirPath);if err!=nil{return err};defer dir.Close()
	return dir.Sync()
}

// LoadRoundEngine validates the checkpoint and validator-set identity before
// restoring the durable safety boundary.
func LoadRoundEngine(path string,set *ValidatorSet)(*RoundEngine,error){
	if path==""||set==nil||set.Len()==0{return nil,ErrInvalidSnapshot}
	data,err:=os.ReadFile(path);if err!=nil{return nil,err}
	dec:=json.NewDecoder(bytes.NewReader(data));dec.DisallowUnknownFields()
	var env snapshotEnvelope
	if err=dec.Decode(&env);err!=nil{return nil,fmt.Errorf("%w: %v",ErrInvalidSnapshot,err)}
	if err=dec.Decode(new(any));err!=io.EOF{return nil,ErrInvalidSnapshot}
	sum:=sha256.Sum256(env.Payload)
	if env.SHA256!=hex.EncodeToString(sum[:]){return nil,ErrInvalidSnapshot}
	pd:=json.NewDecoder(bytes.NewReader(env.Payload));pd.DisallowUnknownFields()
	var snap RoundSnapshot
	if err=pd.Decode(&snap);err!=nil{return nil,fmt.Errorf("%w: %v",ErrInvalidSnapshot,err)}
	if snap.Version!=roundSnapshotVersion||snap.ChainID==""||snap.Height==0||snap.ValidatorSet!=set.Fingerprint()||snap.LockedRound>snap.Round {
		return nil,ErrInvalidSnapshot
	}
	if snap.LockedHash=="" && snap.LockedRound!=0{return nil,ErrInvalidSnapshot}
	if snap.CommittedHash!="" && snap.CommittedHash!=snap.LockedHash{return nil,ErrInvalidSnapshot}
	engine,err:=NewRoundEngine(snap.ChainID,snap.Height,set);if err!=nil{return nil,err}
	engine.round=snap.Round;engine.lockedHash=snap.LockedHash;engine.lockedRound=snap.LockedRound;engine.committedHash=snap.CommittedHash
	return engine,nil
}
