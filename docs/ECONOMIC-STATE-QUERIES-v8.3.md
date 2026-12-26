# Genesis 8.3 — Durable Economic State Queries

The economic sidecar now exposes read-only summaries derived from one locked,
validated snapshot:

- `Store.Summary()` reports the staking height, deterministic economic
  root, total bonded stake, total unbonding stake, community pool, minted and
  burned supply, and current eligible validator count.
- `Store.ValidatorSet()` derives the eligible validator set using the
  same immutable policy bound to the store.
- `Store.CheckSupply(initialSupply, liquidBalances)` reconciles liquid
  account balances with bonded stake, unbonding stake, community pool, burned
  supply, and the configured maximum supply.
- `Store.Policy()` returns the network policy bound when the store was
  opened.
- `ValidateValidatorKey` provides strict Ed25519 public-key length
  validation for callers.

Tests cover a bonded validator, summary and validator-set derivation, supply
reconciliation, restart consistency, failed-block non-publication, and supply
mismatch rejection.

## Important limitation

These APIs read the durable economic sidecar. They do **not** make the sidecar
and canonical account ledger one atomic database transaction. The caller still
has to reconcile returned liquid-balance changes with canonical account
balances. Genesis remains experimental and is not ready for public funds.
