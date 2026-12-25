package mempool

import "github.com/mahehasan69/genesis-core/core"

// RequireFeePolicy adapts deterministic core fee rules to the transaction-pool
// admission callback. It validates fee caps and tips without charging balances.
func RequireFeePolicy(policy core.FeePolicy) Policy {
	return func(tx core.Transaction) error { return policy.Validate(tx) }
}
