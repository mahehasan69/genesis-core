# Genesis Core P2P Transport v0.5

**Status: experimental TCP transport. Not a production peer-to-peer network.**

## Capabilities

- TCP listener and outbound peer connection.
- Signed protocol-version handshake.
- Chain-ID separation: peers on another chain are rejected.
- Ed25519-authenticated JSON messages.
- Newline-delimited frames with a 1 MiB message limit.
- Broadcast to connected peers and concurrent serialized writes.
- Typed broadcast helpers for transactions, blocks, and consensus votes.
- Basic transport tests for handshake, broadcast, chain mismatch, tampering, and concurrent sends.

## Message format

Each message carries a type, chain ID, sender public key (hex), JSON payload, and Ed25519 signature. The signature covers a domain-separated, length-prefixed encoding of the type, chain ID, sender key, and payload. Receivers verify the signature and require the sender key to match the authenticated connection.

## Current boundaries

This is transport plumbing only. Typed broadcast helpers serialize transactions, blocks, and consensus votes into signed messages, but receiving nodes still need application-level validation and routing. It does not yet implement peer discovery, persistent peer identity, TLS, rate limits, quotas, message deduplication, gossip routing, block synchronization, validator authorization, or consensus-message routing. A valid signature proves control of a key, not that the key is an authorized validator. Do not expose this prototype directly to the public internet or use it to secure assets.
