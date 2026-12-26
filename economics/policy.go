package economics

import "errors"

const PartsPerMillion uint64 = 1_000_000

var (
	ErrInvalidPolicy = errors.New("invalid economic policy")
	ErrInvalidStake = errors.New("invalid validator stake")
	ErrNoEligibleValidators = errors.New("no eligible validators")
	ErrArithmeticOverflow = errors.New("economic arithmetic overflow")
	ErrInvalidReward = errors.New("invalid reward distribution")
	ErrInvalidGovernanceTally = errors.New("invalid governance tally")
	ErrSupplyInvariant = errors.New("economic supply invariant violated")
	ErrMaximumSupplyExceeded = errors.New("maximum token supply exceeded")
	ErrInvalidDoubleSignEvidence = errors.New("invalid double-sign evidence")
	ErrEvidenceAlreadyProcessed = errors.New("double-sign evidence already processed")
)

// Policy contains network-selected economic parameters. Genesis deliberately
// does not hard-code a public token supply or reward schedule.
type Policy struct {
	MaxValidators uint32 `json:"max_validators"`
	MinSelfBond uint64 `json:"min_self_bond"`
	MaxPowerPerValidator uint64 `json:"max_power_per_validator"` // zero means uncapped
	UnbondingBlocks uint64 `json:"unbonding_blocks"`
	SlashDoubleSignPPM uint32 `json:"slash_double_sign_ppm"`
	DoubleSignJailBlocks uint64 `json:"double_sign_jail_blocks"`
	SlashDowntimePPM uint32 `json:"slash_downtime_ppm"`
	SlashBurnPPM uint32 `json:"slash_burn_ppm"`
	BlockReward uint64 `json:"block_reward"`
	CommunityTaxPPM uint32 `json:"community_tax_ppm"`
	MaxCommissionPPM uint32 `json:"max_commission_ppm"`
	MaxSupply uint64 `json:"max_supply"` // required when block rewards are enabled
	GovernanceDeposit uint64 `json:"governance_deposit"` // zero disables governance proposals
	GovernanceVotingBlocks uint64 `json:"governance_voting_blocks"`
	GovernanceQuorumPPM uint32 `json:"governance_quorum_ppm"`
	GovernancePassPPM uint32 `json:"governance_pass_ppm"`
	GovernanceTimelockBlocks uint64 `json:"governance_timelock_blocks"`
}

func (p Policy) Validate(initialSupply uint64) error {
	if p.MaxValidators==0 || p.MaxValidators>10000 || p.MinSelfBond==0 || p.UnbondingBlocks==0 ||
		uint64(p.SlashDoubleSignPPM)>PartsPerMillion || uint64(p.SlashDowntimePPM)>PartsPerMillion || uint64(p.SlashBurnPPM)>PartsPerMillion ||
		uint64(p.CommunityTaxPPM)>PartsPerMillion || uint64(p.MaxCommissionPPM)>PartsPerMillion {
		return ErrInvalidPolicy
	}
	if p.BlockReward>0 && (p.MaxSupply==0 || p.MaxSupply<initialSupply || p.MaxSupply-initialSupply<p.BlockReward) { return ErrInvalidPolicy }
	if p.MaxSupply>0 && p.MaxSupply<initialSupply { return ErrInvalidPolicy }
	if p.GovernanceDeposit==0 {
		if p.GovernanceVotingBlocks!=0 || p.GovernanceQuorumPPM!=0 || p.GovernancePassPPM!=0 || p.GovernanceTimelockBlocks!=0 { return ErrInvalidPolicy }
	} else if p.GovernanceVotingBlocks==0 || p.GovernanceQuorumPPM==0 || p.GovernanceQuorumPPM>uint32(PartsPerMillion) ||
		p.GovernancePassPPM<500000 || p.GovernancePassPPM>uint32(PartsPerMillion) {
		return ErrInvalidPolicy
	}
	return nil
}

// NoIssuancePolicy returns conservative development parameters. Rewards,
// slashing and governance remain disabled until a chain explicitly configures
// their economic terms.
func NoIssuancePolicy() Policy {
	return Policy{MaxValidators:100,MinSelfBond:1,UnbondingBlocks:100}
}
