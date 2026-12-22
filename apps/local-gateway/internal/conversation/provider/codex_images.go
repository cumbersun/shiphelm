package provider

// Codex app-server turn/start UserInput union (text | localImage | skill).
func codexTurnInput(input RunInput) []map[string]string {
	items := []map[string]string{}
	if input.Prompt != "" {
		items = append(items, map[string]string{"type": "text", "text": input.Prompt})
	}
	for _, path := range input.ImagePaths {
		items = append(items, map[string]string{"type": "localImage", "path": path})
	}
	for _, skill := range input.Skills {
		items = append(items, map[string]string{"type": "skill", "name": skill.Name, "path": skill.Path})
	}
	return items
}
