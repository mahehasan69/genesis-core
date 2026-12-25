# Genesis Core Consensus Foundations v0.3

**Status: experimental primitives and design draft. Not a complete consensus protocol.**

## Goals

Define deterministic validator identities, proposer selection, authenticated votes, and quorum accounting before implementing networking or claiming finality.

## Validator set

A validator is identified by an Ed25519 public key and has a positive integer voting power. A validator-set snapshot must be identical on every node for a given height. The implementation sorts keys lexicographically and rejects duplicate keys, zero power, and total-power overflow.

This version has no staking, delegation, validator admission, slashing, or on-chain validator updates. The validator set is supplied by local configuration for tests only.

## Proposer selection

The prototype uses weighted round-robin over the canonical sorted validator list. The slot is (height + round) modulo total voting power. This is deterministic but not yet a production proposer schedule. A future protocol revision must define validator-set activation heights, proposer unpredictability, censorship resistance, and proposer incentives.

## Votes

Votes are signed with Ed25519 and domain-separated with GENESIS-CONSENSUS-VOTE-v0.3. A vote binds the chain ID, height, round, step, block hash, and validator public key. The only defined steps are Prevote and Precommit.

## Quorum

A quorum requires voting power strictly greater than two-thirds of the validator set's total power. Votes are signature-checked, must refer to the same chain, height, round, step, and block, and each validator key is counted once.

A quorum check alone does not prove safe finality. The current code does not implement proposal validation against application state, locking/unlocking rules, round-change messages, timeouts, synchrony assumptions, fork-choice, or crash/restart safety.

## Safety model still to specify

Before a multi-node testnet, the protocol must specify and test:
- Byzantine fault assumptions and maximum faulty voting power;
- proposal and block validity rules;
- prevote/precommit state machine and lock rules;
- timeout and round-change behavior;
- validator-set changes and activation;
- equivocation evidence and deterministic handling;
- network partitions, delayed messages, and restart recovery;
- canonical serialization and chain-ID/domain separation across every signed message.

## Non-goals

This release does not provide a production consensus engine, peer-to-peer networking, staking, rewards, fees, or mainnet readiness. Do not use it to secure real assets.
