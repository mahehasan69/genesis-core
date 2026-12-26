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


## Timeout-certificate subsets and local locks

A validator may collect a different valid quorum subset from another validator. A later-round proposal therefore does not need to carry byte-identical timeout messages to the local certificate. The node must already have advanced with a verified certificate for the previous round, independently verifies the proposal's included certificate, and enforces its own durable lock before accepting a conflicting block. A conflicting proposal still needs a valid later-round prevote certificate above the local lock. This avoids turning harmless differences in message arrival order into a network-wide liveness failure.
