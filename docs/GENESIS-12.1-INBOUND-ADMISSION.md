# Genesis 12.1 — Inbound Peer Admission Hardening

Status: implemented on the feature branch; CI evidence is pending.

## Included

- Fixed-window inbound attempt budgets per canonical source IP.
- Network-prefix budgets per IPv4 /24 and IPv6 /64.
- Address parsing uses `net/netip`; IPv4-mapped IPv6 addresses are normalized before counting.
- Admission checks run in the TCP accept loop before a handshake goroutine is allocated.
- The source-counter map has a configurable hard capacity and expired entries are reclaimed under pressure.
- Invalid/non-IP remote address strings are rejected.
- Limits are configurable through `NodeOptions`; defaults are 20 attempts per IP and 128 per subnet per minute, with at most 8,192 tracked source keys.

## Automated coverage added

- Per-IP budget and window reset.
- IPv4 subnet aggregation and separation.
- IPv6 /64 aggregation.
- Malformed source address rejection.
- Bounded source tracking and expired-key reclamation.
- Concurrent attempts cannot exceed the configured per-IP budget.
- Node-level test verifies the limiter runs before inbound handshake admission.

## Important limitations

This is an inbound connection-attempt limiter, not a complete network-security solution. It does not provide encrypted transport, certificate-backed peer identity, outbound dial rate limits, distributed Sybil resistance, or protection against a sufficiently distributed source network. Deployments behind a proxy must not trust forwarded address headers; this implementation uses the socket's actual remote address. Do not expose this as full P2P hardening or mainnet readiness.
