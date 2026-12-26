package economics

// ApplyDoubleSignEvidence applies one verified offence through the durable
// economic store. Duplicate evidence is rejected and never penalized twice.
func (s *Store) ApplyDoubleSignEvidence(evidence DoubleSignEvidence,chainID string,height uint64)(SlashResult,error){
	var result SlashResult
	err:=s.Apply(func(staking State,governance GovernanceState)(State,GovernanceState,error){
		staking.Governance=governance
		advanced,advanceErr:=staking.AdvanceHeight(height);if advanceErr!=nil{return State{},GovernanceState{},advanceErr}
		next,slash,err:=advanced.SlashDoubleSigner(evidence,s.policy,chainID,height)
		if err!=nil{return State{},GovernanceState{},err}
		next.Governance=governance
		result=slash
		return next,governance,nil
	})
	if err!=nil{return SlashResult{},err}
	return result,nil
}
