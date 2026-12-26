# Genesis 11.0 — Resource and Peer Admission Controls

This batch adds bounded admission at two protocol edges while retaining the existing constructor APIs.

## Mempool resource budgets

- Default per-transaction canonical JSON size: 1 MiB.
- Default aggregate canonical transaction bytes: 64 MiB.
- Default per-sender pending count: 100.
- Default per-sender canonical transaction bytes: 2 MiB.
- Limits are checked for new admissions and when restoring a persisted pool.
- Resource counters are updated only after durable pool writes succeed and released only after included-transaction persistence succeeds.
- `NewWithLimits` and `OpenWithLimits` allow embedding applications to override the defaults; zero/non-positive fields select defaults.
- `ResourceUsage` exposes a read-only accounting snapshot for observability.

The aggregate byte budget is the sum of canonical encoded transaction sizes; it is not a measurement of Go heap overhead or filesystem metadata. The limits are admission safeguards, not a fee-market or per-IP rate limiter.

## P2P admission

- Default authenticated peer capacity: 64 peers per node.
- Default concurrent inbound handshake/connection capacity: 32.
- Inbound sockets beyond the concurrent inbound cap are closed before a handshake goroutine is allocated.
- Authenticated peer registration enforces the peer cap for inbound and outbound connections.
- `NewNodeWithOptions` exposes explicit limits; existing constructors use safe defaults.
- Inbound capacity is clamped to the peer cap if a smaller peer cap is configured.

These controls reduce resource exhaustion but do not provide transport encryption, IP reputation, Sybil resistance, eclipse resistance, per-subnet quotas, or a complete DoS defense. Public-network deployment still requires threat modeling and adversarial load testing.

## Verification added

- Individual transaction byte-limit rejection.
- Aggregate mempool byte-limit rejection and accounting.
- Per-sender quota enforcement and quota release after inclusion.
- Persisted pool rejection when restored state exceeds configured budgets.
- Authenticated peer-cap enforcement.
- Concurrent inbound connection-cap enforcement.

## Remaining launch gates

The node still needs per-IP/subnet admission policy, transport security, robust peer scoring, sustained adversarial load tests, a production-grade transactional storage journal, consensus-controlled fork choice, authenticated remote operator APIs, and independent protocol/cryptographic review. Passing this batch's CI does not certify launch readiness.
