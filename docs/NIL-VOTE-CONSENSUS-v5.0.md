# Nil Vote Consensus Foundations — v5.0

## Wire semantics

A vote with an empty `BlockHash` is a signed nil prevote or nil precommit. The empty value is included in the Ed25519 signing bytes and is distinct from any block hash. `Vote.IsNil()` exposes this interpretation. Nil votes still require a known validator, correct chain/height/round/step, and a valid signature.

## State-machine behavior

- A nil prevote is valid without an accepted proposal.
- A strict greater-than-two-thirds nil-prevote quorum produces an `ActionPrecommit` for the nil value.
- A nil precommit is retained as a signed round vote but never creates a lock or commits a block.
- The round advances only after a verified timeout certificate; nil precommit quorum does not bypass timeout/round-change rules.
- Non-nil prevote and precommit behavior remains tied to proposal validation, lock rules, and matching block hashes.

## Validator driver and crash recovery

`Driver.PrevoteNil()` signs and durably records the local nil prevote. When that local vote completes a nil-prevote quorum, it also signs and records the corresponding nil precommit. The caller is responsible for relaying returned votes. Signer-journal recovery permits exact nil-vote retries and rejects a conflicting non-nil vote for the same height/round/step. Durable consensus recovery indexes nil votes by signer/round/step and verifies that they do not create a lock or commit.

## Security boundary

This is one required BFT building block, not a complete consensus protocol. It does not by itself prove safety or liveness, supply a production timeout scheduler, define all proposal-abandonment conditions, or replace formal protocol review. Existing commit certificates remain non-nil block certificates and cannot be built from nil precommits. Public launch remains blocked pending adversarial testing and independent review.
