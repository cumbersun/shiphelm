package larkopenapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestQuerySpreadsheetSheetsReturnsSheets(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/open-apis/auth/v3/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-test","expire":7200}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/open-apis/sheets/v3/spreadsheets/shtcn123/sheets/query"):
			if got := r.Header.Get("Authorization"); got != "Bearer t-test" {
				t.Fatalf("Authorization = %q", got)
			}
			_, _ = w.Write([]byte(`{
				"code":0,
				"msg":"success",
				"data":{
					"sheets":[{
						"sheet_id":"sxj5ws",
						"title":"Sheet1",
						"index":0,
						"hidden":false,
						"resource_type":"sheet",
						"grid_properties":{
							"frozen_row_count":1,
							"frozen_column_count":0,
							"row_count":200,
							"column_count":20
						}
					}]
				}
			}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{
		Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret",
	})
	result, err := client.QuerySpreadsheetSheets(context.Background(), QuerySpreadsheetSheetsParams{
		SpreadsheetToken: "shtcn123",
	})
	if err != nil {
		t.Fatalf("QuerySpreadsheetSheets() error = %v", err)
	}
	if len(result.Sheets) != 1 {
		t.Fatalf("sheets len = %d", len(result.Sheets))
	}
	sheet := result.Sheets[0]
	if sheet.SheetID != "sxj5ws" || sheet.Title != "Sheet1" || sheet.Index != 0 || sheet.Hidden {
		t.Fatalf("sheet = %+v", sheet)
	}
	if sheet.GridProperties == nil || sheet.GridProperties.RowCount != 200 || sheet.GridProperties.ColumnCount != 20 {
		t.Fatalf("grid = %+v", sheet.GridProperties)
	}
}

func TestQuerySpreadsheetSheetsRejectsMissingToken(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{Enabled: true, BaseURL: "https://example.test", AppID: "a", AppSecret: "s"})
	if _, err := client.QuerySpreadsheetSheets(context.Background(), QuerySpreadsheetSheetsParams{}); err == nil {
		t.Fatal("expected error for empty spreadsheet_token")
	}
}

func TestQuerySpreadsheetSheetsNotReady(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{})
	if _, err := client.QuerySpreadsheetSheets(context.Background(), QuerySpreadsheetSheetsParams{SpreadsheetToken: "x"}); err == nil {
		t.Fatal("expected not ready error")
	}
}

func TestReadSpreadsheetValuesReturnsRange(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/open-apis/auth/v3/tenant_access_token/internal"):
			_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"t-test","expire":7200}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/open-apis/sheets/v2/spreadsheets/shtcn123/values/"):
			if got := r.Header.Get("Authorization"); got != "Bearer t-test" {
				t.Fatalf("Authorization = %q", got)
			}
			if !strings.Contains(r.URL.Path, "sxj5ws") {
				t.Fatalf("path missing sheet range: %s", r.URL.Path)
			}
			if r.URL.Query().Get("valueRenderOption") != "ToString" {
				t.Fatalf("valueRenderOption = %q", r.URL.Query().Get("valueRenderOption"))
			}
			if r.URL.Query().Get("dateTimeRenderOption") != "FormattedString" {
				t.Fatalf("dateTimeRenderOption = %q", r.URL.Query().Get("dateTimeRenderOption"))
			}
			_, _ = w.Write([]byte(`{
				"code":0,
				"msg":"Success",
				"data":{
					"revision":3,
					"spreadsheetToken":"shtcn123",
					"valueRange":{
						"majorDimension":"ROWS",
						"range":"sxj5ws!A1:B2",
						"revision":3,
						"values":[["name","age"],["alice","18"]]
					}
				}
			}`))
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(server.Close)

	client := NewClient(Config{
		Enabled: true, BaseURL: server.URL, AppID: "app", AppSecret: "secret",
	})
	result, err := client.ReadSpreadsheetValues(context.Background(), ReadSpreadsheetValuesParams{
		SpreadsheetToken:     "shtcn123",
		Range:                "sxj5ws!A1:B2",
		ValueRenderOption:    "ToString",
		DateTimeRenderOption: "FormattedString",
	})
	if err != nil {
		t.Fatalf("ReadSpreadsheetValues() error = %v", err)
	}
	if result.Revision != 3 || result.SpreadsheetToken != "shtcn123" {
		t.Fatalf("result = %+v", result)
	}
	if result.ValueRange.Range != "sxj5ws!A1:B2" || result.ValueRange.MajorDimension != "ROWS" {
		t.Fatalf("valueRange = %+v", result.ValueRange)
	}
	if len(result.ValueRange.Values) != 2 || len(result.ValueRange.Values[0]) != 2 {
		t.Fatalf("values = %+v", result.ValueRange.Values)
	}
	if result.ValueRange.Values[0][0] != "name" || result.ValueRange.Values[1][0] != "alice" {
		t.Fatalf("values content = %+v", result.ValueRange.Values)
	}
}

func TestReadSpreadsheetValuesRejectsMissingParams(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{Enabled: true, BaseURL: "https://example.test", AppID: "a", AppSecret: "s"})
	if _, err := client.ReadSpreadsheetValues(context.Background(), ReadSpreadsheetValuesParams{}); err == nil {
		t.Fatal("expected error for empty params")
	}
	if _, err := client.ReadSpreadsheetValues(context.Background(), ReadSpreadsheetValuesParams{SpreadsheetToken: "sht"}); err == nil {
		t.Fatal("expected error for empty range")
	}
}

func TestReadSpreadsheetValuesNotReady(t *testing.T) {
	t.Parallel()
	client := NewClient(Config{})
	if _, err := client.ReadSpreadsheetValues(context.Background(), ReadSpreadsheetValuesParams{
		SpreadsheetToken: "x", Range: "A1:B2",
	}); err == nil {
		t.Fatal("expected not ready error")
	}
}
