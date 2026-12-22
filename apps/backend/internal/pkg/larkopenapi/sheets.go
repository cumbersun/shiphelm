package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// QuerySpreadsheetSheetsParams 对应飞书「获取工作表」路径参数。
// 文档：https://open.larksuite.com/document/ukTMukTMukTM/uUDN04SN0QjL1QDN/sheets-v3/spreadsheet-sheet/query
type QuerySpreadsheetSheetsParams struct {
	SpreadsheetToken string
}

// SpreadsheetSheetGridProperties 是工作表网格属性投影。
type SpreadsheetSheetGridProperties struct {
	FrozenRowCount    int `json:"frozen_row_count"`
	FrozenColumnCount int `json:"frozen_column_count"`
	RowCount          int `json:"row_count"`
	ColumnCount       int `json:"column_count"`
}

// SpreadsheetSheet 是 Agent / 平台侧使用的工作表投影。
type SpreadsheetSheet struct {
	SheetID        string                          `json:"sheet_id"`
	Title          string                          `json:"title"`
	Index          int                             `json:"index"`
	Hidden         bool                            `json:"hidden"`
	ResourceType   string                          `json:"resource_type,omitempty"`
	GridProperties *SpreadsheetSheetGridProperties `json:"grid_properties,omitempty"`
}

// QuerySpreadsheetSheetsResult 是电子表格下全部工作表列表。
type QuerySpreadsheetSheetsResult struct {
	Sheets []SpreadsheetSheet
}

// QuerySpreadsheetSheets 获取电子表格下所有工作表及其属性。
// 需要应用具备 sheets:spreadsheet 或 sheets:spreadsheet:readonly，且表格对 tenant_access_token 可见。
func (c *Client) QuerySpreadsheetSheets(ctx context.Context, params QuerySpreadsheetSheetsParams) (*QuerySpreadsheetSheetsResult, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	spreadsheetToken := strings.TrimSpace(params.SpreadsheetToken)
	if spreadsheetToken == "" {
		return nil, fmt.Errorf("spreadsheet_token is required")
	}

	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get tenant_access_token: %w", err)
	}

	reqURL := fmt.Sprintf("%s/open-apis/sheets/v3/spreadsheets/%s/sheets/query",
		strings.TrimRight(c.cfg.BaseURL, "/"),
		url.PathEscape(spreadsheetToken),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark query spreadsheet sheets request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("lark query spreadsheet sheets read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lark query spreadsheet sheets status=%d", resp.StatusCode)
	}

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Sheets []SpreadsheetSheet `json:"sheets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("lark query spreadsheet sheets unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] query spreadsheet sheets code=%d",
			result.Code)
		return nil, fmt.Errorf("lark query spreadsheet sheets code=%d", result.Code)
	}

	sheets := result.Data.Sheets
	if sheets == nil {
		sheets = []SpreadsheetSheet{}
	}
	return &QuerySpreadsheetSheetsResult{Sheets: sheets}, nil
}

// ReadSpreadsheetValuesParams 对应飞书「读取单个范围」参数。
// 文档：https://open.larksuite.com/document/server-docs/docs/sheets-v3/data-operation/reading-a-single-range
type ReadSpreadsheetValuesParams struct {
	SpreadsheetToken     string
	Range                string // 含 sheetId 与单元格范围，例如 sxj5ws!A1:D10
	ValueRenderOption    string // ToString / FormattedValue / Formula / UnformattedValue
	DateTimeRenderOption string // FormattedString
	UserIDType           string // open_id / union_id
}

// SpreadsheetValueRange 是单范围值投影。
type SpreadsheetValueRange struct {
	MajorDimension string          `json:"major_dimension,omitempty"`
	Range          string          `json:"range,omitempty"`
	Revision       int             `json:"revision"`
	Values         [][]interface{} `json:"values"`
}

// ReadSpreadsheetValuesResult 是读取单个范围的结果。
type ReadSpreadsheetValuesResult struct {
	Revision         int
	SpreadsheetToken string
	ValueRange       SpreadsheetValueRange
}

// ReadSpreadsheetValues 根据 spreadsheetToken 与 range 读取单个范围的值（上限 10M）。
// 需要应用具备 sheets:spreadsheet 或 sheets:spreadsheet:readonly，且表格对 tenant_access_token 可见。
func (c *Client) ReadSpreadsheetValues(ctx context.Context, params ReadSpreadsheetValuesParams) (*ReadSpreadsheetValuesResult, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	spreadsheetToken := strings.TrimSpace(params.SpreadsheetToken)
	if spreadsheetToken == "" {
		return nil, fmt.Errorf("spreadsheet_token is required")
	}
	rangeSpec := strings.TrimSpace(params.Range)
	if rangeSpec == "" {
		return nil, fmt.Errorf("range is required")
	}

	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get tenant_access_token: %w", err)
	}

	query := url.Values{}
	if opt := strings.TrimSpace(params.ValueRenderOption); opt != "" {
		query.Set("valueRenderOption", opt)
	}
	if opt := strings.TrimSpace(params.DateTimeRenderOption); opt != "" {
		query.Set("dateTimeRenderOption", opt)
	}
	userIDType := strings.TrimSpace(params.UserIDType)
	if userIDType == "" {
		userIDType = c.cfg.DefaultUserIDType
	}
	if userIDType != "" {
		query.Set("user_id_type", userIDType)
	}

	reqURL := fmt.Sprintf("%s/open-apis/sheets/v2/spreadsheets/%s/values/%s",
		strings.TrimRight(c.cfg.BaseURL, "/"),
		url.PathEscape(spreadsheetToken),
		url.PathEscape(rangeSpec),
	)
	if encoded := query.Encode(); encoded != "" {
		reqURL += "?" + encoded
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark read spreadsheet values request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("lark read spreadsheet values read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lark read spreadsheet values status=%d", resp.StatusCode)
	}

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Revision         int    `json:"revision"`
			SpreadsheetToken string `json:"spreadsheetToken"`
			ValueRange       struct {
				MajorDimension string          `json:"majorDimension"`
				Range          string          `json:"range"`
				Revision       int             `json:"revision"`
				Values         [][]interface{} `json:"values"`
			} `json:"valueRange"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("lark read spreadsheet values unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] read spreadsheet values code=%d",
			result.Code)
		return nil, fmt.Errorf("lark read spreadsheet values code=%d", result.Code)
	}

	values := result.Data.ValueRange.Values
	if values == nil {
		values = [][]interface{}{}
	}
	return &ReadSpreadsheetValuesResult{
		Revision:         result.Data.Revision,
		SpreadsheetToken: result.Data.SpreadsheetToken,
		ValueRange: SpreadsheetValueRange{
			MajorDimension: result.Data.ValueRange.MajorDimension,
			Range:          result.Data.ValueRange.Range,
			Revision:       result.Data.ValueRange.Revision,
			Values:         values,
		},
	}, nil
}
