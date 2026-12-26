package mempool

import (
	"encoding/json"
	"sort"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/mahehasan69/genesis-core/core"
)

var (
	ErrFull = errors.New("transaction pool is full")
	ErrDuplicate = errors.New("transaction already exists")
	ErrNonceConflict = errors.New("sender nonce already exists in pool")
	ErrRejected = errors.New("transaction rejected by pool policy")
	ErrResourceLimit = errors.New("transaction pool resource limit exceeded")
)

type Policy func(core.Transaction) error

type Pool struct {
	mu sync.RWMutex
	max int
	transactions map[string]core.Transaction
	senderNonces map[string]string
	order []string
	policy Policy
	path string
}

func New(max int, policy Policy) (*Pool,error) {
	if max<=0 { return nil,errors.New("pool capacity must be positive") }
	return newPool(max,policy,""),nil
}

// Open loads a durable transaction pool. Invalid or conflicting persisted entries fail closed.
func Open(path string,max int,policy Policy) (*Pool,error) {
	if path=="" || max<=0 { return nil,errors.New("pool path and positive capacity are required") }
	p:=newPool(max,policy,path)
	data,err:=os.ReadFile(path)
	if errors.Is(err,os.ErrNotExist) { return p,nil }
	if err!=nil{return nil,err}
	var txs []core.Transaction
	if err=json.Unmarshal(data,&txs);err!=nil{return nil,err}
	if len(txs)>max{return nil,ErrFull}
	for _,tx:=range txs {
		if err:=tx.Verify();err!=nil{return nil,err}
		if policy!=nil {if err:=policy(tx);err!=nil{return nil,errors.Join(ErrRejected,err)}}
		id,key:=tx.ID(),nonceKey(tx)
		if _,ok:=p.transactions[id];ok{return nil,ErrDuplicate}
		if _,ok:=p.senderNonces[key];ok{return nil,ErrNonceConflict}
		p.transactions[id]=cloneTransaction(tx)
		p.senderNonces[key]=id
		p.order=append(p.order,id)
	}
	return p,nil
}

func newPool(max int,policy Policy,path string)*Pool{
	return &Pool{max:max,transactions:make(map[string]core.Transaction),senderNonces:make(map[string]string),order:make([]string,0,max),policy:policy,path:path}
}

func cloneTransaction(tx core.Transaction) core.Transaction {
	tx.Sender=append([]byte(nil),tx.Sender...)
	tx.Recipient=append([]byte(nil),tx.Recipient...)
	tx.Signature=append([]byte(nil),tx.Signature...)
	return tx
}

func nonceKey(tx core.Transaction) string { return core.AccountID(tx.Sender)+":"+formatNonce(tx.Nonce) }
func formatNonce(n uint64) string {
	const digits="0123456789"
	if n==0{return "0"}
	var b [20]byte
	i:=len(b)
	for n>0{i--;b[i]=digits[n%10];n/=10}
	return string(b[i:])
}

func writeAtomic(path string,txs []core.Transaction) error {
	data,err:=json.Marshal(txs);if err!=nil{return err}
	dir:=filepath.Dir(path)
	if err=os.MkdirAll(dir,0700);err!=nil{return err}
	tmp,err:=os.CreateTemp(dir,".genesis-mempool-*");if err!=nil{return err}
	tmpName:=tmp.Name()
	defer os.Remove(tmpName)
	if err=tmp.Chmod(0600);err!=nil{tmp.Close();return err}
	if _,err=tmp.Write(data);err!=nil{tmp.Close();return err}
	if err=tmp.Sync();err!=nil{tmp.Close();return err}
	if err=tmp.Close();err!=nil{return err}
	return os.Rename(tmpName,path)
}

func (p *Pool) snapshotWith(tx *core.Transaction,remove map[string]bool) []core.Transaction {
	out:=make([]core.Transaction,0,len(p.order)+1)
	for _,id:=range p.order {if !remove[id] {if stored,ok:=p.transactions[id];ok{out=append(out,cloneTransaction(stored))}}}
	if tx!=nil {out=append(out,cloneTransaction(*tx))}
	return out
}

func (p *Pool) Add(tx core.Transaction) error {
	if err:=tx.Verify();err!=nil{return err}
	if p.policy!=nil { if err:=p.policy(tx);err!=nil{return errors.Join(ErrRejected,err)} }
	id,key:=tx.ID(),nonceKey(tx)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _,ok:=p.transactions[id];ok{return ErrDuplicate}
	if _,ok:=p.senderNonces[key];ok{return ErrNonceConflict}
	if len(p.transactions)>=p.max{return ErrFull}
	if p.path!="" {if err:=writeAtomic(p.path,p.snapshotWith(&tx,nil));err!=nil{return err}}
	p.transactions[id]=cloneTransaction(tx)
	p.senderNonces[key]=id
	p.order=append(p.order,id)
	return nil
}

func (p *Pool) Pending(limit int) []core.Transaction {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if limit<=0||limit>len(p.order){limit=len(p.order)}
	out:=make([]core.Transaction,0,limit)
	for _,id:=range p.order[:limit] { if tx,ok:=p.transactions[id];ok{out=append(out,cloneTransaction(tx))} }
	return out
}

func (p *Pool) RemoveIncluded(block core.Block) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	remove:=make(map[string]bool)
	for _,tx:=range block.Transactions {if _,ok:=p.transactions[tx.ID()];ok{remove[tx.ID()]=true}}
	if len(remove)==0{return nil}
	remaining:=p.snapshotWith(nil,remove)
	if p.path!="" {if err:=writeAtomic(p.path,remaining);err!=nil{return err}}
	for id:=range remove {if stored,ok:=p.transactions[id];ok{delete(p.transactions,id);delete(p.senderNonces,nonceKey(stored))}}
	kept:=p.order[:0]
	for _,id:=range p.order {if _,ok:=p.transactions[id];ok{kept=append(kept,id)}}
	p.order=kept
	return nil
}

func (p *Pool) Len() int { p.mu.RLock();defer p.mu.RUnlock();return len(p.transactions) }


// SelectionLimits bounds a block candidate independently by count, execution
// units, and canonical JSON transaction bytes. Zero means unlimited.
type SelectionLimits struct {
	MaxTransactions int
	MaxResourceUnits uint64
	MaxBytes int
}

// SelectionResult is deterministic for the same pool contents, account
// snapshot, fee policy, and limits.
type SelectionResult struct {
	Transactions []core.Transaction
	TotalResourceUnits uint64
	EncodedBytes int
}

// SelectCandidates selects fee-prioritized transactions while preserving each
// sender's contiguous nonce sequence. It does not mutate or remove pool entries.
func (p *Pool) SelectCandidates(accountLookup func(string) core.Account, feePolicy core.FeePolicy, limits SelectionLimits) (SelectionResult, error) {
	if accountLookup == nil { return SelectionResult{}, errors.New("account lookup is required") }
	p.mu.RLock()
	candidates := make([]core.Transaction, 0, len(p.transactions))
	for _, id := range p.order { if tx, ok := p.transactions[id]; ok { candidates = append(candidates, cloneTransaction(tx)) } }
	p.mu.RUnlock()

	sort.Slice(candidates, func(i,j int) bool {
		if candidates[i].TipPerUnit != candidates[j].TipPerUnit { return candidates[i].TipPerUnit > candidates[j].TipPerUnit }
		return candidates[i].ID() < candidates[j].ID()
	})
	result := SelectionResult{Transactions: make([]core.Transaction,0)}
	accounts := make(map[string]core.Account)
	loaded := make(map[string]bool)
	blocked := make(map[string]bool)
	selected := make(map[string]bool)
	encodedSize := func(tx core.Transaction) (int,error) { b,e:=json.Marshal(tx); return len(b),e }
	for {
		progress := false
		for _, tx := range candidates {
			id := tx.ID()
			if selected[id] { continue }
			senderID := core.AccountID(tx.Sender)
			if blocked[senderID] { continue }
			if !loaded[senderID] { accounts[senderID]=accountLookup(senderID); loaded[senderID]=true }
			sender := accounts[senderID]
			if sender.Nonce == ^uint64(0) { blocked[senderID]=true; continue }
			if tx.Nonce != sender.Nonce+1 { continue }
			if err:=tx.Verify(); err!=nil { blocked[senderID]=true; continue }
			units:=core.EstimateResourceUnits(tx)
			quote,err:=feePolicy.Quote(tx,units); if err!=nil { blocked[senderID]=true; continue }
			size,err:=encodedSize(tx); if err!=nil { return SelectionResult{},err }
			if limits.MaxTransactions>0 && len(result.Transactions)>=limits.MaxTransactions { blocked[senderID]=true; continue }
			if limits.MaxResourceUnits>0 && (units>limits.MaxResourceUnits-result.TotalResourceUnits) { blocked[senderID]=true; continue }
			if limits.MaxBytes>0 && size>limits.MaxBytes-result.EncodedBytes { blocked[senderID]=true; continue }
			recipientID:=core.AccountID(tx.Recipient)
			if !loaded[recipientID] { accounts[recipientID]=accountLookup(recipientID); loaded[recipientID]=true }
			recipient:=accounts[recipientID]
			self:=tx.Action==core.ActionTransfer&&senderID==recipientID
			required:=quote.EstimatedFee
			if (tx.Action==core.ActionTransfer&&!self)||tx.Action==core.ActionBond||tx.Action==core.ActionSubmitProposal { if ^uint64(0)-required<tx.Amount{blocked[senderID]=true;continue};required+=tx.Amount }
			if sender.Balance<required || (tx.Action==core.ActionTransfer&&!self && ^uint64(0)-recipient.Balance<tx.Amount) { blocked[senderID]=true; continue }
			sender.Nonce=tx.Nonce
			sender.Balance-=required
			if tx.Action==core.ActionTransfer&&!self { recipient.Balance+=tx.Amount; accounts[recipientID]=recipient }
			accounts[senderID]=sender
			result.Transactions=append(result.Transactions,tx)
			result.TotalResourceUnits+=units
			result.EncodedBytes+=size
			selected[id]=true
			progress=true
		}
		if !progress { break }
	}
	return result,nil
}
