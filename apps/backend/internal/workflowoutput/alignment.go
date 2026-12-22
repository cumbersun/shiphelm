package workflowoutput

import (
	"fmt"
	"strings"
)

// Material describes one version of a generated or referenced document.
// FileID is an opaque platform resource reference; structural validation does not
// authorize reading it, prove its existence, execute it or mark it final.
type LocalFileReference struct {
	RelativePath string `json:"relativePath"`
	Evidence     struct {
		Kind string `json:"kind"`
	} `json:"evidence"`
}
type Material struct {
	MaterialDetails
	Title              string              `json:"title,omitempty"`
	LocalFileRef       *LocalFileReference `json:"localFileRef,omitempty"`
	ArtifactID         string              `json:"artifactId"`
	Version            int                 `json:"version"`
	Name               string              `json:"name"`
	Type               string              `json:"type"`
	Source             string              `json:"source"`
	Content            *string             `json:"content,omitempty"`
	FileID             string              `json:"fileId,omitempty"`
	Category           string              `json:"category,omitempty"`
	Reason             string              `json:"reason,omitempty"`
	VerificationStatus string              `json:"verificationStatus,omitempty"`
}

// StepGate is independent of output validation. Business handlers must enforce
// the current assignee, explicit action, current revision and business rules.
type StepGate struct {
	ClassifyDocuments   *bool  `json:"classifyDocuments,omitempty"`
	AllowEmptyDocuments bool   `json:"allowEmptyDocuments,omitempty"`
	AffectDownstream    bool   `json:"affectDownstream,omitempty"`
	Mode                string `json:"mode"`
	ActionLabel         string `json:"actionLabel"`
	Action              string `json:"action,omitempty"`
}

func ValidateStepGate(gate *StepGate, complete bool) error {
	if gate == nil {
		return nil
	}
	if gate.Action != "" && !ValidAction(gate.Action) {
		return fmt.Errorf("unsupported business confirmation action")
	}
	if gate.Mode != "USER_CONFIRM" {
		return fmt.Errorf("step gate requires USER_CONFIRM")
	}
	if len([]rune(gate.ActionLabel)) > 80 || (complete && strings.TrimSpace(gate.ActionLabel) == "") {
		return fmt.Errorf("step confirmation label is required and limited to 80 characters")
	}
	return nil
}
func DeliveryOf(row Declaration) string {
	if row.Delivery == "" {
		if row.Type == "FILE" {
			return "MATERIALS"
		}
		return "INLINE"
	}
	return row.Delivery
}
func PresentationOf(row Declaration) string {
	if row.Presentation != "" {
		return row.Presentation
	}
	switch row.Type {
	case "JSON":
		return "STRUCTURED"
	case "FORM":
		return "FORM"
	case "FILE", "LINK":
		return row.Type
	default:
		return "DOCUMENT"
	}
}
func validatePresentation(row Declaration) error {
	if err := validateFileLinkConfig(row); err != nil {
		return err
	}
	if err := validateListConfig(row); err != nil {
		return err
	}
	delivery, view := DeliveryOf(row), PresentationOf(row)
	if delivery != "INLINE" && delivery != "MATERIALS" {
		return fmt.Errorf("invalid output delivery")
	}
	switch view {
	case "DOCUMENT":
		if row.Type != "TEXT" && row.Type != "MARKDOWN" && row.Type != "HTML" {
			return fmt.Errorf("document presentation requires text, Markdown or HTML")
		}
	case "STRUCTURED":
		if row.Type != "JSON" || delivery != "INLINE" {
			return fmt.Errorf("structured presentation requires inline JSON")
		}
	case "FORM":
		if row.Type != "FORM" || delivery != "INLINE" {
			return fmt.Errorf("form presentation requires inline FORM")
		}
	case "FILE":
		// Explicit INLINE remains readable for historical published declarations.
		if row.Type != "FILE" {
			return fmt.Errorf("file presentation requires FILE")
		}
	case "LINK":
		if row.Type != view || delivery != "INLINE" {
			return fmt.Errorf("%s presentation requires inline %s", view, view)
		}
	case "CONTEXT_LIST", "REVIEW_MATERIALS":
		if row.Type != "JSON" || delivery != "MATERIALS" {
			return fmt.Errorf("material list presentation requires JSON with material delivery")
		}
	default:
		return fmt.Errorf("unsupported output presentation")
	}
	return nil
}
func validateMaterials(declaration Declaration, materials []Material) error {
	if materials == nil || len(materials) > 100 || (declaration.Required && len(materials) == 0) {
		return fmt.Errorf("output %s requires a material list (1-100 for required outputs)", declaration.ID)
	}
	seen := map[string]bool{}
	for _, material := range materials {
		if err := ValidateMaterialDetails(material.MaterialDetails); err != nil {
			return err
		}
		if strings.TrimSpace(material.ArtifactID) == "" || len(material.ArtifactID) > 128 || material.Version < 1 || strings.TrimSpace(material.Name) == "" || len([]rune(material.Name)) > 200 {
			return fmt.Errorf("invalid material identity, version or name")
		}
		if err := validateMaterialMetadata(declaration, material); err != nil {
			return err
		}
		key := fmt.Sprintf("%s\x00%d", material.ArtifactID, material.Version)
		if seen[key] {
			return fmt.Errorf("duplicate material version")
		}
		seen[key] = true
		if material.Source != "GENERATED" && material.Source != "CONTEXT" {
			return fmt.Errorf("invalid material source")
		}
		if PresentationOf(declaration) == "CONTEXT_LIST" && material.Source != "CONTEXT" {
			return fmt.Errorf("context list requires context materials")
		}
		if material.Type != "TEXT" && material.Type != "MARKDOWN" && material.Type != "HTML" {
			return fmt.Errorf("unsupported document format")
		}
		if PresentationOf(declaration) == "DOCUMENT" && material.Type != declaration.Type {
			return fmt.Errorf("material format must match document declaration")
		}
		if material.Content != nil {
			if strings.TrimSpace(*material.Content) == "" || material.FileID != "" {
				return fmt.Errorf("material requires content or fileId, exclusively")
			}
		} else if strings.TrimSpace(material.FileID) == "" || len(material.FileID) > 128 {
			return fmt.Errorf("material requires content or fileId")
		}
	}
	return nil
}
