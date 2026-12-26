# Validator Transition Reliability — v4.15

## Automatic catch-up discovery

`RunPeerMaintenance` now invokes `RetryValidatorTransitionCatchUp` while maintaining authenticated peers. The retry helper broadcasts a bounded transition-history request to connected peers and enforces a ten-second cooldown. The serving peer returns at most 100 proof-carrying transition records in strictly increasing header-height order. Transition records are sparse by design: unchanged validator sets do not require a record for every block. Catch-up accepts gaps between transition heights, but rejects records below the requested start, duplicate heights, and out-of-order records. Each record is verified sequentially against the validator set produced by the previous accepted transition and persisted by the receiving application's transition callback before activation.

## Durable acknowledgement hook

`PersistValidatorTransitionAck(peerID, height, fingerprint)` lets the application persist acknowledgement evidence. The service counts an acknowledgement only after the callback succeeds. If no callback is supplied, acknowledgements remain in-memory only for compatibility; production deployments should configure durable storage and load/reconcile it on startup.

## Validation and limitations

The catch-up path checks transition certificates and validator-set fingerprints; the callback must also reconcile the canonical block/ledger and persist the active set atomically. The ten-second cooldown is a discovery throttle, not a guaranteed delivery timer. The service does not yet schedule per-peer exponential backoff, retain acknowledgements itself, or establish an activation quorum. Peer maintenance must be run by the host application. This remains experimental protocol infrastructure, not a public-launch guarantee.
