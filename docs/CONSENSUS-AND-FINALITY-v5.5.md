# Consensus Evidence and Finality Archive — v5.5

## Network evidence

Vote equivocation evidence now has an independent verifier. Both signed votes must be valid under the same chain, height, round, step and validator identity, and must contain conflicting block hashes. The validator driver exposes its durable vote-evidence journal. The P2P service can automatically relay newly detected evidence and independently verifies evidence received from peers.

## Commit-certificate dissemination

The validator driver exposes the durable commit certificate reconstructed from its signed precommit journal. The P2P service can broadcast and verify certificates, hand verified certificates to an application archive, and automatically disseminate a certificate after a local commit when configured with a certificate loader.

A height-specific validator-set resolver is available for delayed certificates and evidence. This matters after validator-set activation: a certificate for an older height must be checked against the validator set that was active at that height, not today's set.

## Persistent finality archive

The new `finality` package stores proof-carrying finalized headers. It verifies the entire trusted-anchor chain, including commit certificates and authorized validator-set transitions, before accepting an append. It uses checksummed JSON, strict decoding, atomic replacement, file and directory sync, and private file permissions.

The archive:
- accepts only the next sequential height;
- treats an exact certificate retry as idempotent;
- rejects a different finalized block at an already-used height;
- validates all entries again on restart;
- returns defensive copies for reads;
- rejects corrupted state and a mismatched trust anchor.

This provides a local finalized-history archive and refuses conflicting certified tips. It is not an automatic fork-choice algorithm for unfinalized competing branches.

## Safety tests

Weighted quorum tests now exhaustively check that any two strict greater-than-two-thirds quorums intersect in more than one-third of total voting power, and that this intersection cannot consist only of a Byzantine subset with at most one-third power. Network tests cover evidence relay, finality-certificate dissemination and delayed certificates under historical validator sets.

## Operational limits

The archive is single-process and currently stores the full finalized history. It has no pruning, replication protocol, or schema migration. Validator-set history must be supplied by the application. A quorum certificate proves the signatures and voting power under a trusted validator set; it does not replace formal protocol analysis, independent implementation review, adversarial network simulation, or external security audit.

Genesis remains experimental and must not secure public funds yet.


## Standard validator-service adapter

`p2p.NewValidatorService` wires a `consensus.Driver` into the authenticated transport with the normal proposal, vote, timeout, evidence, and commit-certificate callbacks. Applications supply the commit/finality archival callbacks and historical validator-set resolver. This reduces the chance that an operator accidentally deploys a validator with missing evidence or finality handlers.

Timeout, vote, and proposal equivocation evidence can be loaded directly from the driver's durable journals and automatically relayed when the corresponding conflict is detected. The adapter does not apply committed blocks to the canonical ledger automatically; the application must validate and atomically reconcile the ledger and finality archive.


## Finality-first ledger application

`Store.ApplyFinalizedBlock` verifies the block and certificate, checks that the local ledger is at the expected parent (or already contains the exact block), persists the finality record first, and only then applies the block. If ledger persistence fails or the process stops after the finality archive write, the same call can be retried to finish application. An uncertified block or a conflicting local canonical block is rejected. This ordering makes finality the source of truth; applications must recover a ledger that lags the archive before resuming validator duties.

The ledger storage interface now exposes a non-mutating `ValidateBlock` operation. Memory, JSON-persistent, and bbolt ledgers run the canonical execution checks on a private copy, allowing the finality path to reject invalid transactions/state transitions before writing a certificate to the finality archive.

The standard adapter also refuses to start if the authenticated transport key differs from the consensus validator key or if the key is absent from the configured validator set. It accepts the application callbacks for validator-set transition persistence, history catch-up, activation recovery and acknowledgement persistence.
