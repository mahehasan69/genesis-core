package mempool

import (
	"errors"
	"sync"

	"github.com/mahehasan69/genesis-core/core"
)

var (
	ErrFull = errors.New("transaction pool is full")
	ErrDuplicate = errors.New("transaction already exists")
	ErrNonceConflict = errors.New("sender nonce already exists in pool")
	ErrRejected = errors.New("transaction rejected by pool policy")
)

type Policy func(core.Transaction) error

type Pool struct {
	mu sync.RWMutex
	max int
	transactions map[string]core.Transaction
	senderNonces map[string]string
	order []string
	policy Policy
}

func New(max int, policy Policy) (*Pool,error) {
	if max<=0 { return nil,errors.New("pool capacity must be positive") }
	return &Pool{max:max,transactions:make(map[string]core.Transaction),senderNonces:make(map[string]string),order:make([]string,0,max),policy:policy},nil
}

func cloneTransaction(tx core.Transaction) core.Transaction {
	tx.Sender=append([]byte(nil),tx.Sender...)
	tx.Recipient=append([]byte(nil),tx.Recipient...)
	tx.Signature=append([]byte(nil),tx.Signature...)
	return tx
}

func nonceKey(tx core.Transaction) string {
	return core.AccountID(tx.Sender)+":"+formatNonce(tx.Nonce)
}

func formatNonce(n uint64) string {
	const digits="0123456789"
	if n==0{return "0"}
	var b [20]byte
	i:=len(b)
	for n>0{i--;b[i]=digits[n%10];n/=10}
	return string(b[i:])
}

func (p *Pool) Add(tx core.Transaction) error {
	if err:=tx.Verify();err!=nil{return err}
	if p.policy!=nil { if err:=p.policy(tx);err!=nil{return errors.Join(ErrRejected,err)} }
	id:=tx.ID()
	key:=nonceKey(tx)
	p.mu.Lock()
	defer p.mu.Unlock()
	if _,ok:=p.transactions[id];ok{return ErrDuplicate}
	if _,ok:=p.senderNonces[key];ok{return ErrNonceConflict}
	if len(p.transactions)>=p.max{return ErrFull}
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

func (p *Pool) RemoveIncluded(block core.Block) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _,tx:=range block.Transactions {
		id:=tx.ID()
		if stored,ok:=p.transactions[id];ok {
			delete(p.transactions,id)
			delete(p.senderNonces,nonceKey(stored))
		}
	}
	kept:=p.order[:0]
	for _,id:=range p.order { if _,ok:=p.transactions[id];ok{kept=append(kept,id)} }
	p.order=kept
}

func (p *Pool) Len() int { p.mu.RLock();defer p.mu.RUnlock();return len(p.transactions) }
