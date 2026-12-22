package workflowexecution

import (
	lc "gateai_aicp/apps/backend/internal/localconversation"
	"gorm.io/gorm/clause"
)

type RevokePublicationRequest struct {
	MaterialRef
	ArtifactID string `json:"artifactId"`
}

func revokePublication(m *DocumentMaterial, expected string, remove func(string) error) error {
	if m.PublishedArtifactID == "" {
		return nil
	}
	if expected == "" || m.PublishedArtifactID != expected {
		return fail(409, "PUBLICATION_CHANGED", "采纳文档已变化，请刷新后重试")
	}
	if remove == nil {
		return fail(503, "DELETE_UNAVAILABLE", "文档删除服务不可用")
	}
	if err := remove(expected); err != nil {
		return err
	}
	m.PublishedArtifactID = ""
	return nil
}

// Runs inside the task-authorized transaction, including deletion of the published copy.
func (r *Runtime) RevokePublication(instance, step string, req RevokePublicationRequest) (Values, error) {
	if r.CheckReprocessable != nil {
		if err := r.CheckReprocessable(); err != nil {
			return nil, err
		}
	}
	i, _, _, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	if i.Status == "SUPERSEDED" {
		return nil, fail(409, "HISTORICAL_INSTANCE", "历史流程只读")
	}
	docs, err := r.ReviewDocuments(instance, step)
	if err != nil {
		return nil, err
	}
	var material *DocumentMaterial
	for _, doc := range docs {
		if doc.MaterialRef == req.MaterialRef {
			copy := doc.DocumentMaterial
			material = &copy
			break
		}
	}
	if material == nil {
		return nil, fail(404, "MATERIAL_NOT_FOUND", "文档不存在")
	}
	var out Output
	if err = r.DB.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", req.OutputRecordID).First(&out).Error; err != nil {
		return nil, err
	}
	if err = revokePublication(material, req.ArtifactID, r.DeletePublishedArtifact); err != nil {
		return nil, err
	}
	for index, m := range out.Materials {
		if m.MaterialRef == req.MaterialRef {
			out.Materials[index].PublishedArtifactID = ""
		}
	}
	if err = r.DB.Save(&out).Error; err != nil {
		return nil, err
	}
	if material.ArtifactID != "" {
		if err = r.DB.Model(&lc.ArtifactAssociation{}).Where("id=? AND user_id=? AND work_item_id=? AND last_published_artifact_id=?", material.ArtifactID, r.ActorID, r.TaskID, req.ArtifactID).Updates(map[string]any{"last_published_artifact_id": nil, "published_at": nil, "status": "unpublished"}).Error; err != nil {
			return nil, err
		}
	}
	return Values{"revoked": true}, nil
}
