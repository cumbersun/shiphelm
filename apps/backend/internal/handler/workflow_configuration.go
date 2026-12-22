package handler

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Configuration contract: docs/specs/FEAT-5208-workflow-configuration.spec.md.
type workflowSchemaVersion int

type workflowNodeCategory string

const (
	workflowNodeCategoryReview    workflowNodeCategory = "REVIEW"
	workflowNodeCategoryExecution workflowNodeCategory = "EXECUTION"
)

func (category *workflowNodeCategory) UnmarshalJSON(raw []byte) error {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || (value != string(workflowNodeCategoryReview) && value != string(workflowNodeCategoryExecution)) {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "nodeCategory", "workflow nodeCategory must be REVIEW or EXECUTION")
	}
	*category = workflowNodeCategory(value)
	return nil
}

func validateWorkflowNodeCategory(node workflowNodeDTO) error {
	if node.NodeCategory == "" {
		return nil
	}
	if node.NodeCategory != workflowNodeCategoryReview && node.NodeCategory != workflowNodeCategoryExecution {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "nodeCategory", "workflow nodeCategory must be REVIEW or EXECUTION")
	}
	if node.Type != "agent" {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "nodeCategory", "nodeCategory belongs to workflow business nodes")
	}
	if node.NodeCategory == workflowNodeCategoryExecution {
		if node.OutputType == "FORM" {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputType", "execution nodes do not support FORM output")
		}
		for _, outputType := range node.OutputTypes {
			if outputType == "FORM" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputTypes", "execution nodes do not support FORM output")
			}
		}
		for _, output := range node.Outputs {
			if output.Type == "FORM" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputs", "execution nodes do not support FORM output")
			}
		}
		return nil
	}
	if node.OutputTypes != nil {
		if len(node.OutputTypes) != 1 || node.OutputTypes[0] != "FORM" {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputTypes", "review nodes require only FORM output")
		}
		if node.OutputType != "" && node.OutputType != "FORM" {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputType", "review nodes require only FORM output")
		}
	} else if node.OutputType != "FORM" {
		return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "outputType", "review nodes require FORM output")
	}
	return nil
}

func (version *workflowSchemaVersion) UnmarshalJSON(raw []byte) error {
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "schemaVersion", "workflow schemaVersion must be 1 or 2")
	}
	if value != 1 && value != 2 {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "schemaVersion", "unsupported workflow schemaVersion")
	}
	*version = workflowSchemaVersion(value)
	return nil
}

type workflowSkillBindingDTO struct {
	ID      string `json:"id"`
	SkillID string `json:"skillId"`
}

type workflowAgentCapabilitiesDTO struct {
	Skills []workflowSkillBindingDTO `json:"skills"`
}

type workflowAgentConfigurationDTO struct {
	ID                 string                        `json:"id"`
	Name               string                        `json:"name"`
	Description        string                        `json:"description"`
	Instruction        string                        `json:"instruction,omitempty"`
	SourceAgentID      string                        `json:"sourceAgentId,omitempty"`
	SourceAgentVersion string                        `json:"sourceAgentVersion,omitempty"`
	Capabilities       *workflowAgentCapabilitiesDTO `json:"capabilities"`
}

type workflowNodeCapabilitiesDTO struct {
	Skills []workflowSkillBindingDTO       `json:"skills"`
	Agents []workflowAgentConfigurationDTO `json:"agents"`
}

func validateWorkflowConfiguration(graph workflowGraphDTO, publishing bool) error {
	if graph.SchemaVersion != 0 && graph.SchemaVersion != 1 && graph.SchemaVersion != 2 {
		return newWorkflowValidationError(workflowValidationInvalidGraph, "", "schemaVersion", "unsupported workflow schemaVersion")
	}
	for _, node := range graph.Nodes {
		if err := validateWorkflowNodeCategory(node); err != nil {
			return err
		}
	}
	if graph.SchemaVersion != 2 {
		for _, node := range graph.Nodes {
			if node.Capabilities != nil {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "schemaVersion", "capabilities require workflow schemaVersion 2")
			}
		}
		return nil
	}
	ids := make(map[string]bool)
	claimID := func(nodeID, field, id string) error {
		id = strings.TrimSpace(id)
		if id == "" || ids[id] {
			return newWorkflowValidationError(workflowValidationInvalidGraph, nodeID, field, "configuration id must be nonempty and unique in graph")
		}
		ids[id] = true
		return nil
	}
	for _, node := range graph.Nodes {
		if err := claimID(node.ID, "id", node.ID); err != nil {
			return err
		}
	}
	validateSkills := func(nodeID, path string, bindings []workflowSkillBindingDTO) error {
		if bindings == nil {
			return newWorkflowValidationError(workflowValidationInvalidGraph, nodeID, path, "skills must be an array")
		}
		for index, binding := range bindings {
			field := fmt.Sprintf("%s[%d]", path, index)
			if err := claimID(nodeID, field+".id", binding.ID); err != nil {
				return err
			}
			if strings.TrimSpace(binding.SkillID) == "" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, nodeID, field+".skillId", "Skill reference is required")
			}
		}
		return nil
	}
	for _, node := range graph.Nodes {
		for _, legacy := range []struct{ field, value string }{
			{"agentId", node.AgentID}, {"agentVersion", node.AgentVersion}, {"agentScopeType", node.AgentScopeType},
		} {
			if strings.TrimSpace(legacy.value) != "" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, legacy.field, "V2 must not mix legacy Agent configuration")
			}
		}
		if node.AgentReadOnly {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "agentReadOnly", "V2 must not mix legacy Agent configuration")
		}
		if len(node.SkillIDs) > 0 {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "skillIds", "V2 must not mix legacy Skill configuration")
		}
		if node.Type != "agent" {
			if node.Capabilities != nil {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "capabilities", "capabilities belong to Agent configuration nodes")
			}
			continue
		}
		if node.Capabilities == nil {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "capabilities", "capabilities are required")
		}
		if err := validateSkills(node.ID, "capabilities.skills", node.Capabilities.Skills); err != nil {
			return err
		}
		if node.Capabilities.Agents == nil {
			return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, "capabilities.agents", "agents must be an array")
		}
		for index, agent := range node.Capabilities.Agents {
			path := fmt.Sprintf("capabilities.agents[%d]", index)
			if err := claimID(node.ID, path+".id", agent.ID); err != nil {
				return err
			}
			if publishing && strings.TrimSpace(agent.Name) == "" {
				return newWorkflowValidationError(workflowValidationIncompleteNode, node.ID, path+".name", "Agent configuration name is required for publishing")
			}
			if strings.TrimSpace(agent.SourceAgentVersion) != "" && strings.TrimSpace(agent.SourceAgentID) == "" {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, path+".sourceAgentVersion", "source version requires a source Agent")
			}
			if agent.Capabilities == nil {
				return newWorkflowValidationError(workflowValidationInvalidGraph, node.ID, path+".capabilities", "Agent capabilities are required")
			}
			if err := validateSkills(node.ID, path+".capabilities.skills", agent.Capabilities.Skills); err != nil {
				return err
			}
		}
	}
	return nil
}

type workflowAssetReference struct {
	NodeID, Field, Version string
	CurrentVersion         bool
}

type workflowDependencyReferences struct {
	Agents   map[string][]workflowAssetReference
	Skills   map[string][]workflowAssetReference
	AgentIDs []string
	SkillIDs []string
}

func workflowConfigurationReferences(graph workflowGraphDTO) (workflowDependencyReferences, error) {
	refs := workflowDependencyReferences{Agents: map[string][]workflowAssetReference{}, Skills: map[string][]workflowAssetReference{}}
	addAgent := func(id string, ref workflowAssetReference) {
		if id = strings.TrimSpace(id); id != "" {
			if len(refs.Agents[id]) == 0 {
				refs.AgentIDs = append(refs.AgentIDs, id)
			}
			refs.Agents[id] = append(refs.Agents[id], ref)
		}
	}
	addSkill := func(id string, ref workflowAssetReference) error {
		if id = strings.TrimSpace(id); id == "" {
			return newWorkflowValidationError(workflowValidationUnavailableSkill, ref.NodeID, ref.Field, "Skill is unavailable")
		}
		if len(refs.Skills[id]) == 0 {
			refs.SkillIDs = append(refs.SkillIDs, id)
		}
		refs.Skills[id] = append(refs.Skills[id], ref)
		return nil
	}
	for _, node := range graph.Nodes {
		if graph.SchemaVersion != 2 {
			addAgent(node.AgentID, workflowAssetReference{NodeID: node.ID, Field: "agentId", Version: node.AgentVersion, CurrentVersion: true})
			for _, skillID := range node.SkillIDs {
				if err := addSkill(skillID, workflowAssetReference{NodeID: node.ID, Field: "skillIds"}); err != nil {
					return refs, err
				}
			}
			continue
		}
		if node.Capabilities == nil {
			continue
		}
		for index, binding := range node.Capabilities.Skills {
			if err := addSkill(binding.SkillID, workflowAssetReference{NodeID: node.ID, Field: fmt.Sprintf("capabilities.skills[%d].skillId", index)}); err != nil {
				return refs, err
			}
		}
		for index, agent := range node.Capabilities.Agents {
			path := fmt.Sprintf("capabilities.agents[%d]", index)
			addAgent(agent.SourceAgentID, workflowAssetReference{NodeID: node.ID, Field: path + ".sourceAgentId"})
			if agent.Capabilities != nil {
				for skillIndex, binding := range agent.Capabilities.Skills {
					if err := addSkill(binding.SkillID, workflowAssetReference{NodeID: node.ID, Field: fmt.Sprintf("%s.capabilities.skills[%d].skillId", path, skillIndex)}); err != nil {
						return refs, err
					}
				}
			}
		}
	}
	return refs, nil
}
