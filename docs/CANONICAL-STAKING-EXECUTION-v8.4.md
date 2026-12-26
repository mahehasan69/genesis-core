# Genesis 8.4 — Canonical Staking Transactions

Genesis now executes staking actions as part of canonical block validation and
state transition, rather than applying them only to the application-side
economic store.

## Signed transaction actions

Economic transaction version 2 supports:

- `BOND`: debit the delegator's liquid balance and add stake to a validator.
- `UNBOND`: move delegated stake into a time-locked unbonding entry.
- `WITHDRAW`: release a matured unbonding entry back to the delegator's
  liquid balance.

The action, chain ID, nonce, validator key, amount, fee cap, and tip are
covered by the Ed25519 signature. These actions are fee-quoted and admitted
through the mempool. Bond admission reserves the bond amount and fee.

## Canonical block transition

- The block header commits the post-block economic state root.
- Candidate production computes the root from the current state and signed
  staking transactions.
- Every receiving ledger independently re-executes the actions and checks the
  committed root before publishing any account, receipt, or block changes.
- Bond debits, matured withdrawals, transaction fees, and producer tips are
  reflected in liquid balances.
- Receipts identify staking actions and their fees; staking amounts are not
  misreported as ordinary recipient transfers.
- Supply accounting includes liquid, bonded, unbonding, community-pool,
  minted, and burned compartments.
- JSON and bbolt ledgers reconstruct canonical staking state by replaying
  validated block history after restart.
- JSON and bbolt ledgers persist and verify the economic policy bound to the
  genesis fingerprint, including its unbonding delay. The node runtime opens
  bbolt with that exact policy.

## CLI

The encrypted-wallet CLI supports:

```sh
genesis bond --validator <public-key-hex> --amount 100
genesis unbond --validator <public-key-hex> --amount 40
genesis withdraw --validator <public-key-hex> --amount 40
```

Each command reads the node chain ID and account nonce, requests a fee quote,
checks the required liquid balance, signs the action, and submits it to the
node transaction endpoint. Set `GENESIS_WALLET_PASSWORD` before running it.

## Explicit remaining limitations

- Block reward issuance and validator reward distribution are not yet part of
  canonical execution. Configurations enabling block rewards are rejected
  rather than silently running with incorrect supply accounting.
- Governance proposals and votes remain in the application-side durable
  governance store. They are not yet atomic with canonical account/staking
  execution and are not activated by consensus.
- Slashing evidence is not yet executed by canonical block transitions.
- Staking changes do not automatically rewrite the active consensus validator
  set; validator activation still requires the separate certificate-backed
  validator-transition protocol and application-controlled handoff.
- The current node's manual `produce` endpoint is development-only. This work
  does not make the network production-ready or establish BFT safety under
  hostile network conditions.

Genesis remains experimental. Do not use real funds.
