# Genesis Core Consensus Engine v0.4

**Status: experimental in-memory state-machine prototype. Not production BFT and not safe for real assets.**

## Batch scope

This release adds authenticated proposals, deterministic proposer verification, an in-memory round engine, prevote/precommit quorum transitions, a conservative lock, timeout-driven round advancement, and equivocation evidence.

## Proposal validation

A proposal binds chain ID, height, round, block hash, and proposer public key. Its Ed25519 signature is domain-separated. The proposer must equal the deterministic weighted proposer for the configured validator-set snapshot. The host supplies a deterministic block-validation callback; the engine does not itself execute transactions.

## Vote transitions

Votes are accepted only for the engine's chain, height, and current round. Signatures and validator membership are checked. A validator's first vote for a given height/round/step is recorded. A second vote for a different block at the same height/round/step is reported as equivocation and retained as evidence. Identical repeats are rejected.

A prevote quorum strictly greater than two-thirds of total voting power locks the block and emits an ActionPrecommit. A precommit quorum for the locked block emits ActionCommit. A lock is preserved when moving to a later round. A later-round prevote quorum can move the local lock.

## Round management

The host must schedule round deadlines and call AdvanceRound only after the deadline expires. The method advances monotonically and preserves the lock. It does not create goroutines, network messages, or wall-clock timers.

## Important limitations

This is a learning and testing milestone, not a complete proven BFT protocol. In particular:
- No nil votes, valid-round certificates in proposals, or full Tendermint-style unlock proof.
- No durable write-ahead log; a restart loses votes, locks, and evidence.
- No network transport, message gossip, peer authentication, or Byzantine network simulation.
- No validator-set changes, staking, slashing, or persistent commit certificates.
- No complete crash-recovery, synchrony, or liveness guarantees.
- The caller must ensure every node uses the exact same validator-set snapshot and deterministic block validation.

The lock transition is intentionally a simplified experimental rule. It must undergo formal protocol review and adversarial simulation before it is used to secure a public network. Do not describe this engine as production-safe or audited.
