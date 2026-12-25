# Genesis 2.8 — Consensus Gossip Relay Identity

Genesis 2.8 corrects an identity-layer error in multi-hop consensus gossip.

## Identity rules

Each network envelope is signed by the immediate authenticated transport peer. Consensus payloads have their own Ed25519 signatures:

- A proposal signature authenticates the deterministic proposer.
- A vote signature authenticates the validator that cast the vote.
- A timeout signature authenticates the validator that reported its timeout.

A relay is not required to be the original signer. Receivers validate the envelope against the connected peer and independently validate the embedded consensus signature against the configured validator set. The relay's identity must not overwrite or impersonate the original signer.

Previously, the service compared the envelope sender to the embedded consensus signer. A relayed message was therefore marked as seen and then rejected, which could suppress the original copy and prevent validators from reaching quorum. Those comparisons have been removed from inbound proposal, vote, and timeout handling. Local outbound helpers still require the local node key to match the signer when creating a new local message.

## Verification

- Proposal routing accepts a valid validator-signed proposal forwarded by a different authenticated peer.
- Four-validator TCP consensus exercises relayed proposals, prevotes, and precommits.
- Four-validator timeout quorum exercises relayed timeout messages.
- Full unit, race, and static-analysis CI remains required.

## Security boundary

This permits relaying, not forging: an intermediary cannot alter the signed consensus payload without invalidating its validator signature. Peer authentication, signature verification, replay deduplication, and protocol-level safety checks remain mandatory. Genesis is experimental and not production-ready.
