# Proposal Equivocation Evidence — v5.3

## Detection

For the active height and round, the round engine retains the first accepted, cryptographically verified proposal. A second proposal from the same deterministic proposer that names a different block hash is rejected as equivocation and retained as a pair of signed proposals. A repeat proposal for the same block is reported as a duplicate and does not create false evidence or replace the accepted proposal.

## Verification and recovery

Evidence verification checks both proposal signatures, chain and height, deterministic proposer identity, equal round, and conflicting block hashes. The durable consensus engine persists proposal evidence before returning the equivocation error, restores it on restart, and rejects malformed recovered evidence. The validator driver exposes the recovered evidence to the application.

## Network relay

The P2P service accepts only independently verifiable proposal evidence and relays it over authenticated peer connections. Applications can connect the driver's evidence accessor to the service's evidence loader and provide an archival callback for received evidence. Evidence is proof of proposer equivocation, not by itself a slashing decision.

## Limits

This implementation records conflicts after a proposal has been accepted locally. It does not yet guarantee every rejected or unseen proposal is globally collected, nor does it define slashing economics or governance. Consensus remains experimental and requires broader Byzantine simulations, formal review, and external audit before public launch.
