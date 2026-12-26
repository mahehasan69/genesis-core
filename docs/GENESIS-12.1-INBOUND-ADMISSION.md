# Genesis 12.1 — Inbound Peer Admission Hardening

Status: implementation on the feature branch; final CI verification is pending.

## Included

- Mutual TLS 1.3 transport using the Go standard library; both peers present Ed25519 self-signed node certificates.
- TLS certificate public keys must match the Ed25519 peer IDs in the signed P2P hello exchange; TLS is pinned to version 1.3 and server-side client certificates are mandatory.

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

This is a first transport-security layer, not a complete network-security solution. It does not provide outbound dial rate limits, distributed Sybil resistance, trusted validator allowlists, protection against a sufficiently distributed source network, or an independently audited certificate/handshake design. Self-signed certificates authenticate possession of the configured Ed25519 node key; they do not establish real-world identity or permission to join a validator set. Deployments behind a proxy must not trust forwarded address headers; this implementation uses the socket's actual remote address. Do not expose this as full P2P hardening or mainnet readiness.
