# Genesis 1.4 — Peer-to-Peer State Synchronization

## Overview

Genesis 1.4 adds an experimental synchronization flow between authenticated TCP peers. The protocol exchanges signed transport messages containing chain status, requests missing canonical blocks, transfers bounded batches directly to the requesting peer, validates the entire batch's ancestry, and applies it to a persistent ledger.

## Wire flow

1. A node calls `Service.SyncWithPeers()`.
2. It broadcasts a sync-status request to connected peers.
3. Each peer replies directly to the requesting authenticated peer with its ledger height, tip hash, and account state root.
4. A peer with a higher height can serve blocks starting at the requester's next height.
5. Responses are limited to 100 blocks and are sent only to the requester.
6. The receiver checks sequential heights, parent links, and block hashes for the complete batch before applying it.
7. When a persistent ledger is configured, `ApplyBlocks` validates transactions and commits the entire batch as one durable generation.
8. Full batches trigger the next range request. The final batch triggers a fresh status exchange to compare the resulting tip and state root.

## Fork behavior

If two peers report the same height but different tip hashes or account state roots, the service invokes `OnSyncConflict(local, remote)`. It does not choose a winner, overwrite the local chain, or reorganize history. Fork choice remains an explicit future protocol design.

## Deterministic genesis

Independent nodes must agree on the same genesis block. Genesis block timestamp is now fixed at zero, making the genesis hash deterministic for identical initial allocations. This allows independently initialized nodes to share a common chain anchor.

## APIs

- `Node.SendToPeer(peerID, kind, payload)`: signed message delivery to one authenticated connected peer.
- `Service.SyncWithPeers()`: request status comparisons from connected peers.
- `PersistentLedger.ApplyBlocks(blocks)`: validate and persist a contiguous batch as one ledger generation.
- `ServiceConfig.Ledger`: enables built-in status, block serving, and durable batch application.
- `ServiceConfig.OnSyncConflict`: reports same-height divergence to the application.

## Security and limitations

- Peer transport identity is authenticated by the existing signed handshake and each message signature.
- Peer status is an assertion by that peer, not proof of canonicality.
- Every received block is validated by local ledger transaction and ancestry rules before durable application.
- Batch application is atomic with respect to the persistent ledger file: a bad later block does not publish earlier blocks from that batch.
- The protocol has no quorum-based peer selection, fork choice, rollback/reorg, common-ancestor discovery, Merkle proofs, snapshot exchange, or validator-finality proof.
- Sync requests are broadcast to connected peers; block responses are individually addressed. There is no request ID, peer scoring, rate limiting, bandwidth quota, or anti-eclipse protection yet.
- The current ledger rewrites its complete JSON history for each committed batch. This is a prototype storage design, not a high-throughput database.
- A matching state root is a consistency check, not a cryptographic proof of consensus finality.

This remains an experimental local-network synchronization feature. Do not use it to secure real assets or expose it as a public production network.
