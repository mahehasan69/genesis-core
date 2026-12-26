# Genesis 8.3 — Durable Economic State Queries

This milestone added read-only summary APIs to the durable application-side
economic store:

- `Store.Summary()` reports the sidecar's staking height, root, bonded and
  unbonding totals, community pool, minted/burned supply and eligible validator
  count.
- `Store.ValidatorSet()` derives eligible validators using the store policy.
- `Store.CheckSupply(initialSupply, liquidBalances)` checks supply
  compartments against the configured maximum.
- `Store.Policy()` returns the immutable policy bound to the store.

Genesis 8.4 subsequently moved staking execution into the canonical ledger.
The application-side store remains useful for governance state, but its
staking snapshot is no longer authoritative for canonical staking balances.
The node API reports canonical staking separately from application-side
governance state.

See [Canonical Staking Execution v8.4](CANONICAL-STAKING-EXECUTION-v8.4.md)
for the signed bond, unbond, and withdrawal transaction path.

