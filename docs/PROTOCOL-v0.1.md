# Genesis Core Protocol Draft v0.1

**Status:** discussion draft for an experimental prototype.

This document records the initial data model. It is not a finalized consensus or network specification.

## 1. Cryptographic primitives

- Transaction signatures: Ed25519.
- Transaction and block identifiers: SHA-256 over the canonical encoding defined by the implementation.

The implementation must use vetted standard-library cryptography. No custom signature or hash algorithm is permitted.

## 2. Account model

Each account is identified by the lowercase hexadecimal encoding of its Ed25519 public key and contains:

- `Balance`: unsigned integer units.
- `Nonce`: unsigned integer transaction sequence.

A transaction must use the sender's current nonce plus one. Nonce overflow is invalid.

## 3. Transaction model

A transaction contains sender public key, recipient public key, amount, nonce, and signature. The signature authenticates the canonical transaction fields excluding the signature itself.

A transaction is valid only when:
- both public keys have the expected Ed25519 length;
- amount is greater than zero;
- the signature verifies;
- the sender has sufficient balance;
- the nonce is exactly the next expected nonce.

Self-transfers must not create or destroy funds. They only consume the sender's next nonce.

## 4. Block model

A block contains a height, previous block identifier, timestamp, and ordered transactions. Blocks are linked by the previous block identifier.

This prototype validates sequential links but does not yet define a distributed consensus algorithm, fork choice, finality, or timestamp rules for a multi-node network.

## 5. Genesis

The genesis block is the first block at height zero and has no previous block identifier. Genesis allocation rules must be made deterministic and published before any public network launch.

## 6. Explicit non-goals for v0.1

This draft does not specify:
- peer discovery or P2P transport;
- validator selection or staking;
- Byzantine fault tolerance or finality;
- fee markets or issuance;
- persistent storage format;
- RPC, wallet, or explorer APIs.

These require separate specifications and security review.
