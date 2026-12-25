package core

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math"
	"sort"
)

var ErrInvalidGenesisConfig = errors.New("invalid genesis configuration")

// CalculateGenesisHash returns a canonical, domain-separated commitment to a
// chain identifier and its initial Ed25519 account allocations.
func CalculateGenesisHash(chainID string, allocations map[string]uint64) (string, error) {
	if chainID == "" || uint64(len(chainID)) > math.MaxUint32 || uint64(len(allocations)) > math.MaxUint32 {
		return "", ErrInvalidGenesisConfig
	}
	type allocation struct {
		address []byte
		balance uint64
	}
	items := make([]allocation, 0, len(allocations))
	for address, balance := range allocations {
		raw, err := hex.DecodeString(address)
		if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != address {
			return "", ErrInvalidGenesisConfig
		}
		items = append(items, allocation{address: raw, balance: balance})
	}
	sort.Slice(items, func(i, j int) bool { return string(items[i].address) < string(items[j].address) })
	data := []byte("GENESIS-GENESIS-CONFIG-v1")
	var size [4]byte
	binary.BigEndian.PutUint32(size[:], uint32(len(chainID)))
	data = append(data, size[:]...)
	data = append(data, []byte(chainID)...)
	binary.BigEndian.PutUint32(size[:], uint32(len(items)))
	data = append(data, size[:]...)
	var amount [8]byte
	for _, item := range items {
		data = append(data, item.address...)
		binary.BigEndian.PutUint64(amount[:], item.balance)
		data = append(data, amount[:]...)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
