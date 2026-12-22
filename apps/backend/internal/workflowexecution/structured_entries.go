package workflowexecution

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Entry identities include the source run, so regeneration cannot reuse an old exclusion.
// Legacy whole-output exclusions remain the default until an individual row is restored.
func structuredMaterials(out Output, title string, snapshot Snapshot) []DocumentMaterial {
	base := structuredMaterial(out, title, snapshot.ExcludedOutputs[out.OutputID])
	list, titleField, _, ok := structuredList(out.DraftValues)
	if !ok {
		return []DocumentMaterial{base}
	}
	materials := []DocumentMaterial{}
	for index, value := range list {
		item, ok := value.(map[string]any)
		if !ok {
			continue
		}
		m := base
		m.EntryIndex = &index
		m.MaterialID = out.ID + ":entry:" + base.SourceRunID + ":" + strconv.Itoa(index)
		if name, ok := item[titleField].(string); ok && name != "" {
			m.Title = name
		}
		if excluded, ok := snapshot.ExcludedEntries[m.MaterialID]; ok {
			m.ExcludedFromNext = excluded
		}
		materials = append(materials, m)
	}
	return materials
}

func structuredList(data Values) ([]any, string, string, bool) {
	display, ok := data["display"].(map[string]any)
	if !ok || display["mode"] != "LIST" {
		return nil, "", "", false
	}
	field, _ := display["listField"].(string)
	title, _ := display["titleField"].(string)
	list, ok := data[field].([]any)
	return list, title, field, ok && field != "" && title != ""
}

func structuredEntryIndex(output, run, material string) (int, bool) {
	prefix := output + ":entry:" + run + ":"
	if !strings.HasPrefix(material, prefix) {
		return 0, false
	}
	raw := strings.TrimPrefix(material, prefix)
	index, err := strconv.Atoi(raw)
	return index, err == nil && index >= 0 && strconv.Itoa(index) == raw
}

func structuredEntryContent(raw json.RawMessage, out Output, ref MaterialRef) (string, error) {
	if ref.MaterialID == out.ID {
		return string(raw), nil
	}
	run := structuredReferenceRun(out, ref)
	index, ok := structuredEntryIndex(out.ID, run, ref.MaterialID)
	var data Values
	if !ok || run == "" || json.Unmarshal(raw, &data) != nil {
		return "", fail(404, "MATERIAL_NOT_FOUND", "历史需求条目不存在")
	}
	list, _, field, ok := structuredList(data)
	if !ok || index >= len(list) {
		return "", fail(404, "MATERIAL_NOT_FOUND", "历史需求条目不存在")
	}
	data[field] = []any{list[index]}
	body, err := json.Marshal(data)
	return string(body), err
}

// Deliver JSON as one complete document; references retain per-entry selection.
func structuredReviewMaterials(out Output, title string, snapshot Snapshot, usage string) []DocumentMaterial {
	if usage != "DELIVERABLE" {
		return structuredMaterials(out, title, snapshot)
	}
	material := structuredMaterial(out, title, false)
	material.Type = "JSON"
	for _, stored := range out.Materials {
		if stored.MaterialRef == material.MaterialRef {
			material.PublishedArtifactID = stored.PublishedArtifactID
		}
	}
	return []DocumentMaterial{material}
}
