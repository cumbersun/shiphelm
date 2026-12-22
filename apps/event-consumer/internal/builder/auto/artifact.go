package auto

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func init() {
	builder.Register("artifact", buildArtifact)
}

func buildArtifact(
	_ context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	eventType string,
	base map[string]any,
) (map[string]any, error) {
	artifactID := firstNonEmptyString(stringValue(base["id"]), resourceID)
	taskID := stringValue(base["taskId"])
	nodeID := firstNonEmptyString(stringValue(base["nodeId"]), stringValue(base["requirementNodeId"]))
	workItemID := stringValue(base["workItemId"])
	requirementID := stringValue(base["requirementId"])
	projectID := stringValue(base["projectId"])
	businessID := stringValue(base["businessId"])
	missionID := stringValue(base["missionId"])

	bugID := ""
	if workItemID != "" {
		_ = bctx.DB.Table("bug_work_items").
			Select("bug_id").
			Where("work_item_id = ?", workItemID).
			Limit(1).
			Row().Scan(&bugID)
	}
	if bugID != "" {
		var bugContext struct {
			ProjectID         string
			RequirementID     string
			PrimaryBusinessID string
		}
		if err := bctx.DB.Table("bugs").
			Select("project_id, requirement_id, primary_business_id").
			Where("id = ?", bugID).
			Scan(&bugContext).Error; err != nil {
			return nil, err
		}
		projectID = firstNonEmptyString(projectID, bugContext.ProjectID)
		requirementID = firstNonEmptyString(requirementID, bugContext.RequirementID)
		businessID = firstNonEmptyString(businessID, bugContext.PrimaryBusinessID)
	}

	businessIDs := stringSlice(base["businessIds"])
	if len(businessIDs) == 0 && requirementID != "" {
		if err := bctx.DB.Table("requirement_business").
			Where("requirement_id = ?", requirementID).
			Order("created_at ASC").
			Pluck("business_id", &businessIDs).Error; err != nil {
			return nil, err
		}
	}
	businessIDs = cleanIDs(append([]string{businessID}, businessIDs...))
	spaceID := stringValue(base["spaceId"])
	spaceName := stringValue(base["spaceName"])
	if spaceID == "" && projectID != "" {
		_ = bctx.DB.Table("projects p").
			Select("s.id, s.name").
			Joins("LEFT JOIN spaces s ON s.id = p.space_id").
			Where("p.id = ?", projectID).
			Row().Scan(&spaceID, &spaceName)
	}

	if missionID != "" {
		spaceID, spaceName = stringValue(base["missionSpaceId"]), stringValue(base["missionSpaceName"])
		if spaceID == "" {
			return nil, fmt.Errorf("mission artifact owner scope unavailable")
		}
		businessID = stringValue(base["missionBusinessId"])
		businessIDs = cleanIDs(append([]string{businessID}, stringSlice(base["missionBusinessIds"])...))
	}
	artifactType := strings.ToUpper(stringValue(base["artifactType"]))
	if artifactType != "FINAL" {
		artifactType = "DRAFT"
	}
	artifactKind := strings.ToUpper(stringValue(base["artifactKind"]))
	if artifactKind != "LINK" {
		artifactKind = "FILE"
	}
	linkedURL := stringValue(base["sourceUrl"])
	contextIntent := "attach"
	contextRole := "reference"
	contextSlotKey := "draft"
	replaceExisting := false
	if artifactType == "FINAL" {
		contextIntent = "adopt"
		contextRole = "attachment"
		contextSlotKey = "final"
		replaceExisting = true
	}

	checksum := firstNonEmptyString(stringValue(base["checksumSha256"]), stringValue(base["storageChecksum"]))
	storageObjectID := stringValue(base["storageObjectId"])
	objectKey := stringValue(base["objectKey"])
	bucket := stringValue(base["bucket"])
	contentIdentity := ""
	if artifactKind == "LINK" && linkedURL != "" {
		contentIdentity = "link:" + linkedURL
	} else if checksum != "" {
		contentIdentity = "sha256:" + strings.TrimPrefix(checksum, "sha256:")
	} else {
		contentIdentity = strings.Join([]string{
			"storageObject:" + storageObjectID,
			"objectKey:" + objectKey,
			"bucket:" + bucket,
		}, "|")
	}
	contentVersionHash := ""
	if contentIdentity != "" {
		contentVersionHash = sha256String(contentIdentity)
	}
	targetID := artifactTargetID(missionID, bugID, workItemID, nodeID, requirementID, taskID)
	sourceVersion := artifactUnixVersion(base["updatedAt"], base["createdAt"])
	sourceTimeMS := sourceVersion * 1000

	base["ticketId"] = targetID
	base["targetId"] = targetID
	base["bugId"] = bugID
	base["taskId"] = taskID
	base["nodeId"] = nodeID
	base["workItemId"] = workItemID
	base["requirementId"] = requirementID
	base["projectId"] = projectID
	base["spaceId"] = spaceID
	base["spaceName"] = spaceName
	base["businessId"] = businessID
	base["businessIds"] = businessIDs
	base["businessLineId"] = businessID
	base["artifactType"] = artifactType
	base["artifactKind"] = artifactKind
	base["sourceVersion"] = sourceVersion
	base["sourceTimeMs"] = sourceTimeMS
	base["eventSequence"] = 1
	base["lifecycleVersion"] = 1
	base["contentVersionHash"] = contentVersionHash
	base["contextIntent"] = contextIntent
	base["contextRole"] = contextRole
	base["contextSlotKey"] = contextSlotKey
	base["replaceExisting"] = replaceExisting
	base["checksum"] = checksum
	base["checksumSha256"] = checksum
	base["storageObjectId"] = storageObjectID
	base["objectKey"] = objectKey
	base["bucket"] = bucket
	applyArtifactAccessFields(base, artifactID, artifactKind, linkedURL)
	if stringValue(base["mimeType"]) == "" {
		base["mimeType"] = base["storageContentType"]
	}
	if _, exists := base["sizeBytes"]; !exists {
		base["sizeBytes"] = base["storageSizeBytes"]
	}
	if strings.HasSuffix(eventType, ".deleted") {
		base["status"] = "deleted"
		base["deleted"] = true
		base["archived"] = true
	} else if stringValue(base["status"]) == "" {
		base["status"] = "active"
	}
	base["metadata"] = map[string]any{
		"codriveProjectId":       projectID,
		"codriveRequirementId":   requirementID,
		"codriveNodeId":          nodeID,
		"codriveTaskId":          taskID,
		"codriveWorkItemId":      workItemID,
		"codriveBugId":           bugID,
		"codriveArtifactId":      artifactID,
		"codriveStorageObjectId": storageObjectID,
		"codriveSpaceId":         spaceID,
		"codriveSpaceName":       spaceName,
		"codriveBusinessId":      businessID,
		"codriveBusinessIds":     businessIDs,
		"businessLineId":         businessID,
		"objectKey":              objectKey,
		"bucket":                 bucket,
		"sourceVersion":          sourceVersion,
		"sourceTimeMs":           sourceTimeMS,
		"eventSequence":          1,
		"lifecycleVersion":       1,
		"contentVersionHash":     contentVersionHash,
		"checksum":               checksum,
		"checksumSha256":         checksum,
		"artifactType":           artifactType,
		"artifactKind":           artifactKind,
		"contextIntent":          contextIntent,
		"contextRole":            contextRole,
		"contextSlotKey":         contextSlotKey,
		"replaceExisting":        replaceExisting,
	}
	if missionID != "" {
		base["metadata"].(map[string]any)["codriveMissionId"] = missionID
	}
	if artifactKind == "LINK" {
		metadata := base["metadata"].(map[string]any)
		metadata["materialKind"] = "link"
		metadata["linkedUrl"] = linkedURL
		metadata["contentAccess"] = "metadata_only"
		metadata["fetchAllowed"] = false
	}
	delete(base, "storageContentType")
	delete(base, "storageSizeBytes")
	delete(base, "storageChecksum")
	return base, nil
}

// applyArtifactAccessFields keeps user-provided links metadata-only. In
// particular, LINK artifacts must not expose sourceUrl/downloadUrl/artifactUrl:
// downstream material importers treat those fields as fetchable content.
func applyArtifactAccessFields(base map[string]any, artifactID, artifactKind, linkedURL string) {
	if artifactKind == "LINK" {
		delete(base, "sourceUrl")
		delete(base, "downloadUrl")
		delete(base, "artifactUrl")
		base["linkedUrl"] = linkedURL
		base["materialKind"] = "link"
		base["sourceType"] = "codrive_link"
		base["contentAccess"] = "metadata_only"
		base["fetchAllowed"] = false
		return
	}

	delete(base, "linkedUrl")
	downloadURL := "/internal/v1/artifacts/" + artifactID + "/content"
	base["downloadUrl"] = downloadURL
	base["artifactUrl"] = downloadURL
	base["sourceUrl"] = downloadURL
}

func artifactTargetID(ids ...string) string {
	return firstNonEmptyString(ids...)
}

func stringSlice(value any) []string {
	switch typed := value.(type) {
	case []string:
		return append([]string(nil), typed...)
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := stringValue(item); text != "" {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}

func artifactUnixVersion(values ...any) int64 {
	for _, value := range values {
		switch typed := value.(type) {
		case time.Time:
			if !typed.IsZero() {
				return typed.UTC().Unix()
			}
		case int64:
			if typed > 0 {
				return typed
			}
		case float64:
			if typed > 0 {
				return int64(typed)
			}
		}
	}
	return time.Now().UTC().Unix()
}

func sha256String(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
