package logic

import "gateai_aicp/apps/backend/internal/types"

// Member writes retain their business transaction, but do not compute
// pool eligibility. Weekly batch freezing reads the committed roles and tasks.
func (l *LifecycleAPILogic) withRequirementMemberMutation(id string, mutate func(*LifecycleAPILogic) error) error {
	apply := func(tx *LifecycleAPILogic) error {
		if err := mutate(tx); err != nil {
			return err
		}
		return nil
	}
	// Agent watcher writes already run inside the Agent action transaction.
	// Reusing it also keeps the final audit and after-commit callbacks atomic.
	if l.afterCommit != nil {
		return apply(l)
	}
	return l.withSharedWebhookTransaction(apply)
}
func (l *LifecycleAPILogic) AddRequirementMember(id string, req *types.AddLifecycleRequirementMemberRequest) (*types.LifecycleRequirementMemberCreateResponse, error) {
	var result *types.LifecycleRequirementMemberCreateResponse
	err := l.withRequirementMemberMutation(id, func(tx *LifecycleAPILogic) error {
		var err error
		result, err = tx.addRequirementMemberInTx(id, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (l *LifecycleAPILogic) PatchRequirementMembers(id string, req *types.PatchLifecycleRequirementMembersRequest) (*types.LifecycleProjectRoleGroup, error) {
	var result *types.LifecycleProjectRoleGroup
	err := l.withRequirementMemberMutation(id, func(tx *LifecycleAPILogic) error {
		var err error
		result, err = tx.patchRequirementMembersInTx(id, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
func (l *LifecycleAPILogic) DeleteRequirementMember(id, userID, memberType, roleKey string) error {
	return l.withRequirementMemberMutation(id, func(tx *LifecycleAPILogic) error {
		return tx.deleteRequirementMemberInTx(id, userID, memberType, roleKey)
	})
}
