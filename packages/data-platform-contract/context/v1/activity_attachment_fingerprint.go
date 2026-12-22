package contextv1

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// ActivityAttachmentFingerprintInput is the cross-service current-source
// contract. Backend Read and Data parsing must derive the same fingerprint.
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
	// comment body does not mutate its bound file. Parent existence, deletion,
	// and immutable object relation are fingerprinted separately.
	ParentUpdated time.Time
}

func ActivityAttachmentFingerprint(s ActivityAttachmentFingerprintInput) string {
	fields := []string{
		s.ID, s.ItemType, s.ItemID, s.RequirementID, s.FileName, s.ContentType,
		strconv.FormatInt(s.FileSize, 10), strconv.FormatBool(s.AttachmentDeleted),
		s.AttachmentUpdated.UTC().Format(time.RFC3339Nano), s.StorageObjectID,
		strconv.FormatBool(s.StoragePresent), strings.ToLower(strings.TrimSpace(s.StorageProvider)),
		s.StorageBucket, s.StorageObjectKey, s.StorageRegion, s.StorageContentType,
		strconv.FormatInt(s.StorageSize, 10), s.StorageChecksum, strings.ToUpper(strings.TrimSpace(s.StorageStatus)),
		strconv.FormatBool(s.StorageDeleted), s.StorageUpdated.UTC().Format(time.RFC3339Nano),
		strconv.FormatBool(s.ParentPresent), strconv.FormatBool(s.ParentDeleted),
		s.ParentObjectType, s.ParentObjectID,
	}
	for index := range fields {
		fields[index] = strings.TrimSpace(fields[index])
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}
