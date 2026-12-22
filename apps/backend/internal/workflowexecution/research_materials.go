// External research materials store references only; registration never advances workflow state.
// @owner Codrive
package workflowexecution

import (
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type ResearchMaterial struct {
	URL              string `json:"url,omitempty"`
	OutputID         string `json:"outputId"`
	SourceMaterialID string `json:"sourceMaterialId"`
	Title            string `json:"title"`
	Mime             string `json:"mime"`
	Size             int64  `json:"size"`
	SHA256           string `json:"sha256"`
	GatewayID        string `json:"gatewayId"`
	WorkspaceRef     string `json:"workspaceRef"`
	RelativePath     string `json:"relativePath"`
}
type ResearchDeliveryRequest struct {
	DeliveryFormat        string             `json:"deliveryFormat,omitempty"`
	SourceApp             string             `json:"sourceApp"`
	ResearchTaskID        string             `json:"researchTaskId"`
	ReportID              string             `json:"reportId"`
	ReportVersion         int64              `json:"reportVersion"`
	ExpectedInputRevision int64              `json:"expectedInputRevision"`
	IdempotencyKey        string             `json:"idempotencyKey"`
	Materials             []ResearchMaterial `json:"materials"`
}
type ResearchDelivery struct {
	ID                                      string `gorm:"primaryKey;size:64"`
	UserID, InstanceID, StepID, RequestHash string
	IdempotencyHash                         string `gorm:"uniqueIndex;size:64"`
	Response                                Values `gorm:"serializer:json"`
	CreatedAt                               time.Time
}

func (ResearchDelivery) TableName() string { return "cosignal_research_deliveries" }

var researchDigestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validateResearchMaterial(m ResearchMaterial) error {
	if m.URL != "" {
		u, err := url.Parse(m.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "Lark 链接无效")
		}
		host := u.Hostname()
		valid := host == "larksuite.com" || host == "feishu.cn" || strings.HasSuffix(host, ".larksuite.com") || strings.HasSuffix(host, ".feishu.cn")
		if !valid || !regexp.MustCompile(`^/(docx|docs|wiki)/[^/]+`).MatchString(u.Path) || m.OutputID != "report" || m.SourceMaterialID == "" || len(m.SourceMaterialID) > 128 || strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 200 || m.RelativePath != "" || m.GatewayID != "" || m.WorkspaceRef != "" || m.SHA256 != "" || m.Size != 0 || m.Mime != "" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "Lark 材料引用无效")
		}
		return nil
	}

	if m.SourceMaterialID == "" || len(m.SourceMaterialID) > 128 || strings.TrimSpace(m.Title) == "" || len([]rune(m.Title)) > 200 || m.Size < 1 || m.Size > 100*1024*1024 || !researchDigestPattern.MatchString(m.SHA256) || !validID(m.GatewayID) || !strings.HasPrefix(m.WorkspaceRef, "wsref_") || !validID(strings.TrimPrefix(m.WorkspaceRef, "wsref_")) || !validDocumentPath(m.RelativePath) {
		return fail(422, "INVALID_RESEARCH_MATERIAL", "材料来源、大小、哈希或授权目录引用无效")
	}
	for _, part := range strings.Split(m.RelativePath, "/") {
		if strings.HasPrefix(part, ".") {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "不能登记隐藏文件")
		}
	}
	if m.OutputID == "report" {
		if m.Mime != "text/html" && m.Mime != "text/markdown" && m.Mime != "text/plain" && m.Mime != "application/pdf" && m.Mime != "application/zip" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "报告格式无效")
		}
	} else if m.OutputID == "evidence-images" {
		if m.Mime != "image/png" && m.Mime != "image/jpeg" && m.Mime != "image/webp" && m.Mime != "application/zip" {
			return fail(422, "INVALID_RESEARCH_MATERIAL", "证据必须为图片或 ZIP 压缩包")
		}
	} else {
		return fail(422, "INVALID_RESEARCH_MATERIAL", "未知产物项")
	}
	return nil
}
func (r *Runtime) RegisterResearchMaterials(instance, step string, req ResearchDeliveryRequest) (Values, error) {
	if r.CheckWritable == nil {
		return nil, fail(403, "FORBIDDEN", "缺少步骤写权限")
	}
	if err := r.CheckWritable(); err != nil {
		return nil, err
	}
	if req.SourceApp != "cosignal" || req.ResearchTaskID == "" || len(req.ResearchTaskID) > 128 || req.ReportID == "" || len(req.ReportID) > 128 || req.ReportVersion < 1 || req.IdempotencyKey == "" || len(req.IdempotencyKey) > 200 || len(req.Materials) < 1 || len(req.Materials) > 200 {
		return nil, fail(400, "INVALID_REQUEST", "回传信息不完整或材料数量超限")
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, m := range req.Materials {
		if err := validateResearchMaterial(m); err != nil {
			return nil, err
		}
		if seen[m.SourceMaterialID] {
			return nil, fail(422, "INVALID_RESEARCH_MATERIAL", "材料来源标识重复")
		}
		seen[m.SourceMaterialID] = true
		counts[m.OutputID]++
	}
	if req.DeliveryFormat == "" && (counts["report"] < 1 || counts["report"] > 3) {
		return nil, fail(422, "INVALID_RESEARCH_MATERIAL", "一次回传必须包含一至三份报告产物")
	}
	if req.DeliveryFormat != "" {
		for _, m := range req.Materials {
			valid := false
			switch req.DeliveryFormat {
			case "html":
				valid = len(req.Materials) == 1 && m.OutputID == "report" && m.Mime == "text/html" && m.URL == ""
			case "zip":
				valid = len(req.Materials) == 1 && m.OutputID == "report" && m.Mime == "application/zip" && m.URL == ""
			case "lark":
				valid = len(req.Materials) == 1 && m.OutputID == "report" && m.URL != ""
			case "images":
				valid = m.OutputID == "evidence-images" && strings.HasPrefix(m.Mime, "image/") && m.URL == ""
			case "images-zip":
				valid = len(req.Materials) == 1 && m.OutputID == "evidence-images" && m.Mime == "application/zip" && m.URL == ""
			}
			if !valid {
				return nil, fail(422, "INVALID_FORMAT", "回传格式与材料不一致")
			}
		}
	}
	key := researchHash(r.ActorID + "\x00" + instance + "\x00" + step + "\x00" + req.ResearchTaskID + "\x00" + req.ReportID + "\x00" + strconv.FormatInt(req.ReportVersion, 10))
	if req.DeliveryFormat != "" {
		key = researchHash(key + "\x00" + req.DeliveryFormat)
	}
	idempotencyHash := researchHash(r.ActorID + "\x00" + instance + "\x00" + step + "\x00" + req.IdempotencyKey)
	normalized := req
	normalized.IdempotencyKey = ""
	requestHash := Hash(Values{"request": normalized})
	var result Values
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		inner := *r
		inner.DB = tx
		i, s, n, err := inner.load(instance, step, true)
		if err != nil {
			return err
		}
		if n.Type != "competitive-research" {
			return fail(422, "INVALID_STEP", "当前节点不是竞品调研节点")
		}
		var old ResearchDelivery
		err = tx.Where("(id=? OR idempotency_hash=?) AND user_id=?", key, idempotencyHash, r.ActorID).First(&old).Error
		if err == nil {
			if old.RequestHash != requestHash {
				return fail(409, "IDEMPOTENCY_CONFLICT", "报告版本已登记不同内容")
			}
			result = old.Response
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err = writable(i, s, req.ExpectedInputRevision); err != nil {
			return err
		}
		if s.InputSnapshot.InitializedRevision != s.InputRevision {
			return fail(409, "STEP_NOT_INITIALIZED", "请先在 Codrive 准备当前节点")
		}
		for _, decl := range n.Outputs {
			if req.DeliveryFormat == "" && decl.Required && counts[decl.ID] == 0 {
				return fail(422, "REQUIRED_DOCUMENT_MISSING", "缺少必交报告或证据图片")
			}
		}
		gateways := map[string]bool{}
		for _, m := range req.Materials {
			if m.URL != "" {
				continue
			}
			if gateways[m.GatewayID] {
				continue
			}
			var count int64
			if err = tx.Table("local_gateway_devices").Where("id=? AND user_id=? AND revoked_at IS NULL", m.GatewayID, r.ActorID).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return fail(403, "DOCUMENT_DEVICE_MISMATCH", "材料设备未绑定当前账号")
			}
			gateways[m.GatewayID] = true
		}
		receipts := []Values{}
		for _, decl := range n.Outputs {
			if counts[decl.ID] == 0 {
				continue
			}
			var out Output
			err = tx.Where("step_id=? AND output_id=?", step, decl.ID).First(&out).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				out = Output{ID: uuid.NewString(), StepID: step, OutputID: decl.ID, InputRevision: s.InputRevision, MaterialVersion: 1, Materials: []DocumentMaterial{}}
			} else if err != nil {
				return err
			}
			for _, m := range req.Materials {
				if m.OutputID != decl.ID {
					continue
				}
				materialID := uuid.NewString()
				version := "research:" + key + ":" + m.SourceMaterialID
				if m.URL != "" {
					out.Materials = append(out.Materials, DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: out.ID, MaterialID: materialID, ContentVersion: version}, SourceType: "EXTERNAL_LINK", OutputID: m.OutputID, Type: "TEXT", Title: m.Title, URL: m.URL, Selected: true})
				} else {
					out.Materials = append(out.Materials, DocumentMaterial{MaterialRef: MaterialRef{OutputRecordID: out.ID, MaterialID: materialID, ContentVersion: version}, SourceType: "EXTERNAL_RESEARCH", OutputID: m.OutputID, Type: "FILE", Title: m.Title, GatewayID: m.GatewayID, WorkspaceRef: m.WorkspaceRef, Selected: true, ExternalResearch: &m})
				}
				receipts = append(receipts, Values{"materialId": materialID, "outputRecordId": out.ID, "contentVersion": version, "outputId": m.OutputID})
			}
			out.MaterialVersion++
			if err = tx.Save(&out).Error; err != nil {
				return err
			}
		}
		result = Values{"deliveryId": key, "status": "succeeded", "materials": receipts, "deliveryFormat": req.DeliveryFormat}
		return tx.Create(&ResearchDelivery{ID: key, IdempotencyHash: idempotencyHash, UserID: r.ActorID, InstanceID: instance, StepID: step, RequestHash: requestHash, Response: result}).Error
	})
	return result, err
}
