package review

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"html"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	qualityMaxImages      = 20
	qualityMaxImageBytes  = 5 << 20
	qualityMaxImagesBytes = 20 << 20
	qualityMaxImageSide   = 2048
	qualityMaxImagePixels = 16_000_000
	qualityMaxDocxEntries = 2048
	qualityMaxDocxBytes   = 96 << 20
)

var (
	docxParagraphPattern = regexp.MustCompile(`(?s)<w:p(?:\s[^>]*)?>.*?</w:p>`)
	docxTextPattern      = regexp.MustCompile(`(?s)<w:t(?:\s[^>]*)?>(.*?)</w:t>`)
	docxStylePattern     = regexp.MustCompile(`<w:pStyle[^>]*w:val="([^"]+)"`)
	docxListPattern      = regexp.MustCompile(`<w:numPr(?:\s|>)`)
	docxTablePattern     = regexp.MustCompile(`(?s)<w:tbl(?:\s[^>]*)?>.*?</w:tbl>`)
	docxRowPattern       = regexp.MustCompile(`(?s)<w:tr(?:\s[^>]*)?>.*?</w:tr>`)
	docxCellPattern      = regexp.MustCompile(`(?s)<w:tc(?:\s[^>]*)?>.*?</w:tc>`)
	docxImagePattern     = regexp.MustCompile(`r:embed="([^"]+)"`)
)

type docxRelationships struct {
	Items []struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
		Type   string `xml:"Type,attr"`
	} `xml:"Relationship"`
}

func NormalizeQualityFormat(format, fileName, mimeType string) string {
	value := strings.ToLower(strings.TrimSpace(format))
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	switch {
	case value == "markdown" || value == "md" || ext == ".md" || strings.Contains(strings.ToLower(mimeType), "markdown"):
		return "md"
	default:
		return ""
	}
}

func ExtractQualityDocument(format string, body []byte) (string, error) {
	snapshot, err := ExtractQualityDocumentSnapshot(format, body)
	if err != nil {
		return "", err
	}
	return snapshot.Text, nil
}

func ExtractQualityDocumentSnapshot(format string, body []byte) (QualityDocumentSnapshot, error) {
	var snapshot QualityDocumentSnapshot
	if len(body) > QualityMaxDocumentBytes {
		return snapshot, fmt.Errorf("document exceeds %d bytes", QualityMaxDocumentBytes)
	}
	var err error
	switch format {
	case "md":
		snapshot.Text = strings.TrimSpace(string(body))
	case "docx":
		snapshot, err = extractDocxSnapshot(body)
		if err != nil {
			return snapshot, err
		}
	default:
		return snapshot, fmt.Errorf("unsupported document format")
	}
	if len([]rune(snapshot.Text)) > QualityMaxPromptChars {
		return snapshot, fmt.Errorf("document text exceeds %d characters", QualityMaxPromptChars)
	}
	digest := sha256.Sum256([]byte(snapshot.Text))
	snapshot.Hash = "sha256:" + hex.EncodeToString(digest[:])
	if snapshot.Images == nil {
		snapshot.Images = []QualityMultimodalImage{}
	}
	if snapshot.Warnings == nil {
		snapshot.Warnings = []string{}
	}
	return snapshot, nil
}

func ApplyQualityChanges(format string, body []byte, finding QualityFinding, changes []QualityPatchChange) ([]byte, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("patch has no changes")
	}
	for _, change := range changes {
		if change.LocationIndex < 0 || change.LocationIndex >= len(finding.Locations) {
			return nil, fmt.Errorf("change %s location does not exist", change.ChangeID)
		}
	}
	switch format {
	case "md":
		return applyMarkdownChanges(body, finding, changes)
	case "docx":
		return applyDocxChanges(body, changes)
	default:
		return nil, fmt.Errorf("unsupported document format")
	}
}

type markdownHeadingRange struct {
	level      int
	title      string
	path       []string
	lineStart  int
	titleStart int
	titleEnd   int
	sectionEnd int
}

type resolvedMarkdownChange struct {
	change     QualityPatchChange
	order      int
	start      int
	end        int
	newContent string
	insert     bool
}

func applyMarkdownChanges(body []byte, finding QualityFinding, changes []QualityPatchChange) ([]byte, error) {
	text := string(body)
	originalHeadingCounts := markdownHeadingPathCounts(text)
	items := make([]resolvedMarkdownChange, 0, len(changes))
	for index, change := range changes {
		item, err := resolveMarkdownChange(text, finding, change, index)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			if markdownChangesConflict(items[i], items[j]) {
				return nil, fmt.Errorf("patch changes overlap")
			}
		}
	}
	// Apply from the end of the document. Changes sharing one insertion point
	// are applied in reverse input order so their final document order remains
	// the same as the AI plan order.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].start == items[j].start {
			return items[i].order > items[j].order
		}
		return items[i].start > items[j].start
	})
	for _, item := range items {
		change := item.change
		switch change.Action {
		case QualityPatchReplace:
			text = text[:item.start] + item.newContent + text[item.end:]
		case QualityPatchDelete:
			text = text[:item.start] + text[item.end:]
		case QualityPatchInsertBefore:
			text = insertMarkdownContent(text, item.start, item.newContent)
		case QualityPatchInsertAfter:
			text = insertMarkdownContent(text, item.end, item.newContent)
		default:
			return nil, fmt.Errorf("change %s has unsupported action", change.ChangeID)
		}
	}
	for path, count := range markdownHeadingPathCounts(text) {
		if count > 1 && count > originalHeadingCounts[path] {
			return nil, fmt.Errorf("patch creates duplicate markdown heading path %q", strings.ReplaceAll(path, "\x1f", " > "))
		}
	}
	return []byte(text), nil
}

func resolveMarkdownChange(text string, finding QualityFinding, change QualityPatchChange, order int) (resolvedMarkdownChange, error) {
	item := resolvedMarkdownChange{change: change, order: order}
	if change.LocationIndex < 0 || change.LocationIndex >= len(finding.Locations) {
		return item, fmt.Errorf("change %s location does not exist", change.ChangeID)
	}
	location := finding.Locations[change.LocationIndex]
	start, end, heading, err := resolveMarkdownLocation(text, location, change.ExpectedTargetText)
	if err != nil {
		return item, fmt.Errorf("change %s: %w", change.ChangeID, err)
	}
	if change.NewContent != nil {
		item.newContent = strings.TrimSpace(*change.NewContent)
	}
	switch change.Action {
	case QualityPatchInsertBefore:
		item.insert = true
		item.start, item.end = start, start
		if heading != nil && location.Quote == nil {
			item.start, item.end = heading.lineStart, heading.lineStart
		}
	case QualityPatchInsertAfter:
		item.insert = true
		item.start, item.end = end, end
		if heading != nil && location.Quote == nil {
			// A heading location represents its complete section. Appending at the
			// section boundary lets later findings targeting the same section keep
			// their click/plan order instead of being inserted in reverse.
			item.start, item.end = heading.sectionEnd, heading.sectionEnd
			item.newContent = trimRepeatedAnchorHeading(item.newContent, heading.title)
		}
	case QualityPatchReplace, QualityPatchDelete:
		item.start, item.end = start, end
	default:
		return item, fmt.Errorf("change %s has unsupported action", change.ChangeID)
	}
	if change.Action != QualityPatchDelete && strings.TrimSpace(item.newContent) == "" {
		return item, fmt.Errorf("change %s content is empty after heading normalization", change.ChangeID)
	}
	return item, nil
}

func resolveMarkdownLocation(text string, location QualityLocation, expected string) (int, int, *markdownHeadingRange, error) {
	var scopedHeading *markdownHeadingRange
	scopeStart, scopeEnd := 0, len(text)
	if len(location.HeadingPath) > 0 {
		heading, err := findMarkdownHeadingByPath(text, location.HeadingPath)
		if err != nil {
			return 0, 0, nil, err
		}
		scopedHeading = heading
		scopeStart, scopeEnd = heading.lineStart, heading.sectionEnd
	}
	if location.Quote != nil && strings.TrimSpace(*location.Quote) != "" {
		quote := *location.Quote
		if expected != quote {
			return 0, 0, scopedHeading, fmt.Errorf("target no longer matches its location quote")
		}
		searchStart, searchEnd := scopeStart, scopeEnd
		if location.Occurrence != nil {
			// occurrence is defined against the full source snapshot (and is also
			// used that way by the preview locator). Keep that stable, then use the
			// heading path as an additional containment guard.
			searchStart, searchEnd = 0, len(text)
		}
		start, err := findMarkdownOccurrence(text, quote, searchStart, searchEnd, location.Occurrence)
		if err != nil {
			return 0, 0, scopedHeading, err
		}
		if start < scopeStart || start+len(quote) > scopeEnd {
			return 0, 0, scopedHeading, fmt.Errorf("target occurrence is outside its heading path")
		}
		return start, start + len(quote), scopedHeading, nil
	}
	if scopedHeading == nil {
		return 0, 0, nil, fmt.Errorf("target has no stable markdown location")
	}
	if qualityNormalizeMarkdownHeading(expected) != qualityNormalizeMarkdownHeading(scopedHeading.title) {
		return 0, 0, scopedHeading, fmt.Errorf("target no longer matches heading path")
	}
	return scopedHeading.titleStart, scopedHeading.titleEnd, scopedHeading, nil
}

// ValidateQualityWorkingLocations validates editor-rebased anchors against the
// exact Markdown body that will become the next working artifact. These
// anchors are mutable navigation hints and never replace the immutable AI
// round locations.
func ValidateQualityWorkingLocations(text string, locations []QualityRebasedLocation, originalLocationCount int) error {
	seen := make(map[int]struct{}, len(locations))
	for _, rebased := range locations {
		if rebased.LocationIndex < 0 || rebased.LocationIndex >= originalLocationCount {
			return fmt.Errorf("location index %d is outside finding locations", rebased.LocationIndex)
		}
		if _, exists := seen[rebased.LocationIndex]; exists {
			return fmt.Errorf("location index %d is duplicated", rebased.LocationIndex)
		}
		seen[rebased.LocationIndex] = struct{}{}
		location := rebased.Location
		if location.Kind != "exact" || location.Quote == nil || strings.TrimSpace(*location.Quote) == "" {
			return fmt.Errorf("rebased location %d requires an exact quote", rebased.LocationIndex)
		}
		if location.Confidence != "high" {
			return fmt.Errorf("rebased location %d must have high confidence", rebased.LocationIndex)
		}
		if _, _, _, err := resolveMarkdownLocation(text, location, *location.Quote); err != nil {
			return fmt.Errorf("rebased location %d is invalid: %w", rebased.LocationIndex, err)
		}
	}
	return nil
}

func findMarkdownOccurrence(text, target string, scopeStart, scopeEnd int, occurrence *int) (int, error) {
	if target == "" || scopeStart < 0 || scopeEnd > len(text) || scopeStart > scopeEnd {
		return 0, fmt.Errorf("target has an invalid search range")
	}
	matches := make([]int, 0, 1)
	for offset := scopeStart; offset <= scopeEnd-len(target); {
		index := strings.Index(text[offset:scopeEnd], target)
		if index < 0 {
			break
		}
		absolute := offset + index
		matches = append(matches, absolute)
		offset = absolute + len(target)
	}
	if occurrence != nil {
		if *occurrence < 1 || *occurrence > len(matches) {
			return 0, fmt.Errorf("target occurrence %d matched %d times", *occurrence, len(matches))
		}
		return matches[*occurrence-1], nil
	}
	if len(matches) != 1 {
		return 0, fmt.Errorf("target matched %d times in its markdown location", len(matches))
	}
	return matches[0], nil
}

func markdownChangesConflict(left, right resolvedMarkdownChange) bool {
	if left.insert && right.insert {
		return false
	}
	if left.insert {
		return left.start >= right.start && left.start <= right.end
	}
	if right.insert {
		return right.start >= left.start && right.start <= left.end
	}
	return left.start < right.end && right.start < left.end
}

func insertMarkdownContent(text string, position int, content string) string {
	content = strings.TrimSpace(content)
	left, right := text[:position], text[position:]
	before := ""
	if left != "" && !strings.HasSuffix(left, "\n\n") {
		if strings.HasSuffix(left, "\n") {
			before = "\n"
		} else {
			before = "\n\n"
		}
	}
	after := ""
	if right != "" && !strings.HasPrefix(right, "\n\n") {
		if strings.HasPrefix(right, "\n") {
			after = "\n"
		} else {
			after = "\n\n"
		}
	}
	return left + before + content + after + right
}

func trimRepeatedAnchorHeading(content, anchorTitle string) string {
	content = strings.TrimSpace(content)
	lineEnd := strings.IndexByte(content, '\n')
	firstLine := content
	if lineEnd >= 0 {
		firstLine = content[:lineEnd]
	}
	_, title, _, _, ok := parseMarkdownATXHeading(firstLine)
	if !ok || qualityNormalizeMarkdownHeading(title) != qualityNormalizeMarkdownHeading(anchorTitle) {
		return content
	}
	if lineEnd < 0 {
		return ""
	}
	return strings.TrimSpace(content[lineEnd+1:])
}

func findMarkdownHeadingByPath(text string, requested []string) (*markdownHeadingRange, error) {
	headings := parseMarkdownHeadings(text)
	matches := make([]markdownHeadingRange, 0, 1)
	for _, heading := range headings {
		if markdownHeadingPathMatches(heading.path, requested) {
			matches = append(matches, heading)
		}
	}
	if len(matches) != 1 {
		return nil, fmt.Errorf("heading path %q matched %d times", strings.Join(requested, " > "), len(matches))
	}
	return &matches[0], nil
}

func markdownHeadingPathMatches(actual, requested []string) bool {
	if len(requested) == 0 || len(requested) > len(actual) {
		return false
	}
	offset := len(actual) - len(requested)
	for index := range requested {
		if qualityNormalizeMarkdownHeading(actual[offset+index]) != qualityNormalizeMarkdownHeading(requested[index]) {
			return false
		}
	}
	return true
}

func markdownHeadingPathCounts(text string) map[string]int {
	counts := make(map[string]int)
	for _, heading := range parseMarkdownHeadings(text) {
		parts := make([]string, len(heading.path))
		for index, value := range heading.path {
			parts[index] = qualityNormalizeMarkdownHeading(value)
		}
		counts[strings.Join(parts, "\x1f")]++
	}
	return counts
}

func parseMarkdownHeadings(text string) []markdownHeadingRange {
	headings := make([]markdownHeadingRange, 0)
	stack := make([]markdownHeadingRange, 0, 6)
	inFence := false
	fenceCharacter := byte(0)
	fenceLength := 0
	for offset := 0; offset < len(text); {
		lineStart := offset
		lineEnd := strings.IndexByte(text[offset:], '\n')
		if lineEnd < 0 {
			lineEnd = len(text)
			offset = len(text)
		} else {
			lineEnd += lineStart
			offset = lineEnd + 1
		}
		line := strings.TrimSuffix(text[lineStart:lineEnd], "\r")
		if marker, length, fence := markdownFence(line); fence {
			if !inFence {
				inFence, fenceCharacter, fenceLength = true, marker, length
			} else if marker == fenceCharacter && length >= fenceLength {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		level, title, relativeStart, relativeEnd, ok := parseMarkdownATXHeading(line)
		if !ok {
			continue
		}
		for len(stack) > 0 && stack[len(stack)-1].level >= level {
			stack = stack[:len(stack)-1]
		}
		path := make([]string, 0, len(stack)+1)
		for _, parent := range stack {
			path = append(path, parent.title)
		}
		path = append(path, title)
		heading := markdownHeadingRange{
			level: level, title: title, path: path, lineStart: lineStart,
			titleStart: lineStart + relativeStart, titleEnd: lineStart + relativeEnd, sectionEnd: len(text),
		}
		headings = append(headings, heading)
		stack = append(stack, heading)
	}
	for index := range headings {
		for next := index + 1; next < len(headings); next++ {
			if headings[next].level <= headings[index].level {
				headings[index].sectionEnd = headings[next].lineStart
				break
			}
		}
	}
	return headings
}

func parseMarkdownATXHeading(line string) (int, string, int, int, bool) {
	leading := len(line) - len(strings.TrimLeft(line, " "))
	if leading > 3 || leading >= len(line) || line[leading] != '#' {
		return 0, "", 0, 0, false
	}
	level := 0
	for leading+level < len(line) && line[leading+level] == '#' && level < 6 {
		level++
	}
	if level == 0 || leading+level < len(line) && line[leading+level] != ' ' && line[leading+level] != '\t' {
		return 0, "", 0, 0, false
	}
	start := leading + level
	for start < len(line) && (line[start] == ' ' || line[start] == '\t') {
		start++
	}
	end := len(strings.TrimRight(line, " \t"))
	closing := end
	for closing > start && line[closing-1] == '#' {
		closing--
	}
	if closing < end && closing > start && (line[closing-1] == ' ' || line[closing-1] == '\t') {
		end = len(strings.TrimRight(line[:closing], " \t"))
	}
	if end <= start {
		return 0, "", 0, 0, false
	}
	title := line[start:end]
	return level, title, start, end, true
}

func markdownFence(line string) (byte, int, bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || trimmed[0] != '`' && trimmed[0] != '~' {
		return 0, 0, false
	}
	length := 0
	for length < len(trimmed) && trimmed[length] == trimmed[0] {
		length++
	}
	return trimmed[0], length, length >= 3
}

func extractDocxSnapshot(body []byte) (QualityDocumentSnapshot, error) {
	var snapshot QualityDocumentSnapshot
	document, entries, err := readDocxEntries(body)
	if err != nil {
		return snapshot, err
	}
	relTargets := parseDocxImageRelationships(entries["word/_rels/document.xml.rels"])
	imageIDs := map[string]string{}
	imageBytesTotal := 0
	imageBlocks := make([]struct {
		start int
		line  string
	}, 0)
	for _, location := range docxParagraphPattern.FindAllStringIndex(document, -1) {
		paragraph := document[location[0]:location[1]]
		for _, match := range docxImagePattern.FindAllStringSubmatch(paragraph, -1) {
			if len(match) != 2 {
				continue
			}
			rid := match[1]
			label, exists := imageIDs[rid]
			if !exists {
				label = fmt.Sprintf("PRD_IMAGE_%03d", len(imageIDs)+1)
				imageIDs[rid] = label
				imageItem := QualityMultimodalImage{ID: label, Skipped: "图片数量超过限制"}
				if len(imageIDs) <= qualityMaxImages {
					imageItem = buildQualityImage(label, relTargets[rid], entries)
					if imageItem.Skipped == "" && imageBytesTotal+len(imageItem.Data) > qualityMaxImagesBytes {
						imageItem.Skipped = "图片总大小超过限制"
						imageItem.Data = nil
					}
					if imageItem.Skipped == "" {
						imageBytesTotal += len(imageItem.Data)
					}
				}
				snapshot.Images = append(snapshot.Images, imageItem)
			}
			imageBlocks = append(imageBlocks, struct {
				start int
				line  string
			}{start: location[0], line: "[" + label + "]"})
		}
	}

	tableLocations := docxTablePattern.FindAllStringIndex(document, -1)
	type block struct {
		start int
		lines []string
	}
	blocks := make([]block, 0)
	for _, location := range docxParagraphPattern.FindAllStringIndex(document, -1) {
		insideTable := false
		for _, table := range tableLocations {
			if location[0] >= table[0] && location[1] <= table[1] {
				insideTable = true
				break
			}
		}
		if insideTable {
			continue
		}
		paragraph := document[location[0]:location[1]]
		text := docxParagraphText(paragraph)
		if strings.TrimSpace(text) == "" {
			continue
		}
		prefix := ""
		if match := docxStylePattern.FindStringSubmatch(paragraph); len(match) == 2 {
			style := strings.ToLower(match[1])
			if strings.HasPrefix(style, "heading") {
				level := strings.TrimPrefix(style, "heading")
				if level >= "1" && level <= "6" {
					prefix = strings.Repeat("#", int(level[0]-'0')) + " "
				}
			}
		}
		if prefix == "" && docxListPattern.MatchString(paragraph) {
			prefix = "- "
		}
		blocks = append(blocks, block{start: location[0], lines: []string{prefix + text}})
	}
	for _, location := range tableLocations {
		table := document[location[0]:location[1]]
		rows := make([][]string, 0)
		for _, row := range docxRowPattern.FindAllString(table, -1) {
			cells := make([]string, 0)
			for _, cell := range docxCellPattern.FindAllString(row, -1) {
				value := strings.TrimSpace(docxParagraphText(cell))
				cells = append(cells, strings.ReplaceAll(value, "|", `\|`))
			}
			if len(cells) > 0 {
				rows = append(rows, cells)
			}
		}
		if len(rows) > 0 {
			width := len(rows[0])
			lines := []string{"| " + strings.Join(rows[0], " | ") + " |"}
			separator := make([]string, width)
			for i := range separator {
				separator[i] = "---"
			}
			lines = append(lines, "| "+strings.Join(separator, " | ")+" |")
			for _, row := range rows[1:] {
				lines = append(lines, "| "+strings.Join(row, " | ")+" |")
			}
			blocks = append(blocks, block{start: location[0], lines: lines})
		}
	}
	for _, item := range imageBlocks {
		blocks = append(blocks, block{start: item.start, lines: []string{item.line}})
	}
	sort.SliceStable(blocks, func(i, j int) bool { return blocks[i].start < blocks[j].start })
	lines := make([]string, 0, len(blocks))
	for _, item := range blocks {
		lines = append(lines, item.lines...)
	}
	snapshot.Text = strings.TrimSpace(strings.Join(lines, "\n"))
	for i := range snapshot.Images {
		image := &snapshot.Images[i]
		if image.Skipped != "" {
			snapshot.Warnings = append(snapshot.Warnings, image.ID+" 已跳过："+image.Skipped)
		}
	}
	return snapshot, nil
}

func parseDocxImageRelationships(body []byte) map[string]string {
	result := map[string]string{}
	if len(body) == 0 {
		return result
	}
	var relationships docxRelationships
	if xml.Unmarshal(body, &relationships) != nil {
		return result
	}
	for _, item := range relationships.Items {
		if strings.Contains(item.Type, "/image") {
			result[item.ID] = path.Clean(path.Join("word", item.Target))
		}
	}
	return result
}

func buildQualityImage(label, target string, entries map[string][]byte) QualityMultimodalImage {
	imageItem := QualityMultimodalImage{ID: label}
	data := entries[target]
	if target == "" || len(data) == 0 {
		imageItem.Skipped = "DOCX 图片资源缺失"
		return imageItem
	}
	ext := strings.ToLower(filepath.Ext(target))
	imageItem.MIMEType = mime.TypeByExtension(ext)
	if imageItem.MIMEType == "" {
		imageItem.MIMEType = map[string]string{".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp"}[ext]
	}
	if imageItem.MIMEType == "" {
		imageItem.Skipped = "不支持的图片格式"
		return imageItem
	}
	if len(data) > qualityMaxImageBytes {
		imageItem.Skipped = "单图超过大小限制"
		return imageItem
	}
	prepared, mimeType, err := compressQualityImage(data, imageItem.MIMEType)
	if err != nil {
		imageItem.Skipped = err.Error()
		return imageItem
	}
	imageItem.Data, imageItem.MIMEType = prepared, mimeType
	return imageItem
}

func compressQualityImage(data []byte, mimeType string) ([]byte, string, error) {
	if mimeType == "image/webp" {
		return data, mimeType, nil
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("图片解码失败")
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > qualityMaxImagePixels || config.Height > qualityMaxImagePixels || int64(config.Width)*int64(config.Height) > qualityMaxImagePixels {
		return nil, "", fmt.Errorf("图片像素超过限制")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("图片解码失败")
	}
	bounds := decoded.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, "", fmt.Errorf("图片尺寸无效")
	}
	if width > qualityMaxImageSide || height > qualityMaxImageSide {
		ratio := mathMin(float64(qualityMaxImageSide)/float64(width), float64(qualityMaxImageSide)/float64(height))
		decoded = resizeNearest(decoded, max(1, int(float64(width)*ratio)), max(1, int(float64(height)*ratio)))
	}
	var output bytes.Buffer
	if err := jpeg.Encode(&output, decoded, &jpeg.Options{Quality: 82}); err != nil {
		return nil, "", fmt.Errorf("图片压缩失败")
	}
	if output.Len() > qualityMaxImageBytes {
		return nil, "", fmt.Errorf("压缩后单图仍超过大小限制")
	}
	return output.Bytes(), "image/jpeg", nil
}

func resizeNearest(source image.Image, width, height int) image.Image {
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	bounds := source.Bounds()
	for y := 0; y < height; y++ {
		sy := bounds.Min.Y + y*bounds.Dy()/height
		for x := 0; x < width; x++ {
			sx := bounds.Min.X + x*bounds.Dx()/width
			target.Set(x, y, source.At(sx, sy))
		}
	}
	return target
}

func mathMin(left, right float64) float64 {
	if left < right {
		return left
	}
	return right
}

func applyDocxChanges(body []byte, changes []QualityPatchChange) ([]byte, error) {
	document, entries, err := readDocxEntries(body)
	if err != nil {
		return nil, err
	}
	type resolved struct {
		change           QualityPatchChange
		start, end       int
		paragraph, plain string
	}
	items := make([]resolved, 0, len(changes))
	locations := docxParagraphPattern.FindAllStringIndex(document, -1)
	for _, change := range changes {
		matches := make([]resolved, 0, 1)
		for _, loc := range locations {
			paragraph := document[loc[0]:loc[1]]
			plain := docxParagraphText(paragraph)
			if strings.Contains(plain, change.ExpectedTargetText) {
				matches = append(matches, resolved{change: change, start: loc[0], end: loc[1], paragraph: paragraph, plain: plain})
			}
		}
		if len(matches) != 1 || strings.Count(matches[0].plain, change.ExpectedTargetText) != 1 {
			return nil, fmt.Errorf("change %s target matched %d DOCX paragraphs", change.ChangeID, len(matches))
		}
		items = append(items, matches[0])
	}
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			if items[i].start == items[j].start {
				return nil, fmt.Errorf("patch changes overlap in one DOCX paragraph")
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].start > items[j].start })
	for _, item := range items {
		change := item.change
		newContent := ""
		if change.NewContent != nil {
			newContent = *change.NewContent
		}
		switch change.Action {
		case QualityPatchInsertBefore, QualityPatchInsertAfter:
			inserted := `<w:p><w:r><w:t xml:space="preserve">` + xmlEscape(newContent) + `</w:t></w:r></w:p>`
			if change.Action == QualityPatchInsertBefore {
				document = document[:item.start] + inserted + document[item.start:]
			} else {
				document = document[:item.end] + inserted + document[item.end:]
			}
		case QualityPatchReplace, QualityPatchDelete:
			replacement := newContent
			if change.Action == QualityPatchDelete {
				replacement = ""
			}
			nextPlain := strings.Replace(item.plain, change.ExpectedTargetText, replacement, 1)
			rebuilt, rebuildErr := replaceDocxParagraphText(item.paragraph, nextPlain)
			if rebuildErr != nil {
				return nil, rebuildErr
			}
			document = document[:item.start] + rebuilt + document[item.end:]
		default:
			return nil, fmt.Errorf("change %s has unsupported action", change.ChangeID)
		}
	}
	entries["word/document.xml"] = []byte(document)
	return writeDocxEntries(entries)
}

func replaceDocxParagraphText(paragraph, value string) (string, error) {
	textLocs := docxTextPattern.FindAllStringSubmatchIndex(paragraph, -1)
	if len(textLocs) == 0 {
		return "", fmt.Errorf("DOCX paragraph has no writable text nodes")
	}
	var rebuilt strings.Builder
	cursor := 0
	for i, textLoc := range textLocs {
		rebuilt.WriteString(paragraph[cursor:textLoc[2]])
		if i == 0 {
			rebuilt.WriteString(xmlEscape(value))
		}
		rebuilt.WriteString(paragraph[textLoc[3]:textLoc[1]])
		cursor = textLoc[1]
	}
	rebuilt.WriteString(paragraph[cursor:])
	return rebuilt.String(), nil
}

func readDocxEntries(body []byte) (string, map[string][]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return "", nil, fmt.Errorf("invalid DOCX: %w", err)
	}
	if len(reader.File) > qualityMaxDocxEntries {
		return "", nil, fmt.Errorf("DOCX contains too many entries")
	}
	entries := make(map[string][]byte, len(reader.File))
	var total uint64
	for _, file := range reader.File {
		if file.UncompressedSize64 > QualityMaxDocumentBytes {
			return "", nil, fmt.Errorf("DOCX entry is too large")
		}
		total += file.UncompressedSize64
		if total > qualityMaxDocxBytes {
			return "", nil, fmt.Errorf("DOCX expanded content is too large")
		}
		rc, err := file.Open()
		if err != nil {
			return "", nil, err
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, QualityMaxDocumentBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return "", nil, readErr
		}
		if len(data) > QualityMaxDocumentBytes {
			return "", nil, fmt.Errorf("DOCX entry is too large")
		}
		entries[file.Name] = data
	}
	document, ok := entries["word/document.xml"]
	if !ok {
		return "", nil, fmt.Errorf("DOCX word/document.xml is missing")
	}
	return string(document), entries, nil
}

func writeDocxEntries(entries map[string][]byte) ([]byte, error) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		entry, err := writer.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(entries[name]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func docxParagraphText(paragraph string) string {
	matches := docxTextPattern.FindAllStringSubmatch(paragraph, -1)
	var out strings.Builder
	for _, match := range matches {
		if len(match) == 2 {
			out.WriteString(html.UnescapeString(match[1]))
		}
	}
	return out.String()
}

func xmlEscape(value string) string {
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(value))
	return out.String()
}

// Keep the standard decoders registered for image.Decode.
var _ = gif.GIF{}
var _ = png.Encoder{}
