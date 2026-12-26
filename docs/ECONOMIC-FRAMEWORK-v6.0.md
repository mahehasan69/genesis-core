# Economic Framework — v6.0

## Implemented policy primitives

Genesis now has a parameterized economics package. It deliberately does not hard-code a public token ticker, initial supply, inflation schedule, reward rate, staking minimum, unbonding period, slash rate, or governance threshold. Those values are network configuration and must be finalized before a public genesis.

The package currently provides:
- policy validation, including maximum supply and safe no-issuance development defaults;
- deterministic stake-weighted validator selection with minimum self-bond, maximum validator count, power caps, and public-key tie-breaking;
- bond, unbond and matured-withdrawal state transitions;
- deterministic slashing across active and unbonding positions, with configurable burn/community split;
- block reward distribution by voting power, validator commission and delegator stake, with all integer rounding remainders assigned to the community pool;
- weighted governance tallying, quorum, passage thresholds, deposit and activation-window calculations;
- overflow-safe arithmetic and supply-invariant checks.

## Important integration boundary

This is the first economics engine batch, not a complete on-chain tokenomics implementation. The core transaction envelope has chain-bound, action-tagged economic transactions. Bond, unbond and matured withdrawal are now executed by canonical memory, JSON-persistent and bbolt ledgers. Each block commits the resulting staking-state root in its header; replay recomputes the same root. Governance, reward issuance and slashing are not yet canonical block transitions. The economics sidecar is retained for governance application state, not authoritative staking balances.

Remaining work in this package:
1. Add signed, chain-bound governance proposal, vote and activation transactions.
2. Integrate configured block rewards, commissions, delegator payouts and community tax into canonical block execution.
3. Add protocol-authorized slashing evidence, deterministic penalty application and replay verification.
4. Bind the full economics policy into the active chain genesis fingerprint and enforce it in every ledger backend.
5. Derive consensus validator membership and power from canonical bonded stake, with safe activation and recovery.
6. Reconcile the monetary invariant across liquid balances, bonded stake, unbonding stake, community pool, minted supply and burned supply for all canonical actions.
7. Integrate governance state and approved parameter changes with canonical blocks, timelocks and protocol upgrades.
8. Add multi-node network, sync, persistence and adversarial integration tests.

Until those steps are complete and verified, the economics package is experimental and not launch-ready.

The governance state machine now snapshots bonded voting power when a proposal is submitted, prevents duplicate votes, tallies against that immutable snapshot, enforces the voting window and activation timelock, and refunds deposits on rejection or successful activation. Proposal payloads and voting snapshots have deterministic governance-state commitments. The application still has to validate and execute approved parameter changes.

The staking state also has a deterministic economic root covering active delegations, unbondings, community pool, minted supply and burned supply. This root is not yet committed in core block headers; that is part of the remaining on-chain integration work.

## Economic state persistence

`economics.Store` provides a separate, checksummed JSON persistence layer for the staking and governance state machines. Updates execute against private copies, validate both state machines, write one versioned envelope, fsync the file and containing directory, and only then publish the new in-memory state. A storage error poisons the live store until it is reopened. Restart recovery checks the checksum, schema version, strict JSON shape, staking invariants and governance snapshots. This is currently a single-process application-side store; it is not yet atomically committed with the canonical block ledger.

The supply checker now reconciles liquid balances, active bonded stake, unbonding stake, community pool and burned supply against initial plus minted supply, and enforces an optional maximum-supply ceiling.

The staking package also exposes a single action transition entry point for bond, unbond and exact-amount matured withdrawal. Withdrawals consume eligible entries in deterministic earliest-release order; partial withdrawals are supported, and insufficient matured stake leaves the original state untouched. The caller receives explicit liquid-balance debits/credits and must commit them atomically with the staking state.

Economic state exposes strict one-block height advancement. A caller advances the economic state exactly once after the complete block's economic operations succeed; repeated or skipped heights are rejected. This gives the state commitment an explicit block-height anchor when canonical ledger integration is added.

Until canonical execution is integrated, the mempool and block producer explicitly reject non-transfer economic actions. This prevents signed staking transactions from being admitted or accidentally treated as ordinary transfers.

A genesis fingerprint helper now commits every economics-policy field (validator limits, self-bond, unbonding duration, slash parameters, issuance, supply cap, community tax, commission and governance thresholds) alongside chain ID, allocations, validator set and fee policy. It rejects invalid policies and requires the maximum supply to leave room for at least one configured block reward. The helper is available to genesis tooling; existing chain initialization has not yet switched to it.

## Node configuration and status

New node configurations now include the full economic policy in their genesis fingerprint. The `genesis init` command exposes flags for validator limits, self-bond, unbonding, slash rates and burn split, block reward, community tax, commission ceiling, maximum supply, and governance deposit/quorum/pass/voting/timelock settings. Changing any policy field changes the genesis fingerprint, so nodes with different tokenomics cannot join the same configured network. Older configuration files without an economic-policy field remain readable using the legacy fingerprint path.

The node opens `economics.json` as an experimental sidecar store and exposes `GET /economics/status` with staking/governance roots and totals. The endpoint explicitly reports `canonical: false` and `integration_status: experimental-sidecar`; these values are not yet block-finalized or synchronized by P2P.

The economics package now composes staking operations and block reward distribution into one atomic per-block transition. It applies all stake operations on a private copy, advances economic height once, verifies reward shares against the stake-selected validator set and policy commission cap, then merges liquid-balance credits/debits. Any invalid operation or reward allocation rejects the complete economic transition. Slashing evidence and canonical ledger integration remain separate pending work.

`State.CheckSupply` now derives bonded and unbonding totals directly from the economic state and reconciles them with the canonical ledger's aggregate liquid balances, community pool, minted supply and burned supply. The caller must supply the liquid-balance total from the ledger; a mismatch rejects the invariant check.

Validator commission rates are now part of the committed staking state. Only the validator's own account can change its rate, it must maintain the configured minimum self-bond, and the new rate cannot exceed the network commission cap. Reward distribution rejects shares whose commission does not match this committed state, preventing a block producer from choosing a different commission at payout time.

The persistent store is now bound to the genesis economics policy. The policy is stored in the versioned envelope and compared on reopen; policy drift is rejected. Every committed update validates commission caps and governance voting/deposit/timelock parameters against that policy before persistence. Legacy node configs use the explicit no-issuance sidecar policy until migrated.

## Block-header commitment groundwork

Block headers now include a domain-separated `EconomicStateRoot`, and the block hash commits it. Genesis and current transfer-only blocks commit the canonical empty economic state root; candidate production carries the previous root forward, and ledger validation rejects any root change that was not executed. The experimental sidecar's non-empty root is not yet applied to canonical blocks. The next integration step must execute staking/reward/governance operations in the ledger and set the resulting root before a block can be accepted.


## Canonical staking transaction integration — v8.3 work

The core ledger now executes signed, chain-bound bond, unbond and withdraw actions. A staking transaction identifies the validator by the recipient public key and the delegator by the signer. Bonding debits liquid balance into active stake; unbonding moves stake into a height-locked queue; withdrawal credits only matured unbonding entries. All actions consume the sender nonce and pay the normal transaction fee.

The resulting staking root is committed into the block header. The block producer computes the post-block root, and memory, JSON-persistent and bbolt ledgers independently execute and verify the same transition during application and restart replay. The mempool now admits these action-tagged transactions and reserves fees and bond amounts during candidate selection. Supply accounting includes liquid, bonded, unbonding, community-pool and burned compartments.

The /economics/status endpoint now reads staking data from the canonical ledger and labels governance separately as application-sidecar state. Governance voting and activation are still not canonical block execution. Block rewards and slashing are also still pending canonical integration.
