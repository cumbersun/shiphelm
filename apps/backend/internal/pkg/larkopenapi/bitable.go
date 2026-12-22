package larkopenapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
)

// SearchBitableRecordsParams 对应飞书「查询记录」。
// 文档：https://open.larksuite.com/document/uAjLw4CM/ukTMukTMukTM/reference/bitable-v1/app-table-record/search
type SearchBitableRecordsParams struct {
	AppToken           string
	TableID            string
	PageSize           int
	PageToken          string
	UserIDType         string
	ViewID             string
	FieldNames         []string
	Sort               []BitableSort
	Filter             *BitableFilter
	AutomaticFields    bool
	AutomaticFieldsSet bool // 是否显式传入 automatic_fields（区分 false 与未传）
}

// BitableSort 排序条件。
type BitableSort struct {
	FieldName string `json:"field_name"`
	Desc      bool   `json:"desc,omitempty"`
}

// BitableFilter 筛选条件。
type BitableFilter struct {
	Conjunction string             `json:"conjunction"`
	Conditions  []BitableCondition `json:"conditions,omitempty"`
}

// BitableCondition 单条筛选。
type BitableCondition struct {
	FieldName string   `json:"field_name"`
	Operator  string   `json:"operator"`
	Value     []string `json:"value,omitempty"`
}

// BitablePerson 人员投影。
type BitablePerson struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	EnName    string `json:"en_name,omitempty"`
	Email     string `json:"email,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// BitableRecord 单条记录投影。
type BitableRecord struct {
	RecordID         string                 `json:"record_id"`
	Fields           map[string]interface{} `json:"fields"`
	CreatedBy        *BitablePerson         `json:"created_by,omitempty"`
	CreatedTime      *int64                 `json:"created_time,omitempty"`
	LastModifiedBy   *BitablePerson         `json:"last_modified_by,omitempty"`
	LastModifiedTime *int64                 `json:"last_modified_time,omitempty"`
}

// SearchBitableRecordsResult 查询记录结果。
type SearchBitableRecordsResult struct {
	Items     []BitableRecord
	HasMore   bool
	PageToken string
	Total     int
}

const (
	defaultBitableRecordsPageSize = 100
	maxBitableRecordsPageSize     = 500
)

// SearchBitableRecords 查询多维表格数据表中的现有记录（单次最多 500 行）。
// 需要应用具备 base:record:retrieve / bitable:app / bitable:app:readonly 之一。
func (c *Client) SearchBitableRecords(ctx context.Context, params SearchBitableRecordsParams) (*SearchBitableRecordsResult, error) {
	if !c.Ready() {
		return nil, fmt.Errorf("lark open api client not ready")
	}
	appToken := strings.TrimSpace(params.AppToken)
	if appToken == "" {
		return nil, fmt.Errorf("app_token is required")
	}
	tableID := strings.TrimSpace(params.TableID)
	if tableID == "" {
		return nil, fmt.Errorf("table_id is required")
	}

	token, err := c.ensureToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("get tenant_access_token: %w", err)
	}

	pageSize := params.PageSize
	if pageSize <= 0 {
		pageSize = defaultBitableRecordsPageSize
	}
	if pageSize > maxBitableRecordsPageSize {
		pageSize = maxBitableRecordsPageSize
	}

	query := url.Values{}
	query.Set("page_size", strconv.Itoa(pageSize))
	if pageToken := strings.TrimSpace(params.PageToken); pageToken != "" {
		query.Set("page_token", pageToken)
	}
	userIDType := strings.TrimSpace(params.UserIDType)
	if userIDType == "" {
		userIDType = c.cfg.DefaultUserIDType
	}
	if userIDType != "" {
		query.Set("user_id_type", userIDType)
	}

	bodyPayload := map[string]interface{}{}
	if viewID := strings.TrimSpace(params.ViewID); viewID != "" {
		bodyPayload["view_id"] = viewID
	}
	if len(params.FieldNames) > 0 {
		bodyPayload["field_names"] = params.FieldNames
	}
	if len(params.Sort) > 0 {
		bodyPayload["sort"] = params.Sort
	}
	if params.Filter != nil {
		bodyPayload["filter"] = params.Filter
	}
	if params.AutomaticFieldsSet {
		bodyPayload["automatic_fields"] = params.AutomaticFields
	}

	body, err := json.Marshal(bodyPayload)
	if err != nil {
		return nil, fmt.Errorf("lark search bitable records marshal body: %w", err)
	}

	reqURL := fmt.Sprintf("%s/open-apis/bitable/v1/apps/%s/tables/%s/records/search?%s",
		strings.TrimRight(c.cfg.BaseURL, "/"),
		url.PathEscape(appToken),
		url.PathEscape(tableID),
		query.Encode(),
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lark search bitable records request: %w", &larkTransportError{cause: err})
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("lark search bitable records read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("lark search bitable records status=%d", resp.StatusCode)
	}

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Items     []BitableRecord `json:"items"`
			HasMore   bool            `json:"has_more"`
			PageToken string          `json:"page_token"`
			Total     int             `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("lark search bitable records unmarshal: %w", err)
	}
	if result.Code != 0 {
		logx.WithContext(ctx).Errorf("[larkopenapi] search bitable records code=%d table_id=%s",
			result.Code, tableID)
		return nil, fmt.Errorf("lark search bitable records code=%d", result.Code)
	}

	items := result.Data.Items
	if items == nil {
		items = []BitableRecord{}
	}
	for i := range items {
		if items[i].Fields == nil {
			items[i].Fields = map[string]interface{}{}
		}
	}
	return &SearchBitableRecordsResult{
		Items:     items,
		HasMore:   result.Data.HasMore,
		PageToken: result.Data.PageToken,
		Total:     result.Data.Total,
	}, nil
}
