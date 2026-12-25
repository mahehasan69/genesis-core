# Genesis Core Consensus Safety v0.8

**Status: experimental local signer-safety component. Not production BFT.**

## Included

- Validator-local append-only signing journal.
- Records bind chain ID, validator public key, height, round, step, and block hash.
- Journal sync completes before the vote signature is returned.
- Exact retries are allowed; conflicting block choices at the same height/round/step are rejected after restart.
- Corrupt journals and journals belonging to another chain or validator fail closed.
- Journal permissions are restricted to owner read/write where supported.

## Operational requirements

Keep each validator journal on durable storage and back it up without rolling it back. Never share a journal between validators. Do not delete or edit it to clear a conflict. If it is lost, disable signing until an audited recovery procedure establishes safe state. Protect the private key and journal as one security boundary.

## Limitations

This protects only votes produced through SignerGuard. The low-level SignVote function remains available, so validator software must route every signing path through the guard and restrict direct key access. The journal is local and does not persist the full round engine's locks, proposals, votes, commits, or evidence. It does not provide validator-set transitions, timeout certificates, fork choice, reorganization, or formal BFT guarantees.

This is a safety primitive, not a production validator implementation. Independent review and adversarial testing remain mandatory.