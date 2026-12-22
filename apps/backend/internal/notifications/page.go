package notifications

import "errors"

// SnapshotPage advances in the original snapshot, even when access is revoked.
// Only current, authorized content with the same event version is displayed.
// Edited text is refreshed; newer events wait for an explicit inbox refresh.
func SnapshotPage(saved, live []Group, offset, size int) ([]Group, int, int, error) {
	if offset < 0 || offset > len(saved) || size < 1 {
		return nil, 0, 0, errors.New("分页位置无效")
	}
	current := make(map[string]Group, len(live))
	for _, g := range live {
		current[g.ID] = g
	}
	end, total := min(offset+size, len(saved)), 0
	page := []Group{}
	for i, old := range saved {
		g, ok := current[old.ID]
		if !ok || g.Version != old.Version {
			continue
		}
		total++
		if i >= offset && i < end {
			page = append(page, g)
		}
	}
	next := 0
	if end < len(saved) {
		next = end
	}
	return page, total, next, nil
}
