package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/transflow"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

type transflowRelationPath struct {
	RequirementID string `path:"id"`
	OrderID       string `path:"orderId"`
}

type transflowRequirementPath struct {
	RequirementID string `path:"id"`
}

const (
	transflowObjectRequirements = "requirements"
	transflowObjectBugs         = "bugs"
	// skipTranslationOrderRequirementCheck 仅用于本地联调 C2；测通后改回 false。
	skipTranslationOrderRequirementCheck = false
)

func parseTransflowObjectType(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case transflowObjectRequirements, "requirement":
		return transflowObjectRequirements, true
	case transflowObjectBugs, "bug":
		return transflowObjectBugs, true
	default:
		return "", false
	}
}

func parseTransflowSourceQuery(r *http.Request) (string, string, bool) {
	objectType, ok := parseTransflowObjectType(r.URL.Query().Get("type"))
	if !ok {
		return "", "", false
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if !transflow.ValidIdentifier(id, 128) {
		return "", "", false
	}
	return objectType, id, true
}

func ListTranslationOrdersHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, true) {
			return
		}
		var path transflowRequirementPath
		if err := httpx.ParsePath(r, &path); err != nil || !transflow.ValidIdentifier(path.RequirementID, 128) {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "requirementId is required")
			return
		}
		// TODO: 本地联调暂时跳过需求可读/存在校验，测通 C2 出站后再打开。
		if !skipTranslationOrderRequirementCheck {
			if !ensureTransflowRequirementAccess(w, r, svcCtx, path.RequirementID, false) {
				return
			}
			if _, err := svcCtx.RequirementsModel.FindOne(r.Context(), path.RequirementID); err != nil {
				if errors.Is(err, model.ErrNotFound) {
					lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "REQUIREMENT_NOT_FOUND", "requirement not found")
					return
				}
				lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load requirement failed")
				return
			}
		}
		page, pageSize, ok := parseTransflowPage(r)
		if !ok {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "page must be >= 1 and pageSize must be 1..100")
			return
		}
		started := time.Now()
		result, err := svcCtx.TransflowClient.List(r.Context(), path.RequirementID, page, pageSize)
		if err != nil {
			logTransflowOperation(r, "", "LIST", path.RequirementID, "", started, "", err)
			writeTransflowClientError(w, r, err)
			return
		}
		for _, item := range result.Items {
			warnUnknownTransflowStatus(r.Context(), item.Status.Code, item.OrderID)
		}
		logTransflowOperation(r, "", "LIST", path.RequirementID, "", started, "", nil)
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func LinkTranslationOrderHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return translationRelationOperationHandler(svcCtx, transflow.OperationLink)
}

func UnlinkTranslationOrderHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return translationRelationOperationHandler(svcCtx, transflow.OperationUnlink)
}

func translationRelationOperationHandler(svcCtx *svc.ServiceContext, operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, true) {
			return
		}
		var path transflowRelationPath
		if err := httpx.ParsePath(r, &path); err != nil || !transflow.ValidIdentifier(path.RequirementID, 128) {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "requirementId and orderId are required")
			return
		}
		if !transflow.ValidOrderID(path.OrderID) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "ORDER_NOT_FOUND", transflowTranslationOrderIDError)
			return
		}
		if !ensureTransflowRequirementAccess(w, r, svcCtx, path.RequirementID, true) {
			return
		}
		requirement, err := svcCtx.RequirementsModel.FindOne(r.Context(), path.RequirementID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "REQUIREMENT_NOT_FOUND", "requirement not found")
				return
			}
			lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load requirement failed")
			return
		}
		if operation == transflow.OperationLink && !requirement.RequiresTranslation {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusConflict, "TRANSLATION_NOT_REQUIRED", "requirement does not require translation")
			return
		}
		requestID := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if requestID == "" {
			requestID = uuid.NewString()
		} else if !transflow.ValidIdentifier(requestID, 64) {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "X-Request-Id is invalid")
			return
		}
		if _, err := svcCtx.TranslationStore.Prewrite(r.Context(), path.RequirementID, path.OrderID, operation, requestID, time.Now()); err != nil {
			if errors.Is(err, transflow.ErrOperationInProgress) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusConflict, "OPERATION_IN_PROGRESS", err.Error())
				return
			}
			lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "translation operation prewrite failed")
			return
		}

		started := time.Now()
		operationPayload := []byte{}
		var result transflow.RelationResult
		if operation == transflow.OperationLink {
			requirementURL := transflowRequirementURL(r, path.RequirementID)
			operationPayload, _ = json.Marshal(map[string]string{"requirementUrl": requirementURL})
			result, err = svcCtx.TransflowClient.Link(r.Context(), path.OrderID, requirementURL)
		} else {
			result, err = svcCtx.TransflowClient.Unlink(r.Context(), path.OrderID)
		}
		operationHash := sha256.Sum256(operationPayload)
		payloadHash := "sha256:" + hex.EncodeToString(operationHash[:])
		if err != nil {
			if definitiveTransflowFailure(err) {
				if clearErr := svcCtx.TranslationStore.ClearDefinitiveFailure(r.Context(), path.RequirementID, path.OrderID, requestID); clearErr != nil {
					logx.WithContext(r.Context()).Errorf("transflow pending cleanup failed requestId=%s operation=%s requirementId=%s orderId=%s err=%v", requestID, operation, path.RequirementID, path.OrderID, clearErr)
				}
			}
			logTransflowOperation(r, requestID, operation, path.RequirementID, path.OrderID, started, payloadHash, err)
			writeTransflowClientError(w, r, err)
			return
		}
		associationStatus := transflow.AssociationActive
		if operation == transflow.OperationUnlink {
			associationStatus = transflow.AssociationUnlinked
		}
		relationCallback := transflow.TranslationOrderCallback{Task: result.Task}
		snapshot, conversionErr := relationCallback.ToSnapshot(associationStatus, path.RequirementID, time.Now())
		if conversionErr != nil {
			logx.WithContext(r.Context()).Errorf("transflow relation response invalid requestId=%s operation=%s requirementId=%s orderId=%s err=%v", requestID, operation, path.RequirementID, path.OrderID, conversionErr)
		} else if _, applyErr := svcCtx.TranslationStore.ApplyTranslationSnapshot(r.Context(), snapshot, transflow.SourceCallback); applyErr != nil {
			// Transflow is the business source of truth. Preserve pending so the
			// existing reconciliation path can repair the local projection.
			logx.WithContext(r.Context()).Errorf("transflow relation persist failed requestId=%s operation=%s requirementId=%s orderId=%s err=%v", requestID, operation, path.RequirementID, path.OrderID, applyErr)
		}
		logTransflowOperation(r, requestID, operation, path.RequirementID, path.OrderID, started, payloadHash, nil)
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, result)
	}
}

func PostTransflowTranslationOrderHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, false) {
			return
		}
		var callback transflow.TranslationOrderCallback
		body, bodyErr := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if bodyErr != nil || json.Unmarshal(body, &callback) != nil {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "invalid snapshot request")
			return
		}
		snapshot, conversionErr := callback.ToSnapshot(transflow.AssociationActive, "", time.Now())
		if conversionErr != nil {
			lifecyclehttp.WriteError(w, r, http.StatusUnprocessableEntity, conversionErr.Error())
			return
		}
		canonical, _ := json.Marshal(callback)
		hash := sha256.Sum256(body)
		logx.WithContext(r.Context()).Infof("transflow translation order callback requirementId=%s orderId=%s associationStatus=%s updatedAt=%s payloadHash=sha256:%s payload=%s",
			snapshot.RequirementID, snapshot.OrderID, snapshot.AssociationStatus, snapshot.UpdatedAt.UTC().Format(time.RFC3339Nano), hex.EncodeToString(hash[:]), canonical)
		if _, err := svcCtx.RequirementsModel.FindOne(r.Context(), snapshot.RequirementID); err != nil {
			if errors.Is(err, model.ErrNotFound) {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "REQUIREMENT_NOT_FOUND", "requirement not found")
				return
			}
			lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load requirement failed")
			return
		}
		result, err := svcCtx.TranslationStore.ApplyTranslationCallbackSnapshot(r.Context(), snapshot)
		if err != nil {
			if errors.Is(err, transflow.ErrSnapshotConflict) {
				metrics.IncTransflowSnapshotConflict("callback")
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusConflict, "SNAPSHOT_CONFLICT", err.Error())
				return
			}
			lifecyclehttp.WriteErrorCause(w, r, http.StatusUnprocessableEntity, err)
			return
		}
		warnUnknownTransflowStatus(r.Context(), snapshot.Order.StatusCode, snapshot.OrderID)
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"result": result})
	}
}

func PostTransflowTranslationOrderStatusHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, false) {
			return
		}
		var callback transflow.TranslationOrderStatusCallback
		body, bodyErr := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if bodyErr != nil || json.Unmarshal(body, &callback) != nil {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "invalid status callback request")
			return
		}
		requirementID, orderID, status, statusLabel, conversionErr := callback.Values()
		if conversionErr != nil {
			lifecyclehttp.WriteError(w, r, http.StatusUnprocessableEntity, conversionErr.Error())
			return
		}
		canonical, _ := json.Marshal(callback)
		hash := sha256.Sum256(body)
		logx.WithContext(r.Context()).Infof("transflow translation status callback requirementId=%s orderId=%s status=%s statusLabel=%s payloadHash=sha256:%s payload=%s",
			requirementID, orderID, status, statusLabel, hex.EncodeToString(hash[:]), canonical)
		_, err := svcCtx.TranslationStore.UpdateStatus(r.Context(), requirementID, orderID, status, statusLabel, time.Now())
		if handleTransflowStatusUpdateError(w, r, err) {
			return
		}
		warnUnknownTransflowStatus(r.Context(), status, orderID)
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"result": "UPDATED"})
	}
}

func handleTransflowStatusUpdateError(w http.ResponseWriter, r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, transflow.ErrRelationNotFound) {
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{"result": "IGNORED_NOT_FOUND"})
		return true
	}
	lifecyclehttp.WriteErrorCause(w, r, http.StatusUnprocessableEntity, err)
	return true
}

type transflowBusinessLineRow struct {
	BusinessLineID string    `gorm:"column:id"`
	Name           string    `gorm:"column:name"`
	ParentID       *string   `gorm:"column:parent_id"`
	Status         string    `gorm:"column:status"`
	UpdatedAt      time.Time `gorm:"column:updated_at"`
}

type transflowBusinessLine struct {
	BusinessLineID string                  `json:"businessLineId"`
	Code           string                  `json:"code"`
	Name           string                  `json:"name"`
	ParentID       *string                 `json:"parentId"`
	Level          int                     `json:"level"`
	Enabled        bool                    `json:"enabled"`
	UpdatedAt      time.Time               `json:"updatedAt"`
	Children       []transflowBusinessLine `json:"children"`
}

type transflowBusinessLineSelection struct {
	BusinessLine *transflowBusinessLine
}

func (selection transflowBusinessLineSelection) MarshalJSON() ([]byte, error) {
	if selection.BusinessLine == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(selection.BusinessLine)
}

func transflowParentID(raw *string) *string {
	if raw == nil {
		return nil
	}
	parentID := strings.TrimSpace(*raw)
	if parentID == "" {
		return nil
	}
	return &parentID
}

func transflowBusinessLineFromRow(row transflowBusinessLineRow) transflowBusinessLine {
	parentID := transflowParentID(row.ParentID)
	level := 1
	if parentID != nil {
		level = 2
	}
	return transflowBusinessLine{
		BusinessLineID: row.BusinessLineID,
		Code:           row.BusinessLineID,
		Name:           row.Name,
		ParentID:       parentID,
		Level:          level,
		Enabled:        strings.EqualFold(row.Status, "ACTIVE"),
		UpdatedAt:      row.UpdatedAt,
		Children:       []transflowBusinessLine{},
	}
}

// buildTransflowBusinessLineTree 把扁平业务线组装成与 /api/businesses 相同的 children 树。
// 支持任意层级；父级不在结果集中的子级升为根节点，避免丢数据。
func buildTransflowBusinessLineTree(rows []transflowBusinessLineRow) []transflowBusinessLine {
	order := make([]string, 0, len(rows))
	byID := make(map[string]transflowBusinessLine, len(rows))
	for _, row := range rows {
		node := transflowBusinessLineFromRow(row)
		if node.BusinessLineID == "" {
			continue
		}
		if _, duplicated := byID[node.BusinessLineID]; duplicated {
			continue
		}
		byID[node.BusinessLineID] = node
		order = append(order, node.BusinessLineID)
	}

	childrenByParent := make(map[string][]string, len(byID))
	rootIDs := make([]string, 0)
	for _, id := range order {
		node := byID[id]
		parentID := transflowParentID(node.ParentID)
		if parentID == nil || *parentID == id {
			rootIDs = append(rootIDs, id)
			continue
		}
		if _, parentExists := byID[*parentID]; !parentExists {
			rootIDs = append(rootIDs, id)
			continue
		}
		childrenByParent[*parentID] = append(childrenByParent[*parentID], id)
	}

	emitted := make(map[string]bool, len(byID))
	var buildNode func(string, int, map[string]bool) (transflowBusinessLine, bool)
	buildNode = func(id string, level int, visiting map[string]bool) (transflowBusinessLine, bool) {
		if visiting[id] {
			return transflowBusinessLine{}, false
		}
		node, ok := byID[id]
		if !ok {
			return transflowBusinessLine{}, false
		}
		visiting[id] = true
		emitted[id] = true
		node.Level = level
		node.Children = make([]transflowBusinessLine, 0, len(childrenByParent[id]))
		for _, childID := range childrenByParent[id] {
			child, childOK := buildNode(childID, level+1, visiting)
			if childOK {
				node.Children = append(node.Children, child)
			}
		}
		delete(visiting, id)
		return node, true
	}

	roots := make([]transflowBusinessLine, 0, len(rootIDs))
	for _, id := range rootIDs {
		startLevel := byID[id].Level
		if node, ok := buildNode(id, startLevel, map[string]bool{}); ok {
			roots = append(roots, node)
		}
	}
	// 异常环形关系没有自然根节点；仍提升首个未输出节点，避免整组数据消失。
	for _, id := range order {
		if emitted[id] {
			continue
		}
		if node, ok := buildNode(id, byID[id].Level, map[string]bool{}); ok {
			roots = append(roots, node)
		}
	}
	return roots
}

func selectTransflowBusinessLineBranch(roots []transflowBusinessLine, businessID string) (transflowBusinessLine, bool) {
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return transflowBusinessLine{}, false
	}
	var selectBranch func(transflowBusinessLine) (transflowBusinessLine, bool)
	selectBranch = func(node transflowBusinessLine) (transflowBusinessLine, bool) {
		if node.BusinessLineID == businessID {
			node.Children = []transflowBusinessLine{}
			return node, true
		}
		for _, child := range node.Children {
			selected, ok := selectBranch(child)
			if !ok {
				continue
			}
			node.Children = []transflowBusinessLine{selected}
			return node, true
		}
		return transflowBusinessLine{}, false
	}
	for _, root := range roots {
		if selected, ok := selectBranch(root); ok {
			return selected, true
		}
	}
	return transflowBusinessLine{}, false
}

func ListTransflowBusinessLinesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, false) {
			return
		}
		if _, _, ok := parseTransflowPage(r); !ok {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "page must be >= 1 and pageSize must be 1..100")
			return
		}
		var rows []transflowBusinessLineRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("business").
			Where("deleted_at IS NULL").
			Select("id, name, parent_id, status, updated_at").
			Order("created_at ASC, id ASC").
			Scan(&rows).Error; err != nil {
			lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "list business lines failed")
			return
		}
		items := buildTransflowBusinessLineTree(rows)
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{
			"items": items,
			"pagination": transflow.Pagination{
				Page:       1,
				PageSize:   len(items),
				TotalItems: int64(len(rows)),
				TotalPages: 1,
				HasNext:    false,
			},
		})
	}
}

type transflowSpaceRow struct {
	SpaceID   string    `gorm:"column:id"`
	Name      string    `gorm:"column:name"`
	Status    string    `gorm:"column:status"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

type transflowSpace struct {
	SpaceID   string    `json:"spaceId"`
	Name      string    `json:"name"`
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func transflowSpaceRef(spaceID, name string) map[string]string {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return map[string]string{}
	}
	return map[string]string{"spaceId": spaceID, "name": name}
}

func transflowSpaceFromRow(row transflowSpaceRow) transflowSpace {
	return transflowSpace{
		SpaceID:   strings.TrimSpace(row.SpaceID),
		Name:      row.Name,
		Enabled:   strings.EqualFold(row.Status, "ACTIVE"),
		UpdatedAt: row.UpdatedAt,
	}
}

func buildTransflowSpaces(rows []transflowSpaceRow) []transflowSpace {
	items := make([]transflowSpace, 0, len(rows))
	for _, row := range rows {
		item := transflowSpaceFromRow(row)
		if item.SpaceID == "" {
			continue
		}
		items = append(items, item)
	}
	return items
}

// ListTransflowSpacesHandler 给 Transflow 一次返回全部未删除空间。
// 这条 Inner 回调与 Outer GET /api/spaces 无关，不读 page/pageSize，也不带 pagination。
func ListTransflowSpacesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, false) {
			return
		}
		var rows []transflowSpaceRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("spaces").
			Where("deleted_at IS NULL").
			Select("id, name, status, updated_at").
			Order("created_at ASC, id ASC").
			Scan(&rows).Error; err != nil {
			lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "list spaces failed")
			return
		}
		lifecyclehttp.WriteSuccess(w, r, http.StatusOK, map[string]any{
			"items": buildTransflowSpaces(rows),
		})
	}
}

type transflowRequirementPrefill struct {
	SourcePlatform      string                         `json:"sourcePlatform"`
	RequirementID       string                         `json:"requirementId"`
	RequirementNo       string                         `json:"requirementNo"`
	TaskTitle           string                         `json:"taskTitle"`
	RequirementURL      string                         `json:"requirementUrl"`
	RequiresTranslation bool                           `json:"requiresTranslation"`
	IsCreatable         bool                           `json:"isCreatable"`
	BlockedReason       *string                        `json:"blockedReason"`
	Creator             transflow.UserRef              `json:"creator"`
	Members             []transflow.UserRef            `json:"members"`
	DeveloperOwners     []transflow.UserRef            `json:"developerOwners"`
	LeadBusinessLine    transflowBusinessLineSelection `json:"leadBusinessLine"`
	Space               map[string]string              `json:"space"`
	TranslationDefaults map[string]any                 `json:"translationDefaults"`
}

func GetTransflowRequirementHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !transflowReady(w, r, svcCtx, false) {
			return
		}
		objectType, id, ok := parseTransflowSourceQuery(r)
		if !ok {
			lifecyclehttp.WriteError(w, r, http.StatusBadRequest, "type must be requirements or bugs and id is required")
			return
		}
		if objectType == transflowObjectBugs {
			writeTransflowBugPrefill(w, r, svcCtx, id)
			return
		}
		writeTransflowRequirementPrefill(w, r, svcCtx, id)
	}
}

func writeTransflowRequirementPrefill(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, requirementID string) {
	row, err := svcCtx.RequirementsModel.FindOne(r.Context(), requirementID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "REQUIREMENT_NOT_FOUND", "requirement not found")
			return
		}
		lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load requirement failed")
		return
	}
	creator, err := transflowUserByID(r, svcCtx, row.CreatedBy.String, nil)
	if err != nil || creator.UserKey == "" {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnprocessableEntity, "USER_KEY_MISSING", "requirement creator user_key is missing")
		return
	}
	members, err := transflowRequirementMembers(r, svcCtx, row.Id)
	if err != nil {
		lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load requirement members failed")
		return
	}
	var blockedReason *string
	if !row.RequiresTranslation {
		blockedReason = stringPtr("TRANSLATION_NOT_REQUIRED")
	} else if strings.EqualFold(row.Status, "TERMINATED") {
		blockedReason = stringPtr("REQUIREMENT_TERMINATED")
	}
	prefill := transflowRequirementPrefill{
		SourcePlatform: "CODRIVE", RequirementID: row.Id, RequirementNo: row.RequirementNo,
		TaskTitle: row.Title, RequirementURL: transflowRequirementURL(r, row.Id),
		RequiresTranslation: row.RequiresTranslation, IsCreatable: blockedReason == nil, BlockedReason: blockedReason,
		Creator: creator, Members: members, DeveloperOwners: developerUsers(members),
		LeadBusinessLine:    transflowBusinessLineTreeRef(r, svcCtx, row.LeadBusinessId.String),
		Space:               transflowProjectSpace(r, svcCtx, row.ProjectId.String),
		TranslationDefaults: transflowTranslationDefaults(),
	}
	lifecyclehttp.WriteSuccess(w, r, http.StatusOK, prefill)
}

func writeTransflowBugPrefill(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, bugID string) {
	row, err := svcCtx.BugsModel.FindOne(r.Context(), bugID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "BUG_NOT_FOUND", "bug not found")
			return
		}
		lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load bug failed")
		return
	}
	creator, err := transflowUserByID(r, svcCtx, row.CreatedBy.String, nil)
	if err != nil || creator.UserKey == "" {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusUnprocessableEntity, "USER_KEY_MISSING", "bug creator user_key is missing")
		return
	}
	members, err := transflowBugMembers(r, svcCtx, row.Id)
	if err != nil {
		lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "load bug members failed")
		return
	}
	prefill := transflowRequirementPrefill{
		SourcePlatform: "CODRIVE", RequirementID: row.Id, RequirementNo: row.BugNo,
		TaskTitle: row.Title, RequirementURL: transflowBugURL(r, row.Id),
		RequiresTranslation: true, IsCreatable: true, BlockedReason: nil,
		Creator: creator, Members: members, DeveloperOwners: developerUsers(members),
		LeadBusinessLine:    transflowBusinessLineTreeRef(r, svcCtx, row.PrimaryBusinessId),
		Space:               transflowProjectSpace(r, svcCtx, row.ProjectId.String),
		TranslationDefaults: transflowTranslationDefaults(),
	}
	lifecyclehttp.WriteSuccess(w, r, http.StatusOK, prefill)
}

func transflowTranslationDefaults() map[string]any {
	return map[string]any{
		"taskType": "ZH_EN_AND_EN_MULTI", "isKeyAssociated": true,
		"contentType": "PRODUCT_UI_COPY", "requiresMinorLanguages": true, "expectedDeadline": nil,
	}
}

func transflowBusinessLineTreeRef(r *http.Request, svcCtx *svc.ServiceContext, businessID string) transflowBusinessLineSelection {
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return transflowBusinessLineSelection{}
	}
	var rows []transflowBusinessLineRow
	if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("business").
		Where("deleted_at IS NULL").
		Select("id, name, parent_id, status, updated_at").
		Order("created_at ASC, id ASC").
		Scan(&rows).Error; err != nil {
		return transflowBusinessLineSelection{}
	}
	selected, ok := selectTransflowBusinessLineBranch(buildTransflowBusinessLineTree(rows), businessID)
	if !ok {
		return transflowBusinessLineSelection{}
	}
	return transflowBusinessLineSelection{BusinessLine: &selected}
}

func transflowProjectSpace(r *http.Request, svcCtx *svc.ServiceContext, projectID string) map[string]string {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return map[string]string{}
	}
	var space struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("projects p").
		Select("s.id, s.name").
		Joins("JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL").
		Where("p.id = ? AND p.deleted_at IS NULL", projectID).
		Take(&space).Error; err != nil {
		return map[string]string{}
	}
	return transflowSpaceRef(space.ID, space.Name)
}

func transflowUserByID(r *http.Request, svcCtx *svc.ServiceContext, userID string, roles []string) (transflow.UserRef, error) {
	if strings.TrimSpace(userID) == "" || svcCtx.UsersModel == nil {
		return transflow.UserRef{}, errors.New("user_key is missing")
	}
	user, err := svcCtx.UsersModel.FindOne(r.Context(), userID)
	if err != nil || strings.TrimSpace(user.UserKey) == "" {
		return transflow.UserRef{}, errors.New("user_key is missing")
	}
	if roles == nil {
		roles = []string{}
	}
	normalized := transflow.NormalizeUsers([]transflow.UserRef{{UserKey: user.UserKey, Roles: roles}})
	if len(normalized) != 1 {
		return transflow.UserRef{}, errors.New("user_key is missing")
	}
	return normalized[0], nil
}

func transflowRequirementMembers(r *http.Request, svcCtx *svc.ServiceContext, requirementID string) ([]transflow.UserRef, error) {
	var rows []struct {
		UserKey string `gorm:"column:user_key"`
		RoleKey string `gorm:"column:role_key"`
	}
	err := svcCtx.DefaultDB.WithContext(r.Context()).Table("requirement_participants rp").
		Select("u.user_key, roles.role_key").
		Joins("JOIN users u ON u.id = rp.user_id AND u.deleted_at IS NULL").
		Joins("JOIN roles ON roles.id = rp.role_id AND roles.deleted_at IS NULL").
		Where("rp.requirement_id = ? AND rp.deleted_at IS NULL", requirementID).
		Order("u.user_key ASC, roles.role_key ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	users := make([]transflow.UserRef, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.UserKey) == "" {
			logx.WithContext(r.Context()).Errorf("transflow member skipped requirementId=%s reason=user_key_missing", requirementID)
			continue
		}
		users = append(users, transflow.UserRef{UserKey: row.UserKey, Roles: []string{row.RoleKey}})
	}
	return transflow.NormalizeUsers(users), nil
}

func transflowBugMembers(r *http.Request, svcCtx *svc.ServiceContext, bugID string) ([]transflow.UserRef, error) {
	var rows []struct {
		UserKey string `gorm:"column:user_key"`
		RoleKey string `gorm:"column:role_key"`
	}
	err := svcCtx.DefaultDB.WithContext(r.Context()).Table("bug_work_items bwi").
		Select("u.user_key, COALESCE(roles.role_key, '') AS role_key").
		Joins("JOIN bugs b ON b.id = bwi.bug_id AND b.deleted_at IS NULL").
		Joins("JOIN work_items wi ON wi.id = bwi.work_item_id AND wi.deleted_at IS NULL").
		Joins("JOIN users u ON u.id::text = wi.assignee_user_id AND u.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_participants rp ON rp.requirement_id = b.requirement_id AND rp.user_id = u.id AND rp.deleted_at IS NULL").
		Joins("LEFT JOIN roles ON roles.id = rp.role_id AND roles.deleted_at IS NULL").
		Where("bwi.bug_id = ?", bugID).
		Order("u.user_key ASC, roles.role_key ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	users := make([]transflow.UserRef, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.UserKey) == "" {
			logx.WithContext(r.Context()).Errorf("transflow member skipped bugId=%s reason=user_key_missing", bugID)
			continue
		}
		users = append(users, transflow.UserRef{UserKey: row.UserKey, Roles: []string{row.RoleKey}})
	}
	return transflow.NormalizeUsers(users), nil
}

func developerUsers(users []transflow.UserRef) []transflow.UserRef {
	developerRoles := map[string]struct{}{"BE": {}, "FE": {}, "WBE": {}, "DEV": {}}
	result := make([]transflow.UserRef, 0)
	for _, user := range users {
		for _, role := range user.Roles {
			if _, ok := developerRoles[role]; ok {
				result = append(result, user)
				break
			}
		}
	}
	return result
}

func transflowReady(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, requireClient bool) bool {
	if svcCtx == nil || !svcCtx.Conf().TransflowIntegration.Enabled {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "TRANSFLOW_INTEGRATION_DISABLED", "Transflow integration is disabled")
		return false
	}
	if svcCtx.DefaultDB == nil || svcCtx.TranslationStore == nil || (requireClient && svcCtx.TransflowClient == nil) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "TRANSFLOW_UNAVAILABLE", "Transflow integration is unavailable")
		return false
	}
	return true
}

func ensureTransflowRequirementAccess(w http.ResponseWriter, r *http.Request, svcCtx *svc.ServiceContext, requirementID string, edit bool) bool {
	lifecycle := logic.NewLifecycleAPILogic(r.Context(), svcCtx)
	var err error
	if edit {
		err = lifecycle.EnsureRequirementModifiable(strings.TrimSpace(requirementID))
	} else {
		err = lifecycle.EnsureRequirementReadable(strings.TrimSpace(requirementID))
	}
	if err == nil {
		return true
	}
	if errors.Is(err, logic.ErrPermRequirementModify) || errors.Is(err, logic.ErrAgentRequirementPermissionDenied) {
		lifecyclehttp.WriteErrorCause(w, r, http.StatusForbidden, err)
		return false
	}
	if strings.Contains(strings.ToLower(err.Error()), "not found") {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "REQUIREMENT_NOT_FOUND", "requirement not found")
		return false
	}
	lifecyclehttp.WriteError(w, r, http.StatusInternalServerError, "check requirement access failed")
	return false
}

func parseTransflowPage(r *http.Request) (int, int, bool) {
	page, pageSize := 1, 20
	var err error
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 1 {
			return 0, 0, false
		}
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("pageSize")); raw != "" {
		pageSize, err = strconv.Atoi(raw)
		if err != nil || pageSize < 1 || pageSize > 100 {
			return 0, 0, false
		}
	}
	return page, pageSize, true
}

func definitiveTransflowFailure(err error) bool {
	var clientErr *transflow.ClientError
	if !errors.As(err, &clientErr) {
		return false
	}
	if transflowInvalidOrderID(clientErr) {
		return true
	}
	return clientErr.Kind == transflow.ErrorBusiness && clientErr.HTTPStatus >= 400 && clientErr.HTTPStatus < 500
}

const transflowTranslationOrderIDError = "翻译单id错误"

func transflowInvalidOrderID(err *transflow.ClientError) bool {
	if err == nil {
		return false
	}
	switch strings.ToUpper(strings.TrimSpace(err.Code)) {
	case "ORDER_NOT_FOUND", "INVALID_TRANSLATION_ORDER":
		return true
	}
	msg := err.Error()
	if strings.Contains(msg, "任务不存在") ||
		strings.Contains(msg, "24 hex characters") ||
		strings.Contains(msg, "12 bytes or a string of 24 hex") {
		return true
	}
	return err.Kind == transflow.ErrorBusiness && err.HTTPStatus == http.StatusNotFound
}

func writeTransflowClientError(w http.ResponseWriter, r *http.Request, err error) {
	var clientErr *transflow.ClientError
	if !errors.As(err, &clientErr) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "TRANSFLOW_UNAVAILABLE", "Transflow is unavailable")
		return
	}
	if transflowInvalidOrderID(clientErr) {
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "ORDER_NOT_FOUND", transflowTranslationOrderIDError)
		return
	}
	switch clientErr.Kind {
	case transflow.ErrorTimeout:
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusGatewayTimeout, "TRANSFLOW_TIMEOUT", "Transflow request timed out")
	case transflow.ErrorBadResponse:
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusBadGateway, "TRANSFLOW_BAD_RESPONSE", "invalid Transflow response")
	case transflow.ErrorBusiness:
		status := clientErr.HTTPStatus
		// A downstream 401 describes Transflow's rejection, not the browser's
		// Codrive session. Do not let it trigger the frontend's SSO recovery.
		if status == http.StatusUnauthorized || status < 400 || status > 499 {
			status = http.StatusUnprocessableEntity
		}
		code := strings.TrimSpace(clientErr.Code)
		if code == "" {
			code = "TRANSFLOW_BUSINESS_ERROR"
		}
		lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, clientErr.Error())
	default:
		lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusServiceUnavailable, "TRANSFLOW_UNAVAILABLE", "Transflow is unavailable")
	}
}

func logTransflowOperation(r *http.Request, requestID, operation, requirementID, orderID string, started time.Time, payloadHash string, err error) {
	result := "SUCCESS"
	httpStatus := http.StatusOK
	businessCode := "SUCCESS"
	if err != nil {
		result = "FAILED"
		httpStatus = 0
		businessCode = "TRANSFLOW_UNAVAILABLE"
		var clientErr *transflow.ClientError
		if errors.As(err, &clientErr) {
			httpStatus = clientErr.HTTPStatus
			if clientErr.Code != "" {
				businessCode = clientErr.Code
			} else {
				businessCode = string(clientErr.Kind)
			}
		}
	}
	logx.WithContext(r.Context()).Infof("transflow operation requestId=%s operation=%s path=%s requirementId=%s orderId=%s durationMs=%d httpStatus=%d businessCode=%s payloadHash=%s result=%s",
		requestID, operation, r.URL.Path, requirementID, orderID, time.Since(started).Milliseconds(), httpStatus, businessCode, payloadHash, result)
}

func transflowRequirementURL(r *http.Request, requirementID string) string {
	return transflowObjectURL(r, "/project-space/requirements/"+requirementID)
}

func transflowBugURL(r *http.Request, bugID string) string {
	return transflowObjectURL(r, "/project-space/bugs/"+bugID)
}

func transflowObjectURL(r *http.Request, path string) string {
	scheme := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if scheme == "" {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return (&url.URL{Scheme: scheme, Host: host, Path: path}).String()
}

func stringPtr(value string) *string { return &value }

func warnUnknownTransflowStatus(ctx context.Context, statusCode, orderID string) {
	if transflow.FirstUnknownStatus(statusCode) {
		logx.WithContext(ctx).Errorf("transflow unknown status observed statusCode=%s orderId=%s action=verify_terminal_status_map", statusCode, orderID)
	}
}
