# Genesis Core Consensus Engine v0.4

**Status: experimental in-memory state-machine prototype. Not production BFT and not safe for real assets.**

## Included

- Authenticated proposals signed by the deterministic weighted proposer.
- Caller-provided deterministic block validation.
- Signed prevote/precommit transitions and strict greater-than-two-thirds quorum checks.
- Lock tracking, valid-round certificates for changing a lock, timeout-driven round advancement, and equivocation evidence.
- Tests for proposal authentication, quorum boundaries, lock/commit transitions, timeout behavior, certified lock changes, and double voting.

## Proposal and lock rules

A proposal binds chain ID, height, round, block hash, valid round, and proposer key. If there is no prior valid-round certificate, ValidRound must be -1. To propose a block different from a node's current lock, the proposal must carry a valid round greater than the node's locked round and signed prevotes for that exact chain, height, round, and block hash whose voting power exceeds two-thirds. The proposer signature binds the valid-round number; the certificate is independently signature-checked by every receiver.

## State transitions

A node accepts a proposal only after verifying proposer identity, signature, any valid-round certificate, lock compatibility, and the host's block-validation callback. Votes are accepted only for the current height and round. A validator's second vote for a different block in the same height/round/step is retained as equivocation evidence and rejected.

A prevote quorum locks the block and emits an ActionPrecommit. A precommit quorum for the locked block emits ActionCommit. Round advancement is monotonic and requires the host to report that the deadline elapsed; the current lock is preserved.

## Important limitations

This is not a complete proven BFT protocol:
- No nil votes, complete timeout certificates, or full network-level round-change protocol.
- No durable write-ahead log; a restart loses votes, locks, and evidence.
- No peer-to-peer transport, authenticated gossip, or adversarial network simulation.
- No validator-set transitions, staking, slashing, or persistent commit certificates.
- No complete crash-recovery, synchrony, or liveness guarantees.
- The host must provide identical validator-set snapshots and deterministic block validation on every node.

The engine is an experimental protocol-development scaffold. It requires formal safety analysis, adversarial simulation, fuzzing, and independent security review before any public testnet or real-value use.
