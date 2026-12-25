# Genesis Core Recovery & Fork Analysis v0.8

## Added in this increment

- Stable validator-set fingerprinting over canonical public-key order and voting power.
- Checksummed consensus safety checkpoints with atomic replacement, restrictive file permissions, file sync, and directory sync.
- Recovery validates schema version, checksum, height, lock consistency, and validator-set identity.
- Fork analysis validates both supplied histories, checks common genesis, and reports the common ancestor and divergence height.
- Fork analysis is observational only: it does not select a winning branch, rewrite the block archive, or reorganize state.

## Checkpoint boundary

The round checkpoint stores height, round, validator-set fingerprint, lock, and commit marker. It does not store proposals, vote collections, equivocation evidence, or a complete write-ahead log. The caller must explicitly save after transitions. This is not automatic crash-safe consensus persistence; a production validator needs a transactional WAL and reviewed recovery protocol.

## Fork policy

Genesis currently has no fork-choice rule. Different histories must be reported and held for explicit policy. Do not choose the longest chain or reorganize automatically: proof of valid blocks and a consensus finality rule are required before canonical-chain selection.

## Remaining risks

No dynamic validator membership, authenticated validator transport roles, automatic state sync, common-ancestor block download, chain reorganization, timeout certificates, or formal BFT safety/liveness guarantees. These remain experimental and require adversarial tests and independent review.
