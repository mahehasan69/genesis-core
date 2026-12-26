package core

import (
	"strings"
	"testing"
	"path/filepath"

	"github.com/mahehasan69/genesis-core/economics"
)

func TestGenesisAndProducedBlocksCommitEconomicStateRoot(t *testing.T){
	ledger:=NewLedger(nil)
	stateRoot,err:=economics.NewState().Root();if err!=nil{t.Fatal(err)}
	expectedBlockState:=economics.NewState();expectedBlockState.Height=1
	blockStateRoot,err:=expectedBlockState.Root();if err!=nil{t.Fatal(err)}
	genesis,err:=ledger.BlockByHeight(0);if err!=nil{t.Fatal(err)}
	if genesis.Header().EconomicStateRoot!=stateRoot{t.Fatal("genesis block does not commit empty economic state")}
	block,err:=(BlockProducer{Ledger:ledger}).Produce(nil,1);if err!=nil{t.Fatal(err)}
	if block.EconomicStateRoot!=blockStateRoot||block.Header().EconomicStateRoot!=blockStateRoot{t.Fatal("producer did not carry post-block economic state root")}
	if !block.VerifyHash(){t.Fatal("economic state root is not covered by block hash")}
}

func TestLedgerRejectsUnappliedEconomicStateRootChange(t *testing.T){
	ledger:=NewLedger(nil)
	genesis:=ledger.Blocks()[0]
	block:=NewBlock(1,genesis.Hash,nil)
	block.EconomicStateRoot=strings.Repeat("1",64)
	block.Hash=block.CalculateHash()
	if !block.VerifyHash(){t.Fatal("well-formed alternate economic root should be hash-verifiable")}
	if err:=ledger.ApplyBlock(block);err!=ErrInvalidBlock{t.Fatalf("ledger accepted unexecuted economic state root: %v",err)}
	if ledger.Height()!=0{t.Fatal("rejected economic root changed canonical height")}
}

func TestBlockHeaderRejectsMalformedEconomicStateRoot(t *testing.T){
	block:=NewBlock(1,"parent",nil)
	block.Hash=block.CalculateHash()
	header:=block.Header()
	header.EconomicStateRoot="bad"
	header.Hash=header.CalculateHash()
	if header.VerifyHash(){t.Fatal("header accepted malformed economic state root")}
}


func TestAllLedgerBackendsExposeSameEconomicStateRoot(t *testing.T){
	memory:=NewLedger(nil)
	expected:=memory.EconomicStateRoot()
	persistent,err:=OpenPersistentLedger(filepath.Join(t.TempDir(),"ledger.json"),nil);if err!=nil{t.Fatal(err)}
	if persistent.EconomicStateRoot()!=expected{t.Fatal("JSON ledger economic root mismatch")}
	bolt,err:=OpenBoltLedger(filepath.Join(t.TempDir(),"ledger.db"),nil);if err!=nil{t.Fatal(err)}
	defer bolt.Close()
	if bolt.EconomicStateRoot()!=expected{t.Fatal("bbolt ledger economic root mismatch")}
}
