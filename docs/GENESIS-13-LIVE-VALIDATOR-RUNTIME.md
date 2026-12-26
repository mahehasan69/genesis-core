# Genesis 13 — Live Validator Runtime Integration

Status: implementation in progress. This document is an engineering contract, not a claim that a production validator runtime exists.

## Current verified architecture

- `consensus.Driver` persists round-engine state and signer decisions, and exposes proposal, vote, timeout, commit-certificate, and next-height operations.
- `p2p.NewValidatorService` connects a Driver to authenticated P2P handlers. The transport node identity must equal the validator signing key.
- `nodeapp.Open` currently creates a normal `p2p.NewService`; it does not open a Driver or install a ValidatorService.
- `/produce` is intentionally available only in development mode and directly applies a block. It is not a consensus commit path.
- The existing four-validator TCP test constructs Drivers and P2P services independently. It does not exercise nodeapp.Runtime.

## Non-negotiable safety invariants

1. A validator must never sign unless its key is a member of the validator set active at that height.
2. The transport identity and consensus signing identity must be the same key until an independently authenticated identity-binding protocol exists.
3. A proposed block is only a candidate. Receiving or validating a candidate must not mutate the canonical ledger.
4. A canonical block may be applied only after a verified >2/3 commit certificate for the exact chain, height, round, and block hash.
5. The certificate, canonical block, ledger state, and validator-set transition must survive restart consistently. A crash between persistence steps must fail closed and reconcile before signing at the next height.
6. Signer journal and consensus engine files must be private, durable, and never silently recreated when missing or corrupt for an existing validator.
7. Development-mode manual production must remain disabled on validator nodes.
8. A node that is not in the active validator set must run as a non-validator; it must not open a signer or consensus driver.

## Required implementation sequence

### A. Validator identity and provisioning
- Add an explicit validator-key provisioning path.
- Validate Ed25519 key length, file permissions, ownership where supported, and public-key membership in the genesis/active validator set.
- Keep node identity and validator signing key aligned; reject mismatches.
- Never print private key material or store it in configuration files.
- Add key rotation and backup/recovery documentation; do not invent automatic key recovery.

### B. Candidate block lifecycle
- Add a bounded candidate-block staging area keyed by (chain ID, height, hash).
- Introduce authenticated P2P candidate announcement/transfer messages with strict size, transaction, parent, height, and execution validation.
- Candidate reception must not call the canonical ledger's ApplyBlock.
- Proposals may only reference locally staged candidates that pass deterministic execution validation.

### C. Runtime consensus lifecycle
- Open the durable Driver using a height derived from the canonical ledger and verified finality state.
- Construct NewValidatorService before starting the P2P node.
- Relay local proposals, prevotes, precommits, timeout messages, and evidence.
- Add bounded round timeout scheduling with cancellation and deterministic tests.
- Proposer builds a candidate, stages it, then submits its hash to Driver.Propose; peers independently validate before voting.

### D. Certificate-gated commit
- On ActionCommit, load the exact staged block and Driver.CommitCertificate.
- Independently verify certificate, chain ID, height, round, hash, validator set, and parent linkage.
- Apply the block and persist its certificate/finality record using a crash-safe atomic commit boundary.
- Remove the candidate and included mempool transactions only after successful canonical commit.
- Duplicate commit notifications must be idempotent; conflicting or missing candidate data must halt signing and require recovery.

### E. Height transition and recovery
- Persist the active validator set and activation height with the committed block.
- On restart, reconcile Driver snapshot, signer journal, canonical ledger tip, and certificate archive before enabling signing.
- Open the next-height Driver only after verifying the committed transition and the next validator set.
- Test crashes at every persistence boundary and reject inconsistent recovery states.

## Acceptance tests required before Genesis 13 can be marked complete

- Validator key is accepted only when it matches an active validator and the P2P identity.
- Missing, permissive, truncated, malformed, or mismatched key files fail closed.
- Four independent nodeapp.Runtime instances connect and reach the same certified block and state root without calling `/produce`.
- Non-proposer nodes validate candidate execution before voting.
- No node applies a candidate before a verified commit certificate.
- Invalid, under-quorum, wrong-height, wrong-round, wrong-chain, wrong-hash, or wrong-set certificates never mutate canonical state.
- Repeated commit messages are idempotent.
- Crash/restart tests cover candidate receipt, proposal, vote, quorum, certificate persistence, ledger apply, mempool cleanup, and validator-set activation.
- Partition, delayed-message, peer churn, proposer crash, and timeout-round tests preserve safety and demonstrate bounded liveness assumptions.
- Run `go test ./...`, `go test -race ./...`, static analysis, and the complete GitHub Actions workflow on the exact final commit.

## Current blockers

The current P2P service's ordinary block message path applies received blocks directly. It cannot safely be reused for uncommitted consensus candidates. Genesis 13 therefore requires a distinct candidate-staging protocol and a certificate-gated commit path before wiring the existing Driver into nodeapp.Runtime. Simply constructing a Driver in `Open` would create a misleading and unsafe partial validator.
