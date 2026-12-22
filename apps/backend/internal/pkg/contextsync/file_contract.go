package contextsync

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	ObjectTaskArtifact                        = "task_artifact"
	ObjectActivityAttachment                  = "activity_attachment"
	ActivityAttachmentTaskArtifactAliasPrefix = "activity_attachment:"
)

var ErrInvalidFileObjectAlias = errors.New("invalid Context file object alias")

// ActivityAttachmentFingerprintInput is the API-owned view of the current
// attachment source. It intentionally mirrors the Data Platform algorithm
// without introducing a cross-service Go module dependency.
type ActivityAttachmentFingerprintInput struct {
	ID, ItemType, ItemID, RequirementID, FileName, ContentType string
	FileSize                                                   int64
	AttachmentDeleted                                          bool
	AttachmentUpdated                                          time.Time
	StorageObjectID                                            string
	StoragePresent                                             bool
	StorageProvider, StorageBucket, StorageObjectKey           string
	StorageRegion, StorageContentType, StorageChecksum         string
	StorageSize                                                int64
	StorageStatus                                              string
	StorageDeleted                                             bool
	StorageUpdated                                             time.Time
	ParentPresent, ParentDeleted                               bool
	ParentObjectType, ParentObjectID                           string
	// ParentUpdated is intentionally not part of the fingerprint: editing a
	// comment body does not mutate its bound file.
	ParentUpdated time.Time
}

func ActivityAttachmentFingerprint(source ActivityAttachmentFingerprintInput) string {
	fields := []string{
		source.ID, source.ItemType, source.ItemID, source.RequirementID, source.FileName, source.ContentType,
		strconv.FormatInt(source.FileSize, 10), strconv.FormatBool(source.AttachmentDeleted),
		source.AttachmentUpdated.UTC().Format(time.RFC3339Nano), source.StorageObjectID,
		strconv.FormatBool(source.StoragePresent), strings.ToLower(strings.TrimSpace(source.StorageProvider)),
		source.StorageBucket, source.StorageObjectKey, source.StorageRegion, source.StorageContentType,
		strconv.FormatInt(source.StorageSize, 10), source.StorageChecksum, strings.ToUpper(strings.TrimSpace(source.StorageStatus)),
		strconv.FormatBool(source.StorageDeleted), source.StorageUpdated.UTC().Format(time.RFC3339Nano),
		strconv.FormatBool(source.ParentPresent), strconv.FormatBool(source.ParentDeleted),
		source.ParentObjectType, source.ParentObjectID,
	}
	for index := range fields {
		fields[index] = strings.TrimSpace(fields[index])
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}

// RetryStorageAlias keeps PostgreSQL's existing task_artifact discriminator
// while retaining the logical activity attachment identity in object_id.
func RetryStorageAlias(objectType, objectID string) (string, string) {
	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	if objectType == ObjectActivityAttachment && objectID != "" {
		return ObjectTaskArtifact, ActivityAttachmentTaskArtifactAliasPrefix + objectID
	}
	return objectType, objectID
}

// NormalizeFileObjectAlias restores the logical object before publishing a
// persisted retry job to Kafka.
func NormalizeFileObjectAlias(objectType, objectID string) (string, string, error) {
	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	if objectType != ObjectTaskArtifact || !strings.HasPrefix(objectID, ActivityAttachmentTaskArtifactAliasPrefix) {
		return objectType, objectID, nil
	}
	logicalID := strings.TrimSpace(strings.TrimPrefix(objectID, ActivityAttachmentTaskArtifactAliasPrefix))
	if logicalID == "" {
		return "", "", fmt.Errorf("%w: activity attachment alias object_id is empty", ErrInvalidFileObjectAlias)
	}
	return ObjectActivityAttachment, logicalID, nil
}
