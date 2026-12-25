# Validator Driver Height Handoff — Genesis 4.10

Genesis 4.10 adds `Driver.OpenNextHeight`, a guarded local handoff from a committed height to the next height under a newly authorized validator set.

The handoff requires:

1. The current durable driver has committed the exact transition block.
2. The caller's canonical ledger height/hash exactly match that commit.
3. The transition header hash verifies and commits the proposed next validator-set fingerprint.
4. The current set's strict weighted commit certificate verifies for that exact chain, height, and block hash.
5. The transition's previous-set fingerprint matches the current set, the next-set fingerprint matches the header, and activation is exactly `header.Height + 1`.
6. The supplied next-height driver configuration uses that exact next set, same chain ID, exact activation height, a new engine-state path, and a private key belonging to the next set.

The method returns a new durable driver. It does not mutate or close the old driver; the application must switch to the returned driver only after success and close the old one when safe. Each validator should use its own signer journal. If a validator changes keys, it must use a journal belonging to the new key; reusing a journal tied to another public key is rejected during recovery.

This is a local application lifecycle helper. It does not itself coordinate a network-wide height change, distribute new validator keys, or define staking/governance/slashing/rewards. The transition still needs to be included in the committed block and independently verified by all participants.
