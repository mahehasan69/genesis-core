package economics

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var (
	ErrStoreCorrupt = errors.New("economic state store is corrupt")
	ErrStoreUnavailable = errors.New("economic state store unavailable; reopen after storage failure")
	ErrStoreVersion = errors.New("unsupported economic state store version")
	ErrStorePolicyMismatch = errors.New("economic state store policy does not match network genesis")
)

const economicStoreVersion = 2
const maxEconomicStoreBytes = 64 << 20

type persistedEconomicState struct {
	Version int `json:"version"`
	Staking State `json:"staking"`
	Governance GovernanceState `json:"governance"`
	Policy Policy `json:"policy"`
}

type economicStoreEnvelope struct {
	Payload json.RawMessage `json:"payload"`
	SHA256 string `json:"sha256"`
}

type Store struct {
	mu sync.Mutex
	path string
	staking State
	governance GovernanceState
	policy Policy
	poisoned bool
	persist func(string,persistedEconomicState)error
}

func persistEconomicState(path string,state persistedEconomicState)error{
	payload,err:=json.Marshal(state);if err!=nil{return err}
	sum:=sha256.Sum256(payload)
	envelope,err:=json.Marshal(economicStoreEnvelope{Payload:payload,SHA256:hex.EncodeToString(sum[:])});if err!=nil{return err}
	if len(envelope)>maxEconomicStoreBytes{return ErrStoreCorrupt}
	dir:=filepath.Dir(path)
	if err=os.MkdirAll(dir,0700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dir,".genesis-economic-*");if err!=nil{return err}
	name:=tmp.Name()
	defer os.Remove(name)
	if err=tmp.Chmod(0600);err!=nil{_ = tmp.Close();return err}
	if _,err=tmp.Write(envelope);err!=nil{_ = tmp.Close();return err}
	if err=tmp.Sync();err!=nil{_ = tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	if err=os.Rename(name,path);err!=nil{return err}
	directory,err:=os.Open(dir);if err!=nil{return err}
	defer directory.Close()
	return directory.Sync()
}

func readEconomicState(path string)(persistedEconomicState,error){
	info,err:=os.Stat(path);if err!=nil{return persistedEconomicState{},err};if info.Size()<0||info.Size()>maxEconomicStoreBytes{return persistedEconomicState{},ErrStoreCorrupt}
	data,err:=os.ReadFile(path);if err!=nil{return persistedEconomicState{},err}
	var envelope economicStoreEnvelope
	decoder:=json.NewDecoder(bytes.NewReader(data));decoder.DisallowUnknownFields()
	if err=decoder.Decode(&envelope);err!=nil{return persistedEconomicState{},ErrStoreCorrupt}
	if err=decoder.Decode(&struct{}{});err!=io.EOF{return persistedEconomicState{},ErrStoreCorrupt}
	sum:=sha256.Sum256(envelope.Payload)
	if envelope.SHA256!=hex.EncodeToString(sum[:]){return persistedEconomicState{},ErrStoreCorrupt}
	var state persistedEconomicState
	payloadDecoder:=json.NewDecoder(bytes.NewReader(envelope.Payload));payloadDecoder.DisallowUnknownFields()
	if err=payloadDecoder.Decode(&state);err!=nil{return persistedEconomicState{},ErrStoreCorrupt}
	if err=payloadDecoder.Decode(&struct{}{});err!=io.EOF{return persistedEconomicState{},ErrStoreCorrupt}
	if state.Version!=economicStoreVersion{return persistedEconomicState{},ErrStoreVersion}
	if err=state.Staking.ValidateWithPolicy(state.Policy);err!=nil{return persistedEconomicState{},ErrStoreCorrupt}
	if err=state.Governance.ValidateWithPolicy(state.Policy);err!=nil{return persistedEconomicState{},ErrStoreCorrupt}
	return state,nil
}

// OpenStore opens a single-process, checksummed economic-state store. All
// staking and governance changes are committed together before publication.
func OpenStore(path string)(*Store,error){
	return OpenStoreWithPolicy(path,NoIssuancePolicy())
}

// OpenStoreWithPolicy binds the sidecar store to the immutable genesis
// economics policy and rejects reuse under a different tokenomics configuration.
func OpenStoreWithPolicy(path string,policy Policy)(*Store,error){
	if path==""||policy.Validate(0)!=nil{return nil,ErrStoreCorrupt}
	state:=persistedEconomicState{Version:economicStoreVersion,Staking:NewState(),Governance:NewGovernanceState(),Policy:policy}
	if _,err:=os.Stat(path);err==nil{
		loaded,readErr:=readEconomicState(path);if readErr!=nil{return nil,readErr}
		if loaded.Policy!=policy{return nil,ErrStorePolicyMismatch}
		state=loaded
	}else if !os.IsNotExist(err){return nil,err}
	store:=&Store{path:path,staking:state.Staking,governance:state.Governance,policy:policy,persist:persistEconomicState}
	if _,err:=os.Stat(path);os.IsNotExist(err){
		if err=store.persist(path,state);err!=nil{return nil,err}
	}
	return store,nil
}

func (s *Store) Snapshot()(State,GovernanceState,error){
	if s==nil{return State{},GovernanceState{},ErrStoreUnavailable}
	s.mu.Lock();defer s.mu.Unlock()
	if s.poisoned{return State{},GovernanceState{},ErrStoreUnavailable}
	return s.staking.clone(),s.governance.clone(),nil
}

// Apply runs a candidate transition on private copies. No in-memory state is
// published unless validation and durable persistence both succeed.
func (s *Store) Apply(transition func(State,GovernanceState)(State,GovernanceState,error))error{
	if s==nil||transition==nil{return ErrStoreUnavailable}
	s.mu.Lock();defer s.mu.Unlock()
	if s.poisoned{return ErrStoreUnavailable}
	nextStaking,nextGovernance,err:=transition(s.staking.clone(),s.governance.clone())
	if err!=nil{return err}
	if err=nextStaking.ValidateWithPolicy(s.policy);err!=nil{return err}
	if err=nextGovernance.ValidateWithPolicy(s.policy);err!=nil{return err}
	candidate:=persistedEconomicState{Version:economicStoreVersion,Staking:nextStaking,Governance:nextGovernance,Policy:s.policy}
	if err=s.persist(s.path,candidate);err!=nil{s.poisoned=true;return err}
	s.staking=nextStaking.clone()
	s.governance=nextGovernance.clone()
	return nil
}
