package workflowexecution

func isLegacyFileType(kind string) bool {
	return kind == "TEXT" || kind == "MARKDOWN" || kind == "HTML"
}

// FileOutputDeclarations adapts the execution protocol without mutating a published snapshot.
// The result parser still accepts the original inline protocol for historical runs.
func FileOutputDeclarations(outputs []OutputDeclaration) []OutputDeclaration {
	result := append([]OutputDeclaration(nil), outputs...)
	for i := range result {
		if isLegacyFileType(result[i].Type) || result[i].Type == "FILE" {
			result[i].Type = "FILE"
			result[i].Delivery = "MATERIALS"
			result[i].Presentation = "FILE"
		}
	}
	return result
}
