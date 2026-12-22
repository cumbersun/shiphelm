package workflowexecution

import "strings"

// Use provenance, not file location: AI-generated local files are still outputs.
func (m DocumentMaterial) ManuallyAdded() bool {
	return m.GatewayFile != nil || m.BrowserFile != nil || m.ManualArtifact != nil || m.SourceType == "BROWSER_FILE" || m.SourceType == "REQUIREMENT_ARTIFACT"
}

// An absent exclusion flag keeps old and newly generated materials selected.
// Input snapshots pin the chosen versions when the next node initializes.
func nextMaterialRefs(materials []DocumentMaterial) []MaterialRef {
	refs := []MaterialRef{}
	for _, m := range materials {
		if !m.ExcludedFromNext && m.SupersededBy == "" {
			refs = append(refs, m.MaterialRef)
		}
	}
	return refs
}

func finalDeliveryDocuments(documents []ReviewDocument) []ReviewDocument {
	result := []ReviewDocument{}
	for _, doc := range documents {
		if outputUsage(OutputDeclaration{Type: doc.Type, Usage: doc.Usage}) == "DELIVERABLE" {
			result = append(result, doc)
		}
	}
	return result
}

// Inline JSON is carried as a reference, never presented as a final document.
func structuredMaterial(out Output, title string, excluded bool) DocumentMaterial {
	run := ""
	if out.SourceRunID != nil {
		run = *out.SourceRunID
	}
	return DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: out.ID, MaterialID: out.ID, ContentVersion: "run:" + run + ":" + out.OutputID}, SourceType: "RUN_INLINE", SourceRunID: run, OutputID: out.OutputID, Type: "TEXT", Title: title, ExcludedFromNext: excluded}
}

func structuredReferenceRun(out Output, ref MaterialRef) string {
	if ref.OutputRecordID != out.ID {
		return ""
	}
	prefix, suffix := "run:", ":"+out.OutputID
	if !strings.HasPrefix(ref.ContentVersion, prefix) || !strings.HasSuffix(ref.ContentVersion, suffix) {
		return ""
	}
	run := strings.TrimSuffix(strings.TrimPrefix(ref.ContentVersion, prefix), suffix)
	if ref.MaterialID != out.ID {
		if _, ok := structuredEntryIndex(out.ID, run, ref.MaterialID); !ok {
			return ""
		}
	}
	return run
}

// Deliverables cannot be opted out; old exclusion flags are ignored.
func outputMaterialRefs(materials []DocumentMaterial, usage string) []MaterialRef {
	if usage != "DELIVERABLE" {
		return nextMaterialRefs(materials)
	}
	refs := []MaterialRef{}
	for _, material := range materials {
		if material.SupersededBy == "" {
			refs = append(refs, material.MaterialRef)
		}
	}
	return refs
}

// Match the editor default for publications created before usage was persisted.
func outputUsage(decl OutputDeclaration) string {
	if decl.Usage != "" {
		return decl.Usage
	}
	switch decl.Type {
	case "FILE", "TEXT", "MARKDOWN", "HTML", "LINK":
		return "DELIVERABLE"
	default:
		return "REFERENCE"
	}
}
