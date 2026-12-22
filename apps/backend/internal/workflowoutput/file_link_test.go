package workflowoutput

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func fileLinkDeclaration(t *testing.T, kind string, extra map[string]any) Declaration {
	t.Helper()
	value := map[string]any{"id": "result", "type": kind, "name": "交付物", "required": true}
	for key, v := range extra {
		value[key] = v
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var row Declaration
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

func fileLinkResult(t *testing.T, kind string, payload map[string]any) Result {
	t.Helper()
	value := map[string]any{"outputId": "result", "type": kind}
	for key, v := range payload {
		value[key] = v
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var row Result
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	return row
}

func TestFileLinkDeclarationsAcceptOptionalRulesAndDefaultPresentation(t *testing.T) {
	for _, kind := range []string{"FILE", "LINK"} {
		for _, complete := range []bool{false, true} {
			row := fileLinkDeclaration(t, kind, nil)
			if err := ValidateDeclarations([]Declaration{row}, complete); err != nil {
				t.Fatalf("%s optional config: %v", kind, err)
			}
			if PresentationOf(row) != kind || DeliveryOf(row) != map[string]string{"FILE": "MATERIALS", "LINK": "INLINE"}[kind] {
				t.Fatalf("%s default presentation/delivery mismatch", kind)
			}
		}
	}
	for _, format := range []string{"ANY", "PDF", "DOCX", "XLSX", "PPTX", "CSV", "IMAGE", "AUDIO", "VIDEO", "ZIP"} {
		row := fileLinkDeclaration(t, "FILE", map[string]any{"fileConfig": map[string]any{"format": format, "fileNameRule": strings.Repeat("名", 200)}})
		if err := ValidateDeclarations([]Declaration{row}, true); err != nil {
			t.Fatalf("file format %s: %v", format, err)
		}
	}
	row := fileLinkDeclaration(t, "LINK", map[string]any{"linkConfig": map[string]any{"purpose": strings.Repeat("用", 200), "addressRule": strings.Repeat("规", 1000)}})
	if err := ValidateDeclarations([]Declaration{row}, true); err != nil {
		t.Fatal(err)
	}
}

func TestFileLinkDeclarationsRejectMismatchedOrOversizedConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, kind string
		extra      map[string]any
	}{
		{"empty format", "FILE", map[string]any{"fileConfig": map[string]any{"format": ""}}},
		{"unknown format", "FILE", map[string]any{"fileConfig": map[string]any{"format": "EXE"}}},
		{"lowercase format", "FILE", map[string]any{"fileConfig": map[string]any{"format": "pdf"}}},
		{"long filename rule", "FILE", map[string]any{"fileConfig": map[string]any{"fileNameRule": strings.Repeat("名", 201)}}},
		{"long purpose", "LINK", map[string]any{"linkConfig": map[string]any{"purpose": strings.Repeat("用", 201)}}},
		{"long address rule", "LINK", map[string]any{"linkConfig": map[string]any{"addressRule": strings.Repeat("规", 1001)}}},
		{"file with link config", "FILE", map[string]any{"linkConfig": map[string]any{}}},
		{"link with file config", "LINK", map[string]any{"fileConfig": map[string]any{}}},
		{"text with file config", "TEXT", map[string]any{"fileConfig": map[string]any{}}},
		{"text with link config", "TEXT", map[string]any{"linkConfig": map[string]any{}}},
		{"link materials", "LINK", map[string]any{"delivery": "MATERIALS"}},
		{"file document view", "FILE", map[string]any{"presentation": "DOCUMENT"}},
		{"file link view", "FILE", map[string]any{"presentation": "LINK"}},
		{"link file view", "LINK", map[string]any{"presentation": "FILE"}},
		{"text file view", "TEXT", map[string]any{"presentation": "FILE"}},
		{"text link view", "TEXT", map[string]any{"presentation": "LINK"}},
		{"file json schema", "FILE", map[string]any{"jsonSchema": map[string]any{"type": "object"}}},
		{"link context config", "LINK", map[string]any{"contextConfig": map[string]any{"categories": []string{"BUSINESS_RULE"}}}},
		{"file review config", "FILE", map[string]any{"reviewConfig": map[string]any{"sources": []string{"GENERATED"}, "finalSelection": "USER_SELECT"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, complete := range []bool{false, true} {
				if err := ValidateDeclarations([]Declaration{fileLinkDeclaration(t, test.kind, test.extra)}, complete); err == nil {
					t.Fatal("invalid configuration accepted")
				}
			}
		})
	}
}

func TestFileLinkDeclarationsRejectNullAndWrongJSONTypes(t *testing.T) {
	for _, config := range []string{
		`"fileConfig":null`, `"fileConfig":[]`, `"fileConfig":"PDF"`,
		`"fileConfig":{"format":null}`, `"fileConfig":{"format":1}`, `"fileConfig":{"fileNameRule":null}`,
		`"linkConfig":null`, `"linkConfig":[]`, `"linkConfig":true`,
		`"linkConfig":{"purpose":null}`, `"linkConfig":{"addressRule":3}`, `"linkConfig":{"addressRule":null}`,
		`"fileConfig":{"unknown":"x"}`, `"linkConfig":{"unknown":"x"}`,
	} {
		var row Declaration
		if err := json.Unmarshal([]byte(`{"id":"result","type":"FILE","name":"文件",`+config+`}`), &row); err == nil {
			t.Errorf("invalid config decoded silently: %s", config)
		}
	}
}

func TestFileLinkResultsValidateReferencesWithoutEvaluatingRules(t *testing.T) {
	for _, test := range []struct {
		kind           string
		extra, payload map[string]any
	}{
		{"FILE", nil, map[string]any{"file": map[string]any{"fileId": "platform-file-1", "name": "需求说明.pdf"}}},
		{"FILE", map[string]any{"fileConfig": map[string]any{"format": "PDF", "fileNameRule": "[invalid regex ${requirement.id}"}}, map[string]any{"file": map[string]any{"fileId": "platform-file-1", "name": "需求说明.PDF"}}},
		{"LINK", nil, map[string]any{"url": "https://example.invalid/docs/prd?q=1#section"}},
		{"LINK", map[string]any{"linkConfig": map[string]any{"addressRule": "[invalid regex ${requirement.id}"}}, map[string]any{"url": "http://localhost:1234/docs"}},
	} {
		declaration := fileLinkDeclaration(t, test.kind, test.extra)
		result := fileLinkResult(t, test.kind, test.payload)
		matched, err := ValidateResults([]Declaration{declaration}, []Result{result}, nil)
		if err != nil || len(matched) != 1 {
			t.Fatalf("%s matched=%+v err=%v", test.kind, matched, err)
		}
		raw, err := json.Marshal(matched[0])
		if err != nil {
			t.Fatal(err)
		}
		var returned map[string]any
		if err := json.Unmarshal(raw, &returned); err != nil {
			t.Fatal(err)
		}
		for key := range test.payload {
			if !reflect.DeepEqual(returned[key], test.payload[key]) {
				t.Fatalf("changed %s reference in %s", key, raw)
			}
		}
	}
}

func TestFileResultsCheckIdentityNameAndFormat(t *testing.T) {
	for _, test := range []struct{ format, name string }{
		{"PDF", "说明.pdf"}, {"DOCX", "说明.docx"}, {"XLSX", "计划.xlsx"}, {"PPTX", "汇报.pptx"}, {"CSV", "数据.csv"},
		{"IMAGE", "设计.PNG"}, {"IMAGE", "设计.jpeg"}, {"IMAGE", "设计.svg"}, {"IMAGE", "设计.avif"},
		{"AUDIO", "访谈.m4a"}, {"AUDIO", "访谈.flac"}, {"VIDEO", "演示.mp4"}, {"VIDEO", "演示.mkv"}, {"ZIP", "交付.zip"}, {"ANY", "arbitrary-file"},
	} {
		row := fileLinkDeclaration(t, "FILE", map[string]any{"fileConfig": map[string]any{"format": test.format}})
		result := fileLinkResult(t, "FILE", map[string]any{"file": map[string]any{"fileId": "file-1", "name": test.name}})
		if _, err := ValidateResults([]Declaration{row}, []Result{result}, nil); err != nil {
			t.Fatalf("%s %s: %v", test.format, test.name, err)
		}
	}
	for _, test := range []struct{ name, id, filename string }{
		{"missing id", "", "report.pdf"}, {"blank id", " ", "report.pdf"}, {"long id", strings.Repeat("x", 129), "report.pdf"},
		{"id bytes", strings.Repeat("文", 43), "report.pdf"}, {"missing name", "file-1", ""}, {"blank name", "file-1", " "},
		{"long name", "file-1", strings.Repeat("文", 201)}, {"path slash", "file-1", "path/report.pdf"}, {"path backslash", "file-1", `path\report.pdf`},
		{"wrong extension", "file-1", "report.docx"}, {"missing extension", "file-1", "report"},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := fileLinkDeclaration(t, "FILE", map[string]any{"fileConfig": map[string]any{"format": "PDF"}})
			result := fileLinkResult(t, "FILE", map[string]any{"file": map[string]any{"fileId": test.id, "name": test.filename}})
			if _, err := ValidateResults([]Declaration{row}, []Result{result}, nil); err == nil {
				t.Fatal("invalid file accepted")
			}
		})
	}
}

func TestLinkResultsRejectNonHTTPOrNonAbsoluteAddresses(t *testing.T) {
	for _, address := range []string{"", " ", "/docs/prd", "//example.com/docs", "javascript:alert(1)", "data:text/plain,x", "file:///tmp/doc", "ftp://example.com/doc", "https:///missing-host", "https://user:pass@example.com/doc", "https://user@example.com/doc", "https://example.com/\n", "https://example.com/" + strings.Repeat("x", 2048)} {
		row := fileLinkDeclaration(t, "LINK", nil)
		result := fileLinkResult(t, "LINK", map[string]any{"url": address})
		if _, err := ValidateResults([]Declaration{row}, []Result{result}, nil); err == nil {
			t.Errorf("invalid URL accepted: %q", address)
		}
	}
}

func TestFileLinkResultsAcceptLengthBoundaries(t *testing.T) {
	for _, test := range []struct {
		kind    string
		payload map[string]any
	}{
		{"FILE", map[string]any{"file": map[string]any{"fileId": strings.Repeat("x", 128), "name": strings.Repeat("文", 200)}}},
		{"LINK", map[string]any{"url": "https://example.com/" + strings.Repeat("文", 2048-len("https://example.com/"))}},
	} {
		if _, err := ValidateResults([]Declaration{fileLinkDeclaration(t, test.kind, nil)}, []Result{fileLinkResult(t, test.kind, test.payload)}, nil); err != nil {
			t.Fatalf("%s boundary rejected: %v", test.kind, err)
		}
	}
}

func TestFileLinkResultJSONRejectsNullPayloads(t *testing.T) {
	for _, payload := range []string{`"file":null`, `"url":null`} {
		var row Result
		if err := json.Unmarshal([]byte(`{"outputId":"result","type":"TEXT","content":"note",`+payload+`}`), &row); err == nil {
			t.Errorf("null result payload decoded silently: %s", payload)
		}
	}
}

func TestFileLinkResultsRejectMissingAndMixedPayloads(t *testing.T) {
	file := map[string]any{"fileId": "file-1", "name": "report.pdf"}
	for _, test := range []struct {
		name, kind string
		payload    map[string]any
	}{
		{"missing file", "FILE", nil}, {"missing link", "LINK", nil},
		{"file content", "FILE", map[string]any{"file": file, "content": "x"}},
		{"file data", "FILE", map[string]any{"file": file, "data": map[string]any{}}},
		{"file materials", "FILE", map[string]any{"file": file, "materials": []any{}}},
		{"file url", "FILE", map[string]any{"file": file, "url": "https://example.com"}},
		{"link content", "LINK", map[string]any{"url": "https://example.com", "content": "x"}},
		{"link data", "LINK", map[string]any{"url": "https://example.com", "data": map[string]any{}}},
		{"link materials", "LINK", map[string]any{"url": "https://example.com", "materials": []any{}}},
		{"link file", "LINK", map[string]any{"url": "https://example.com", "file": file}},
		{"text file", "TEXT", map[string]any{"content": "x", "file": file}},
		{"text url", "TEXT", map[string]any{"content": "x", "url": "https://example.com"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ValidateResults([]Declaration{fileLinkDeclaration(t, test.kind, nil)}, []Result{fileLinkResult(t, test.kind, test.payload)}, nil); err == nil {
				t.Fatal("invalid mixed/missing result accepted")
			}
		})
	}
}

func TestFileDeclarationAcceptsMaterials(t *testing.T) {
	row := fileLinkDeclaration(t, "FILE", map[string]any{"delivery": "MATERIALS"})
	if err := ValidateDeclarations([]Declaration{row}, true); err != nil {
		t.Fatal(err)
	}
}
