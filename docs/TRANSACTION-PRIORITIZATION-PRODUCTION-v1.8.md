# Transaction Prioritization & Block Production v1.8

Genesis 1.8 adds deterministic transaction selection and an explicit candidate-block production boundary.

## Mempool selection

`Pool.SelectCandidates` snapshots pending entries and orders available transactions by fee tip per resource unit (descending), then transaction ID (ascending). Legacy transactions have zero tip. Each sender's transactions are only eligible in contiguous nonce order: selecting nonce N makes N+1 eligible on the next selection pass. A nonce gap, invalid signature, fee-policy rejection, insufficient balance, or arithmetic failure blocks later transactions from that sender for the candidate.

Selection simulates balances and nonces against the caller-provided account snapshot. It enforces optional maximum transaction count, total resource units, and canonical JSON transaction bytes. It does not mutate the pool, reserve balances, charge fees, or remove included transactions. The caller removes included transactions only after canonical application.

## Candidate block production

`core.BlockProducer` reads the current ledger height and parent block, validates each transaction against a simulated account view, enforces sequential nonces, fee policy, duplicate prevention, timestamp monotonicity, and configured count/resource/byte limits, then calculates the block hash.

Production is deliberately non-committing. It returns a candidate block; consensus must decide whether it is committed, and the application must then call the ledger's ApplyBlock. The caller supplies the timestamp. Nodes must use the protocol's agreed timestamp rules; local wall-clock choice is not a consensus rule.

## Execution correctness fixes

Canonical ledger execution rejects nonce gaps and replays. Genesis 1.9 additionally enforces non-negative, non-regressing timestamps and guards chain-height/nonce overflow at the canonical ledger boundary. Persistent block cloning preserves transaction version, fee cap, and tip fields, preventing fee-aware signatures from being damaged during persistence/recovery. See [State Transition & Execution Hardening v1.9](STATE-TRANSITION-HARDENING-v1.9.md).

## Scope and limitations

- Fee tips affect mempool ordering only; fees are still not deducted, burned, or paid to validators.
- This is a deterministic local selection policy, not a complete market-based fee mechanism.
- The selector uses a caller-provided account snapshot; callers must refresh it after commits.
- No automatic reorg, replacement-by-fee, fee reservation, validator reward accounting, or distributed block proposer election is included.
- Candidate block production does not replace BFT consensus or independently authorize a block.
