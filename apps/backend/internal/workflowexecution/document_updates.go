package workflowexecution

import (
	"errors"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Document identity is explicit; equal titles never imply the same document.
func mergeDocumentReferences(out Output, refs []DocumentReference, source DocumentMaterial, protected map[string]bool) ([]DocumentMaterial, error) {
	materials := append([]DocumentMaterial(nil), out.Materials...)
	seen := map[string]bool{}
	for _, ref := range refs {
		target := -1
		for idx, m := range materials {
			samePath := ref.LocalFileRef != nil && m.LocalFileRef != nil && m.GatewayID == source.GatewayID && m.WorkspaceRef == source.WorkspaceRef && m.LocalFileRef.RelativePath == ref.LocalFileRef.RelativePath
			if ref.Operation == "update" && m.MaterialID == ref.MaterialID {
				target = idx
			}
			sameLink := ref.URL != "" && m.URL == ref.URL && m.SupersededBy == ""
			if samePath || sameLink {
				if ref.Operation == "create" || (ref.Operation == "update" && m.MaterialID != ref.MaterialID) || m.SupersededBy != "" {
					return nil, errors.New("document path already used")
				}
				if ref.Operation == "" {
					target = idx
				}
			}
		}
		if ref.Operation == "update" && target < 0 {
			return nil, errors.New("update target missing")
		}
		next := source
		next.MaterialRef = MaterialRef{OutputRecordID: out.ID, MaterialID: uuid.NewString()}
		next.Title, next.LocalFileRef, next.Revision = ref.Title, ref.LocalFileRef, 1
		next.MaterialDetails = ref.MaterialDetails
		if ref.URL != "" {
			next.URL, next.SourceType = ref.URL, "EXTERNAL_LINK"
			next.GatewayID, next.WorkspaceRef, next.FilePath, next.ArtifactID = "", "", "", ""
		}
		if target >= 0 {
			old := materials[target]
			if seen[old.MaterialID] || old.SupersededBy != "" || (ref.Operation == "update" && old.ContentVersion != ref.ExpectedContentVersion) {
				return nil, errors.New("stale or repeated update")
			}
			seen[old.MaterialID] = true
			samePath := ref.LocalFileRef != nil && old.LocalFileRef != nil && old.GatewayID == source.GatewayID && old.WorkspaceRef == source.WorkspaceRef && old.LocalFileRef.RelativePath == ref.LocalFileRef.RelativePath
			if ref.LocalFileRef == nil && ref.URL == "" {
				next = old
				next.MaterialDetails = ref.MaterialDetails
				next.MaterialID = uuid.NewString()
				samePath = true
			}
			if ref.Metadata == nil {
				next.Metadata = old.Metadata
			}
			if ref.Display == nil {
				next.Display = old.Display
			}
			next.ExcludedFromNext = old.ExcludedFromNext
			next.Revision = old.Revision + 1
			if next.Revision < 2 {
				next.Revision = 2
			}
			if protected[old.MaterialID] || old.Referenced {
				if samePath && ref.LocalFileRef != nil {
					return nil, errors.New("protected file must be copied before editing")
				}
				materials[target].SupersededBy = next.MaterialID
			} else {
				if !samePath && !(ref.URL != "" && old.SourceType == "EXTERNAL_LINK") {
					return nil, errors.New("mutable update must reuse original file")
				}
				next.MaterialID = old.MaterialID
				next.PublishedArtifactID = old.PublishedArtifactID
				next.Selected = old.Selected
			}
			next.ContentVersion = "run:" + source.SourceRunID + ":" + next.MaterialID
			if next.MaterialID == old.MaterialID {
				materials[target] = next
				continue
			}
		}
		next.ContentVersion = "run:" + source.SourceRunID + ":" + next.MaterialID
		materials = append(materials, next)
	}
	if len(materials) > 64 {
		return nil, errors.New("too many document versions")
	}
	return materials, nil
}

func protectedDocuments(db *gorm.DB, step Step) (map[string]bool, error) {
	protected := map[string]bool{}
	var confirmations []Confirmation
	if err := db.Where("instance_id=?", step.InstanceID).Find(&confirmations).Error; err != nil {
		return nil, err
	}
	for _, c := range confirmations {
		for _, m := range c.MaterialSnapshot {
			protected[m.MaterialID] = true
		}
	}
	var steps []Step
	if err := db.Where("instance_id=? AND step_order>?", step.InstanceID, step.StepOrder).Find(&steps).Error; err != nil {
		return nil, err
	}
	for _, s := range steps {
		for _, m := range s.InputSnapshot.UpstreamMaterials {
			protected[m.MaterialID] = true
		}
	}
	// Include messages created before reference protection was introduced.
	if db.Migrator().HasTable("local_conversation_messages") {
		var ids []string
		if err := db.Raw(`SELECT DISTINCT m->>'id' FROM local_conversation_messages msg JOIN local_conversations c ON c.id=msg.conversation_id JOIN workflow_execution_steps s ON s.id=c.workflow_step_id CROSS JOIN LATERAL jsonb_array_elements(COALESCE(msg.content_meta::jsonb->'materials','[]'::jsonb)) m WHERE s.instance_id=? AND s.step_order>?`, step.InstanceID, step.StepOrder).Scan(&ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			protected[id] = true
		}
	}
	return protected, nil
}

// Only location/identity metadata goes into the prompt, never document bodies.
func (r *Runtime) DocumentUpdateContext(instance, step string) ([]Values, error) {
	_, s, _, err := r.load(instance, step, false)
	if err != nil {
		return nil, err
	}
	protected, err := protectedDocuments(r.DB, *s)
	if err != nil {
		return nil, err
	}
	var outputs []Output
	if err := r.DB.Model(&Output{}).Joins("JOIN workflow_execution_steps s ON s.id=workflow_execution_outputs.step_id").Joins("JOIN workflow_execution_instances i ON i.id=s.instance_id").Where("(s.id=? AND workflow_execution_outputs.input_revision=?) OR (i.work_item_id=? AND i.id<>?)", step, s.InputRevision, r.TaskID, instance).Find(&outputs).Error; err != nil {
		return nil, err
	}
	rows := []Values{}
	for _, out := range outputs {
		for _, m := range out.Materials {
			relativePath := ""
			if m.LocalFileRef != nil {
				relativePath = m.LocalFileRef.RelativePath
			}
			rows = append(rows, Values{"outputId": out.OutputID, "materialId": m.MaterialID, "expectedContentVersion": m.ContentVersion, "title": m.Title, "relativePath": relativePath, "url": m.URL, "metadata": m.Metadata, "display": m.Display, "gatewayId": m.GatewayID, "workspaceRef": m.WorkspaceRef, "protected": out.StepID != step || protected[m.MaterialID] || m.Referenced || s.Status == "CONFIRMED", "historical": out.StepID != step || m.SupersededBy != ""})
		}
	}
	return rows, nil
}

// Called within the request transaction, before a downstream run is dispatched.
func (r *Runtime) ProtectDocumentReferences(refs []MaterialRef) error {
	for _, ref := range refs {
		var out Output
		if err := r.DB.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", ref.OutputRecordID).First(&out).Error; err != nil {
			return err
		}
		if structuredReferenceRun(out, ref) != "" {
			continue
		}
		found := false
		for idx, m := range out.Materials {
			if m.MaterialRef == ref {
				out.Materials[idx].Referenced = true
				found = true
			}
		}
		if !found {
			return errors.New("document version changed; select it again")
		}
		if err := r.DB.Save(&out).Error; err != nil {
			return err
		}
	}
	return nil
}
