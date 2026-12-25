package main

import (
	"fmt"

	"github.com/mahehasan69/genesis-core/core"
)

func main() {
	ledger := core.NewLedger(nil)
	genesis := ledger.Blocks()[0]
	fmt.Println("Genesis Core experimental node")
	fmt.Printf("Height: %d\n", genesis.Height)
	fmt.Printf("Genesis hash: %s\n", genesis.Hash)
	fmt.Println("This prototype is local-only; networking and consensus are not implemented.")
}
