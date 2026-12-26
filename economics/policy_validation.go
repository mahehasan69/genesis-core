package economics

// ValidateWithPolicy checks the structural staking invariants and ensures
// every stored validator commission is permitted by this network policy.
func (s State) ValidateWithPolicy(policy Policy)error{
	if err:=policy.Validate(0);err!=nil{return err}
	if err:=s.Validate();err!=nil{return err}
	if err:=s.Governance.ValidateWithPolicy(policy);err!=nil{return err}
	for _,commission:=range s.Commissions{if commission>policy.MaxCommissionPPM{return ErrInvalidStake}}
	return nil
}

// ValidateWithPolicy ensures persisted proposals use the exact network deposit,
// voting duration and activation timelock parameters.
func (g GovernanceState) ValidateWithPolicy(policy Policy)error{
	if err:=policy.Validate(0);err!=nil{return err}
	if err:=g.Validate();err!=nil{return err}
	if len(g.Proposals)>0&&policy.GovernanceDeposit==0{return ErrInvalidGovernanceTally}
	for _,proposal:=range g.Proposals{
		if proposal.Deposit<policy.GovernanceDeposit||proposal.Window.EndHeight-proposal.Window.StartHeight+1!=policy.GovernanceVotingBlocks{return ErrInvalidGovernanceTally}
		if ^uint64(0)-proposal.Window.EndHeight<policy.GovernanceTimelockBlocks||proposal.Window.ActivationHeight!=proposal.Window.EndHeight+policy.GovernanceTimelockBlocks{return ErrInvalidGovernanceTally}
	}
	return nil
}
