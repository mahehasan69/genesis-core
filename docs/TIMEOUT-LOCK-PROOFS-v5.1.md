# Timeout Lock Proofs — v5.1

## Problem addressed

A timeout message previously carried only a validator's claimed `LockedRound` and `LockedHash`. A signature authenticated the claim but did not prove that a prevote quorum had actually established that lock. A timeout certificate could therefore aggregate unsupported lock claims and mislead later-round proposal selection.

## Proof-carrying timeout messages

A timeout with no lock uses `LockedRound = -1`, an empty hash, and no proof. A timeout reporting a lock must include the canonical, signer-sorted prevote quorum for exactly the same chain, height, lock round, and block hash. The proof is included in the timeout signing bytes under the `GENESIS-CONSENSUS-TIMEOUT-v2` domain. Verification checks every vote signature, validator membership, context, uniqueness/order, and strict greater-than-two-thirds voting power.

The validator driver obtains the proof from its durable prevote journal before signing a timeout. The signer guard validates the proof against the active validator set before writing the timeout decision to its append-only journal. Proofs are deep-copied through timeout certificates and durable consensus snapshots.

## Retry and evidence semantics

Two timeout messages from one validator at the same height and round that report the same lock are treated as duplicate decisions even if their valid proof subsets differ. Equivocation evidence is reserved for conflicting lock reports. This avoids falsely accusing a validator merely because its locally available quorum proof differs.

## Limits

This change makes timeout lock claims independently verifiable; it does not by itself prove the entire round-change protocol safe. Proposal valid-round rules, lock transitions, nil-vote handling, timeout scheduling, crash recovery, Byzantine simulation, and formal safety/liveness analysis still require further implementation and review. Public launch remains blocked.
