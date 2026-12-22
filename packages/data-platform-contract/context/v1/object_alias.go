package contextv1

import (
	"fmt"
	"strings"

	contract "gateai_aicp/packages/data-platform-contract"
)

const ActivityAttachmentTaskArtifactAliasPrefix = "activity_attachment:"

// RetryStorageAlias keeps PostgreSQL's original retry object type whitelist
// unchanged while preserving enough information to restore the real source.
func RetryStorageAlias(objectType ObjectType, objectID string) (ObjectType, string) {
	objectType = ObjectType(strings.TrimSpace(string(objectType)))
	objectID = strings.TrimSpace(objectID)
	if objectType == ObjectActivityAttachment && objectID != "" {
		return ObjectTaskArtifact, ActivityAttachmentTaskArtifactAliasPrefix + objectID
	}
	return objectType, objectID
}

// NormalizeFileObjectAlias accepts retry messages emitted by both new and old
// Backend workers. Old workers publish the PostgreSQL compatibility key as-is;
// normalizing at the consumer boundary prevents it from reaching the task
// artifact loader.
func NormalizeFileObjectAlias(objectType ObjectType, objectID string) (ObjectType, string, error) {
	objectType = ObjectType(strings.TrimSpace(string(objectType)))
	objectID = strings.TrimSpace(objectID)
	if objectType != ObjectTaskArtifact || !strings.HasPrefix(objectID, ActivityAttachmentTaskArtifactAliasPrefix) {
		return objectType, objectID, nil
	}
	logicalID := strings.TrimSpace(strings.TrimPrefix(objectID, ActivityAttachmentTaskArtifactAliasPrefix))
	if logicalID == "" {
		return "", "", fmt.Errorf("%w: activity attachment alias object_id is empty", contract.ErrInvalidPayload)
	}
	return ObjectActivityAttachment, logicalID, nil
}
