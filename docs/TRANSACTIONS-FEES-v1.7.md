# Genesis 1.7 — Versioned Transactions & Fee Architecture

## Transaction versions

- Version 0 is the legacy transaction format. Its signing-byte encoding is unchanged; the legacy Sign method continues to produce this version.
- Version 1 is fee-aware. SignFeeAware signs a domain-separated payload containing the version, fee cap per resource unit, and tip per resource unit, followed by the original sender, recipient, amount, and nonce fields.
- Unsupported versions and inconsistent fee fields are rejected.
- Fee fields on a version-0 transaction must be zero, preventing uncommitted fee metadata from changing its meaning.

This preserves verification of legacy signatures and identifiers when old serialized transactions omit the newly introduced fields (which decode to version zero).

## Fee policy and quotes

FeePolicy defines:
- BaseFeePerUnit: required network fee rate.
- MaxFeePerUnit: optional upper bound on the signed fee cap (zero means no policy cap).
- MaxTipPerUnit: optional upper bound on the signed tip (zero means no policy cap).
- MaxTotalFee: optional maximum total liability for the deterministic resource estimate.
- RequireFeeAware: whether legacy transactions are rejected by admission.

FeeQuote reports deterministic resource units, maximum fee liability, estimated effective fee, and priority component. All multiplication/addition is overflow-checked. The effective fee rate is base fee plus tip and must not exceed the transaction's signed fee cap.

The mempool package exposes RequireFeePolicy as an admission callback adapter. Applications can apply it when creating a pool.

## Deliberately not activated

This milestone does not debit transaction senders, burn fees, credit validators, modify block proposer rewards, or change balances/supply. The current ledger has no fee recipient or reward distribution protocol. Activating fee transfers without defining those rules would create ambiguous consensus economics.

The deterministic quote is an admission/estimation primitive only. Existing block execution continues to accept legacy transactions under its current rules; node operators must explicitly configure fee-aware mempool admission if they want to require version 1 before a future protocol activation.

## Compatibility and limitations

- Existing version-0 signing bytes remain unchanged.
- Version-1 transaction IDs differ because the signed payload includes a domain separator and fee fields.
- Resource estimates are the fixed integer units introduced in v1.6, not measured CPU, a fee market, or a guarantee of final charged fees.
- There is no dynamic base-fee adjustment, replacement-by-fee, fee escrow, refund, burn, validator reward, or economic simulation.
- This is experimental protocol work. Run the complete test suite and review compatibility before adopting it on any network.
