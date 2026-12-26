# Genesis Core

Genesis Core is an experimental, original Layer-1 blockchain implementation built from the ground up.

> **Status: experimental prototype.** This repository is not production-ready, does not provide a public network, and must not be used to hold real value.

## Current scope

- Ed25519 transaction signatures and SHA-256 transaction/block identifiers
- Basic account balances, nonces, sequential block linking, and validation
- Append-only local block archive with reload and chain-integrity checks
- Deterministic validator sets and weighted proposer selection
- Signed proposals and prevote/precommit messages
- Experimental validator signer journal with restart-safe conflict prevention (opt-in; all signing paths must use the guard)
- Checksummed consensus safety checkpoints with validator-set identity validation
- Durable consensus transition wrapper that persists proposals, votes, locks, commits, and equivocation evidence before publishing state
- Fail-closed behavior after ambiguous storage errors, plus an application-facing canonical-ledger commit reconciliation check
- Concurrent durable-vote and repeated restart/recovery verification
- Read-only fork analysis that identifies common ancestors without choosing a canonical branch
- Validator message identity binding between signed consensus payloads and authenticated P2P peer keys
- Block-sync batch ancestry checks against an application-provided local sync anchor before any block in a batch is applied
- Experimental in-memory consensus rounds, lock tracking, quorum checks, and equivocation evidence
- Experimental TCP peer transport with signed handshakes, chain-ID separation, and signed message broadcast
- Experimental network service with static bootstrap, validated transaction/block/proposal/vote routing, bounded duplicate suppression, gossip relay, and bounded block request/response
- Bounded transaction pool with optional atomic JSON persistence and restart recovery
- Signed peer heartbeats, health snapshots, idle-peer pruning, static-seed reconnection, and serialized node lifecycle operations
- Authenticated peer status exchange and targeted block-range synchronization with bounded batches
- Atomic persistent-ledger batch application and same-height fork conflict reporting
- Deterministic genesis block identity across independently initialized nodes
- Embedded bbolt ledger with separate block, account, transaction-index, receipt, and metadata buckets
- Deterministic transaction execution receipts with account balance deltas and fixed integer resource units
- Backward-compatible versioned transactions with domain-separated fee-aware signatures
- Overflow-safe deterministic fee quotes, fee caps, tip limits, and opt-in mempool fee admission
- Deterministic fee-tip transaction prioritization with sender nonce sequencing and block resource limits
- Non-committing candidate block production with timestamp, balance, nonce, and duplicate validation
- Canonical nonce enforcement and preservation of versioned fee metadata across persistent block cloning
- Canonical timestamp monotonicity, chain-height overflow, and nonce-overflow guards
- Cross-backend deterministic state-root, block-hash, and receipt-commitment conformance tests
- Per-block execution summaries and domain-separated receipt commitments
- Receipt reconstruction from canonical history and strict bbolt receipt-index verification
- Atomic multi-block database commits, strict replay recovery, and index integrity checks
- Shared ledger-store interface allowing P2P synchronization over JSON or bbolt storage
- Six-node and eight-node TCP gossip simulations, including partition/rejoin testing
- Four independent bbolt-backed nodes exercising signed transaction gossip, candidate block production, committed block relay, late-join state synchronization, and restart recovery over real loopback TCP sockets
- Long-running local node runtime with unique persisted Ed25519 transport identities, per-node bbolt ledgers, durable mempools, static seed reconnect, and graceful shutdown
- Loopback-only operator HTTP API for status, peers, transaction submission, synchronization requests, and explicitly development-only block production
- CLI commands for node initialization/startup, wallet generation, signed transfer submission, peer inspection, status, sync, and local development block production
- Two-runtime integration test covering API submission, P2P propagation, block commitment, state-root agreement, and database restart recovery
- Experimental validator driver connecting deterministic proposer selection, durable proposals/votes, guarded prevote/precommit signing, quorum commit actions, and canonical-ledger reconciliation
- Optional P2P adapter that relays driver-generated votes and reports local quorum commits over authenticated TCP; four-validator loopback integration coverage
- Signed validator timeout messages, strictly greater-than-two-thirds timeout certificates, signer-journal protection, durable certificate recovery and networked round advancement; round changes require verified certificates
- Proposal signatures commit to the exact canonical valid-round certificate, with strict signer ordering and P2P protocol v0.6
- Durable timeout recovery cross-checks completed certificates against the exact signed timeout messages in the persisted journal and rejects missing completed-round certificates
- Signed timeout equivocation evidence is retained across restart, exposed by the validator driver, and relayed over authenticated P2P
- Verified early precommits are retained until the matching lock is established, then rechecked for commit quorum; durable vote indexes are validated on recovery
- Consensus gossip validates the immediate authenticated relay separately from the original validator's signed proposal, vote, or timeout payload
- Canonical genesis fingerprints commit to chain ID and initial allocations; runtime peer handshakes reject nodes configured with a different genesis
- The genesis block header commits to the initial account-state root, so different allocations produce different genesis block hashes
- Genesis identity also commits to the canonical initial validator public keys and voting power; configuration rejects validator-set tampering
- Chain-bound transaction version 2 signs the chain ID and is enforced by chain-aware ledgers, persistent storage, runtime mempool, and block production
- Genesis 3.4 settles fees atomically: senders pay transfer plus fee, base fees are burned, priority tips are credited to the block producer, and receipts record each amount; the fixed fee schedule is also committed into the genesis network fingerprint
- Genesis 3.5 reports initial, circulating, burned and minted supply and verifies the monetary invariant; genesis supply overflow is rejected
- Genesis 3.6 adds loopback-only read endpoints for accounts, blocks, transactions, receipts, execution summaries, fees and supply; block range queries are bounded
- Genesis 3.7 validates chain binding and fee caps during mempool admission and exposes a signed transaction `/fee-quote` endpoint
- Genesis 3.8 encrypts CLI Ed25519 wallets with PBKDF2-HMAC-SHA256 and AES-256-GCM; wallet files use private permissions and reject overwrites
- Genesis 3.9 makes wallet transfers read chain ID and nonce from the node, fetch a fee quote, check balance and overflow, then submit the signed transaction
- Genesis 4.0 adds operator CLI queries for accounts, blocks, transactions, receipts, fee policy and supply, with bounded block-range validation
- Genesis 4.1 uses deterministic Merkle account-state roots and exposes verifiable account membership proofs; genesis identity and storage schemas are versioned for the change
- Genesis 4.2 adds a CLI proof verifier that checks Merkle membership and can pin the proof to a separately trusted state root
- Genesis 4.3 commits ordered transaction Merkle roots in block hashes and exposes transaction inclusion proofs through the API and CLI
- Genesis 4.4 verifies bounded block-header sequences from a trusted height/hash anchor, checking hashes, parent links, timestamps and fee parameters

The P2P integration now includes experimental static bootstrap, gossip relay, and bounded block request/response. It still lacks dynamic peer discovery, full validator membership/role management, fork choice, robust reorganization handling, and production network protections. The consensus engine is a simplified research prototype. It is not a complete proven BFT protocol: it lacks nil votes, complete timeout/valid-round lock proofs, automatic consensus WAL, full in-flight consensus recovery, validator-set transitions, and formal safety/liveness guarantees. It must not secure real assets.

## Requirements

- Go 1.23 or later

## Run tests

```sh
go test ./...
go test -race ./...
go vet ./...
```

Run the Genesis 2.0 four-node local testnet acceptance test:

```sh
go test ./p2p -run TestFourIndependentBoltNodesProduceAndSynchronizeARealBlock -count=1 -v
```

See [Genesis 2.0 Node Runtime](docs/NODE-RUNTIME-v2.0.md), [Genesis 2.0 Local Testnet Integration](docs/LOCAL-TESTNET-v2.0.md) for the four-node acceptance test, and [Genesis 2.0 Node Runtime](docs/NODE-RUNTIME-v2.0.md) for running two independent node processes.

## Run the local demo

```sh
go run ./cmd/genesis
```

## Project principles

1. Build an independent protocol; do not fork another chain framework.
2. Use established cryptographic primitives. Do not invent cryptography.
3. Make protocol rules explicit, deterministic, and testable.
4. Treat security review and independent audits as prerequisites for any public launch.
5. Never describe experimental software as secure or production-ready without evidence.

See [Genesis 4.4 Header Chain Verification](docs/HEADER-CHAIN-VERIFICATION-v4.4.md), [Genesis 4.3 Transaction Merkle Proofs](docs/TRANSACTION-MERKLE-PROOFS-v4.3.md), [Genesis 4.2 Account Proof CLI](docs/ACCOUNT-PROOF-CLI-v4.2.md), [Genesis 4.1 Merkle Account State](docs/ACCOUNT-MERKLE-PROOFS-v4.1.md), [Genesis 4.0 Operator Query CLI](docs/OPERATOR-QUERY-CLI-v4.0.md), [Genesis 3.9 Safer Wallet Transfer Workflow](docs/WALLET-TRANSFER-WORKFLOW-v3.9.md), [Genesis 3.8 Encrypted CLI Wallets](docs/ENCRYPTED-CLI-WALLET-v3.8.md), [Genesis 3.7 Fee-Aware Mempool Admission](docs/FEE-AWARE-MEMPOOL-v3.7.md), [Genesis 3.6 Read-Only Chain Query API](docs/CHAIN-QUERY-API-v3.6.md), [Genesis 3.5 Supply Accounting](docs/SUPPLY-ACCOUNTING-v3.5.md), [Genesis 3.4 Deterministic Fee Settlement](docs/FEE-SETTLEMENT-v3.4.md), [Genesis 3.3 Chain-Bound Transactions](docs/CHAIN-BOUND-TRANSACTIONS-v3.3.md), [Genesis 3.2 Initial Validator Set Commitment](docs/GENESIS-VALIDATOR-COMMITMENT-v3.2.md), [Genesis 3.1 Genesis Block State Commitment](docs/GENESIS-BLOCK-COMMITMENT-v3.1.md), [Genesis 3.0 Canonical Genesis Identity](docs/GENESIS-IDENTITY-v3.0.md), [Genesis 2.8 Consensus Gossip Relay Identity](docs/CONSENSUS-GOSSIP-RELAY-v2.8.md), [Genesis 2.7 Early Precommit Retention](docs/EARLY-PRECOMMIT-RETENTION-v2.7.md), [Genesis 2.6 Timeout Evidence Propagation](docs/TIMEOUT-EVIDENCE-v2.6.md), [Genesis 2.5 Durable Timeout Recovery](docs/DURABLE-TIMEOUT-RECOVERY-v2.5.md), [Genesis 2.4 Proposal Certificate Commitment](docs/PROPOSAL-CERTIFICATE-COMMITMENT-v2.4.md), [Genesis 2.3 Signed Timeout Certificates](docs/SIGNED-TIMEOUT-CERTIFICATES-v2.3.md), [Genesis 2.2 Networked Validator Driver](docs/NETWORKED-VALIDATOR-DRIVER-v2.2.md), [Genesis 2.1 Validator Driver](docs/VALIDATOR-DRIVER-v2.1.md), [Genesis 2.0 Local Testnet Integration](docs/LOCAL-TESTNET-v2.0.md), [State Transition & Execution Hardening v1.9](docs/STATE-TRANSITION-HARDENING-v1.9.md), [Transaction Prioritization & Block Production v1.8](docs/TRANSACTION-PRIORITIZATION-PRODUCTION-v1.8.md), [Versioned Transactions & Fee Architecture v1.7](docs/TRANSACTIONS-FEES-v1.7.md), [Deterministic Execution & Receipts v1.6](docs/EXECUTION-RECEIPTS-v1.6.md), [Embedded Storage Engine v1.5](docs/EMBEDDED-STORAGE-v1.5.md), [Peer-to-Peer State Synchronization v1.4](docs/P2P-SYNC-v1.4.md), [Indexed Ledger & Verified Snapshots v1.3](docs/INDEXED-LEDGER-SNAPSHOTS-v1.3.md), [Persistent Canonical Ledger v1.2](docs/PERSISTENT-LEDGER-v1.2.md), [Durable Consensus Recovery v1.0](docs/DURABLE-CONSENSUS-v1.0.md), [Network & Consensus Hardening v0.9](docs/NETWORK-SECURITY-v0.9.md), [Recovery & Fork Analysis v0.8](docs/RECOVERY-v0.8.md), [Consensus Safety v0.8](docs/CONSENSUS-v0.8.md), [Network Integration v0.7](docs/P2P-v0.5.md), [Protocol v0.1](docs/PROTOCOL-v0.1.md), [Consensus Foundations v0.3](docs/CONSENSUS-v0.3.md), and [Consensus Engine v0.4](docs/CONSENSUS-v0.4.md).


### Receipt Merkle proofs (4.5)

Block headers commit an ordered receipt Merkle root. `GET /receipt-proof?id=<transaction-id>` and `genesis receipt-proof --id <transaction-id> [--block-hash <trusted-hash>]` verify receipt inclusion. Genesis 4.6 extends this to every receipt field. The current proof does not yet authenticate every balance/fee field in the full receipt; see [the security boundary](docs/RECEIPT-MERKLE-PROOFS-v4.5.md).


### Full receipt commitments (4.6)

Block producers include deterministic execution receipts; validators independently recompute and compare every field before accepting the block. Receipt Merkle proofs now bind balances, fees, sender/recipient, execution units, transaction position, and status. See [Genesis 4.6 full receipt commitments](docs/FULL-RECEIPT-COMMITMENTS-v4.6.md) for the trust boundary and database compatibility changes.


### Validator-signed commit certificates (4.7)

`consensus.CommitCertificate` verifies canonical signed precommit sets against a validator-set fingerprint and strict greater-than-two-thirds weighted quorum. Validator `Driver` instances can reconstruct certificates from their durable precommit journal, and the `lightclient` package verifies header chains from a trusted anchor with a certificate for every header. See [Genesis 4.7](docs/COMMIT-CERTIFICATES-v4.7.md). Dynamic validator-set transitions remain unsupported.


### Offline light-client CLI verification (4.8)

`genesis verify-finality` verifies a JSON finalized-header range against an operator-supplied trusted block hash and validator set; `--validator-fingerprint` can pin the validator file to an independently trusted set hash. It validates every signed commit certificate and header link. See [Genesis 4.8](docs/OFFLINE-LIGHTCLIENT-CLI-v4.8.md). Validator-set transitions and anchor discovery remain out of scope.


### Dynamic validator-set transition verification (4.9)

Finalized headers can commit to the fingerprint of a next validator set. The current set's commit certificate authorizes that header commitment, and the new set activates exactly at the following height. The offline light-client verifier validates the transition payload and requires subsequent certificates from the new set. See [Genesis 4.9](docs/DYNAMIC-VALIDATOR-TRANSITIONS-v4.9.md). This does not yet define staking, governance, slashing, rewards, or validator-update transaction rules.


### Validator driver height handoff (4.10)

`Driver.OpenNextHeight` checks the old driver's durable commit, canonical ledger reconciliation, the old-set commit certificate, the header's next-set commitment, exact activation height, and membership of the new local key before opening a new durable driver. See [Genesis 4.10](docs/VALIDATOR-DRIVER-HANDOFF-v4.10.md). Network-wide activation and validator governance remain separate work.


### Network-wide validator activation (4.11)

Authenticated peers can relay a finalized validator-set transition. Each node verifies the old-set commit certificate and next-set fingerprint, invokes an application callback for canonical-ledger/durable-driver reconciliation, and only then updates its active validator set. See [Genesis 4.11](docs/NETWORK-VALIDATOR-ACTIVATION-v4.11.md). A local activation is not proof that every peer has activated; acknowledgement, retry and missed-transition recovery remain required.


### Validator activation recovery (v4.12)

The P2P service can restore its active validator set and last successful activation height through the application-owned `LoadValidatorSetState` callback. The application must persist the new validator set and activation height inside `ProcessValidatorSetTransition` before returning success; only then does the service publish the new set in memory. This supports deterministic restart recovery without pretending that the transport layer is itself a durable database.

Applications should treat the persisted validator-set fingerprint and activation height as canonical state, reject stale or skipped transitions during their own ledger reconciliation, and retain the commit certificates and transition records needed for audit and peer catch-up. The service does not yet provide a replicated transition-history store, peer acknowledgements, or automatic replay to nodes that were offline during activation.


### Offline validator transition catch-up (v4.13)

Validators that miss membership changes can request a bounded history of committed transition records from an authenticated peer. Each record carries a block header, commit certificate, and next validator set; the receiver verifies the certificate and transition sequentially against its current set before the application callback persists and activates it. Applications provide `LoadValidatorTransitions` and `ProcessValidatorSetTransition`, and can request from a chosen peer or all connected peers. The P2P service does not own the durable archive; transition acknowledgements, automatic retry scheduling, and multi-peer history reconciliation remain future hardening work.


### Nil prevote and precommit handling (v5.0 foundations)

Consensus votes now support signed nil prevotes and nil precommits (an empty `BlockHash`). A nil-prevote quorum causes the validator driver to emit a nil precommit; nil precommit quorum never creates a lock or commits a block. `Driver.PrevoteNil` provides the local signing path, and the signer journal and durable consensus recovery preserve nil decisions without allowing a conflicting later vote. This is an incremental BFT foundation, not a claim that the consensus protocol is complete or formally proven. See [Genesis 5.0 Nil Vote Consensus Foundations](docs/NIL-VOTE-CONSENSUS-v5.0.md) for the protocol semantics and limitations.


### Proof-carrying timeout locks (v5.1)

Timeout messages that report a lock now carry the signed prevote quorum that established it. The proof is bound into the timeout signature, verified against the active validator set, and retrieved from durable consensus state by the validator driver. Equivalent lock reports with different valid proof subsets are treated as retries rather than false equivocation. See [Timeout Lock Proofs v5.1](docs/TIMEOUT-LOCK-PROOFS-v5.1.md). This hardens one round-change input; it is not a complete proof of BFT safety or public-launch readiness.


### Local lock enforcement across timeout subsets (v5.2)

Validators can collect different valid timeout-message subsets, so proposals are not forced to carry byte-identical certificates. Each node must have advanced with a verified timeout certificate for the prior round, verify the proposal's included certificate, and preserve its own durable lock. A conflicting proposal remains rejected unless it carries the required later-round prevote quorum. Tests cover alternate valid subsets and lock enforcement after durable restart.


### Atomic timeout state transitions (v5.2)

Timeout message aggregation and certificate application now stage changes before publishing them. Invalid lock combinations, conflicting local timeout decisions, and round overflow cannot leave partially merged timeout state. Regression tests cover rollback and atomicity. See [Timeout State Atomicity v5.2](docs/TIMEOUT-STATE-ATOMICITY-v5.2.md). This is a reliability improvement, not a claim of production BFT safety.


### Durable proposal equivocation evidence (v5.3)

The round engine detects conflicting signed block proposals from the deterministic proposer, distinguishes same-block retries, and preserves verifiable evidence across durable-engine restarts. The P2P service verifies and relays evidence across authenticated peers. See [Proposal Equivocation v5.3](docs/PROPOSAL-EQUIVOCATION-v5.3.md). This is evidence collection, not an automatic slashing decision or proof of complete BFT safety.


### Durable proposer signing guard (v5.4)

The validator signer journal now fsyncs a canonical proposal decision before exposing its signature. Exact retries survive restart; a different proposal payload for the same height and round is rejected. `Driver.Propose` uses this guard. See [Proposer Signing Guard v5.4](docs/PROPOSER-SIGNING-GUARD-v5.4.md). This protects honest local signer usage, not malicious use of a raw key outside the guard.


### Consensus evidence and persistent finality archive (v5.5)

The validator driver exposes durable vote evidence and commit certificates. The P2P service verifies and relays vote/proposal/timeout evidence and commit certificates, including delayed proofs checked against height-specific validator sets. The new `finality` package persists certified headers, validates trusted-anchor continuity and validator transitions, and refuses conflicting finalized blocks at an existing height. See [Consensus and Finality v5.5](docs/CONSENSUS-AND-FINALITY-v5.5.md). This is a local experimental archive, not a production fork-choice or a formal BFT proof.

The `p2p.NewValidatorService` adapter wires the durable driver into the authenticated network and automatically exposes its vote, proposal, and timeout evidence plus commit-certificate loader. The application remains responsible for canonical ledger application and atomic finality archival.

`finality.Store.ApplyFinalizedBlock` is the finality-first ledger path: it archives a verified commit certificate before applying the corresponding block and supports safe retry if ledger persistence fails.

The finality path runs non-mutating ledger execution validation on a private state copy before archiving a certificate, so an invalid transaction/state transition cannot be recorded as finalized.

The standard adapter rejects mismatched transport/consensus identities and supports application-owned validator-transition persistence and recovery callbacks.

The consensus threat model, safety assumptions, liveness boundaries and remaining formal-review work are documented in [Consensus Threat Model v5.6](docs/CONSENSUS-THREAT-MODEL-v5.6.md). This is an engineering argument, not a formal proof or external audit.


### Configurable economic framework (v6.0)

The experimental `economics` package adds configurable policy validation, stake-based validator selection, bond/unbond/withdraw state transitions, proportional slashing, reward/commission distribution, weighted governance tallying and supply checks. A chain-bound economic transaction envelope exists, but canonical ledger execution rejects staking actions until the economic state root is integrated; see [Economic Framework v6.0](docs/ECONOMIC-FRAMEWORK-v6.0.md) for the remaining integration work. No public tokenomics values have been fixed.

The economics engine also includes deterministic staking and governance state commitments; governance voting power is snapshotted at proposal creation, and deposits are refunded on rejection or activation. These commitments are not yet part of canonical block headers.

The experimental economics package now has an atomic, checksummed staking/governance state store and a full supply reconciliation check. It remains separate from canonical block persistence pending protocol integration.

New node configs fingerprint the full economic policy, and `genesis init` exposes its tokenomics parameters. Nodes open a checksummed `economics.json` sidecar and expose `GET /economics/status`; the endpoint labels this state as non-canonical until block execution and P2P synchronization are integrated. See [Economic Framework v6.0](docs/ECONOMIC-FRAMEWORK-v6.0.md).

Block headers now commit an economic state root. Until staking/reward execution is integrated into the canonical ledger, the root remains the deterministic empty-state commitment and any unexecuted root change is rejected.

- Genesis 8.1 adds a durable economic block-transition entry point for ordered staking and reward updates, with restart tests and explicit application-level balance reconciliation requirements. See [Durable Economic Block Transitions](docs/DURABLE-ECONOMIC-BLOCK-TRANSITIONS-v8.1.md).

- Genesis 8.2 adds durable governance proposal, voting, finalization, and timelocked activation methods to the economic store. See [Durable Governance Store API](docs/DURABLE-GOVERNANCE-STORE-v8.2.md).

- Genesis 8.3 adds durable economic state summary queries, validator-set derivation, immutable policy access, and cross-compartment supply reconciliation. The sidecar remains separate from canonical account-ledger commits; see [Economic State Queries v8.3](docs/ECONOMIC-STATE-QUERIES-v8.3.md).


Canonical ledger execution now supports signed chain-bound bond, unbond and matured-withdraw transactions. The post-block staking state root is committed in each block header and replayed by memory, JSON and bbolt ledgers. Supply accounting includes bonded and unbonding stake. Governance and reward/slash execution remain incomplete; see [Economic Framework v6.0](docs/ECONOMIC-FRAMEWORK-v6.0.md).

## Canonical staking transactions (v8.4)

Chain-bound wallets can submit signed `bond`, `unbond`, and `withdraw` actions. The ledger independently executes each staking transition, commits the resulting economic state root in the block header, accounts for fees and liquid-balance changes, and reconstructs staking state from canonical block history on restart. See [Canonical Staking Execution v8.4](docs/CANONICAL-STAKING-EXECUTION-v8.4.md). Canonical block rewards and issuance are now integrated with stake-weighted validator/delegator distribution and maximum-supply enforcement. Canonical slashing is added in v8.7, followed by the configurable validator jail lifecycle in v8.8; automatic stake-to-validator-set activation and consensus-integrated governance remain unfinished.

## Canonical validator rewards (v8.5)

The genesis economic policy can configure a per-block reward, community tax, commission ceiling, and maximum supply. The ledger derives the eligible validator set from post-staking state, distributes rewards deterministically to validators and delegators, supports self-authorized validator commissions, credits the community pool, and commits the resulting economic state root. A block cannot mint above the configured maximum or mint without an eligible validator. See [Canonical Validator Rewards v8.5](docs/CANONICAL-VALIDATOR-REWARDS-v8.5.md).

Validator commission can be updated with the encrypted-wallet command `genesis commission --validator <self-public-key-hex> --commission-ppm <value>`; the node enforces the genesis-configured ceiling. See [Canonical Validator Rewards v8.5](docs/CANONICAL-VALIDATOR-REWARDS-v8.5.md).

## Canonical governance transactions (v8.6)

Proposal submissions and weighted votes are now signed chain-bound transactions. Proposal payloads, voting-power snapshots, votes, deterministic finalization, activation height, and deposit refunds are committed in the canonical economic state root. The JSON ledger schema is v15 and bbolt schema v18 following the economic-state, genesis-validator metadata and jail-state upgrades in v8.8. Use `genesis proposal --payload ...` to submit (the CLI reads the required deposit from genesis policy) and `genesis vote --proposal-id ... --option yes|no|abstain` to vote with an encrypted wallet. The read-only API exposes `/governance/proposals` and `/governance/proposal?id=...`. Proposal payload activation is recorded in consensus state but arbitrary protocol-upgrade payload execution is not yet implemented; see [Canonical Governance v8.6](docs/CANONICAL-GOVERNANCE-v8.6.md).


## Canonical double-sign slashing (v8.7)

A signed evidence transaction can report two conflicting Ed25519 consensus votes from one validator for the same chain, height, round and step. Canonical block execution verifies the evidence, rejects duplicates, slashes the offender's bonded and unbonding stake according to genesis policy, splits the penalty between burned supply and the community pool, and commits a permanent evidence record in the economic state root. The API exposes bounded evidence-record queries at `/slashing/records` and `/slashing/record`. See [Canonical Slashing v8.7](docs/CANONICAL-SLASHING-v8.7.md). Use `genesis report-double-sign --evidence-file evidence.json --key-file wallet.key` to submit a signed report with an encrypted reporter wallet; inspect results with `genesis slash-records` and `genesis slash-record --id <evidence-id>`. The consensus driver exports vote-equivocation evidence with its exact validator-set snapshot and fingerprint, and the P2P service can relay that evidence through its configured callbacks. Canonical execution checks the historical fingerprint against the genesis or preceding-block commitment. Automatic report-transaction generation, downtime penalties, jail lifecycle, appeal rules and external security review remain unfinished.

## Validator jailing and unjailing (v8.8)
A canonical double-sign slash can now also jail the offender for the genesis-configured minimum block duration. Jailed validators are excluded from stake-derived validator and reward candidate selection. The validator can request unjailing only after the jail deadline and after restoring minimum self-bond, using `genesis unjail --key-file wallet.key`; the action is signed by the validator's own encrypted wallet. Jail records and unjail heights are committed in the economic state root and survive JSON/bbolt recovery. The API exposes `/jail/records` and `/jail/record?validator=...`. See [Validator Jailing v8.8](docs/VALIDATOR-JAILING-v8.8.md). This does not yet automatically replace the active consensus validator set; that still requires the committed validator-set transition protocol.


## Canonical stake-derived validator commitments (8.9)

Canonical block application now independently derives the eligible validator set from the post-block staking state and rejects a missing or forged next-validator-set fingerprint. This closes the gap where an honest block producer derived the correct fingerprint but a directly constructed block could bypass that producer-side check. The rejection is atomic: invalid commitments cannot publish balances, receipts, economic state, or a block. See [Genesis 8.9](docs/CANONICAL-STAKE-DERIVED-VALIDATORS-v8.9.md). This verifies the commitment only; complete transition certificates, peer activation, adversarial network testing, and external security review remain required.
