package economics

import "crypto/ed25519"

// Summary is a deterministic read model of the durable economic state.
type Summary struct {
	Height uint64
	Root string
	TotalBonded uint64
	TotalUnbonding uint64
	CommunityPool uint64
	MintedSupply uint64
	BurnedSupply uint64
	ValidatorCount int
}

// Summary returns aggregate staking and supply compartments from one locked
// snapshot. It never exposes mutable internal maps or key buffers.
func (s *Store) Summary() (Summary, error) {
	staking, _, err := s.Snapshot()
	if err != nil { return Summary{}, err }
	root, err := staking.Root()
	if err != nil { return Summary{}, err }
	bonded, err := staking.TotalBonded()
	if err != nil { return Summary{}, err }
	unbonding, err := staking.TotalUnbonding()
	if err != nil { return Summary{}, err }
	stakes, err := staking.ValidatorStakes()
	if err != nil { return Summary{}, err }
	selected, err := ValidatorSetFromStake(stakes, s.policy)
	if err != nil && err != ErrNoEligibleValidators { return Summary{}, err }
	return Summary{Height: staking.Height, Root: root, TotalBonded: bonded,
		TotalUnbonding: unbonding, CommunityPool: staking.CommunityPool,
		MintedSupply: staking.MintedSupply, BurnedSupply: staking.BurnedSupply,
		ValidatorCount: len(selected)}, nil
}

// ValidatorSet derives the active eligible set from the same durable staking
// snapshot and immutable policy used by block execution.
func (s *Store) ValidatorSet() ([]SelectedValidator, error) {
	staking, _, err := s.Snapshot()
	if err != nil { return nil, err }
	stakes, err := staking.ValidatorStakes()
	if err != nil { return nil, err }
	return ValidatorSetFromStake(stakes, s.policy)
}

// CheckSupply reconciles liquid account balances with bonded, unbonding,
// community-pool and burned compartments against the configured maximum.
func (s *Store) CheckSupply(initialSupply, liquidBalances uint64) error {
	staking, _, err := s.Snapshot()
	if err != nil { return err }
	return staking.CheckSupply(initialSupply, liquidBalances, s.policy.MaxSupply)
}

// Policy returns the immutable policy bound when this store was opened.
func (s *Store) Policy() Policy {
	if s == nil { return Policy{} }
	return s.policy
}

// ValidateValidatorKey is a small helper for callers validating user-supplied
// validator identities before querying or constructing staking operations.
func ValidateValidatorKey(publicKey []byte) error {
	if len(publicKey) != ed25519.PublicKeySize { return ErrInvalidStake }
	return nil
}
