# Genesis 8.5 — Canonical Validator Rewards and Issuance

Block rewards are now part of the same deterministic economic transition used
by canonical block execution.

## Reward calculation

- The network fixes `BlockReward`, `MaxSupply`, `CommunityTaxPPM`, and
  `MaxCommissionPPM` in the genesis economic policy.
- The post-staking validator set is derived deterministically from bonded stake,
  self-bond eligibility, validator power caps, and the configured validator
  limit.
- Reward shares are built from that selected set. A block with rewards enabled
  but no eligible validator is rejected.
- Validators can set a self-authorized commission, bounded by the genesis\n  `MaxCommissionPPM` policy. A commission update requires an eligible\n  self-bond and is committed as a signed economic transaction.\n- The community tax is credited to the community pool.
- The remaining reward is split by validator power. Validator commission is
  credited to the validator account; the delegator pool is allocated
  proportionally across active delegations.
- Integer rounding remainders are assigned to the community pool.
- Maximum supply is checked before the reward transition is accepted.

## Canonical execution

- Candidate production and ledger validation call the same economic transition
  function. They calculate both the post-block economic root and the liquid
  balance changes.
- Bond debits, withdrawal credits, and reward credits are reconciled with
  account balances in the same canonical block application.
- The post-block economic root commits minted supply, community pool, staking
  positions, and unbonding state. The policy is fixed by the genesis
  fingerprint.
- JSON and bbolt recovery replay the block history under the persisted,
  genesis-bound economic policy.
- Supply summaries enforce:

  `initial supply + minted supply = liquid + bonded + unbonding + community pool + burned`

- Execution summaries report the block's minted reward amount.

## Tests

The test suite covers reward distribution to an eligible validator, community
tax accounting, fee burns, liquid balance reconciliation, economic root
commitments, maximum-supply rejection, and persistent policy recovery.

## Remaining limitations

- Slashing evidence is not yet executed by canonical block transitions.
- Governance proposals and votes remain in the application-side durable
  governance store; they are not yet atomic with canonical account/staking
  execution or activated by consensus.
- Staking changes do not automatically rewrite the active consensus validator
  set; validator activation still requires the separate certificate-backed
  transition protocol and application-controlled handoff.
- The development block-production endpoint is not a substitute for production
  BFT finality. This milestone does not establish safety under hostile network
  conditions.

The encrypted-wallet CLI supports `genesis commission --validator <self-public-key> --commission-ppm <0..1000000>`; zero resets commission to zero, while the node enforces its lower genesis-configured ceiling.\n\nGenesis remains experimental. Do not use real funds.
