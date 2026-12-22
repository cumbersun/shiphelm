package contextrepo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

const (
	CollectionFileParses = "ctx_file_parses"
	CollectionFileChunks = "ctx_file_chunks"
)

type FileStatus string

const (
	FileStatusProcessing  FileStatus = "PROCESSING"
	FileStatusReady       FileStatus = "READY"
	FileStatusFailed      FileStatus = "FAILED"
	FileStatusDeleted     FileStatus = "DELETED"
	FileStatusUnsupported FileStatus = "UNSUPPORTED"
)

type FileKey struct {
	NamespaceID string
	SourceType  contextv1.ObjectType
	SourceID    string
}

type FileCursor struct {
	ID  string
	Key FileKey
}

func (k FileKey) Validate() error {
	if strings.TrimSpace(k.NamespaceID) == "" {
		return fmt.Errorf("file namespace ID is required")
	}
	if !k.SourceType.IsFileObject() {
		return fmt.Errorf("unsupported file source type %q", k.SourceType)
	}
	if strings.TrimSpace(k.SourceID) == "" {
		return fmt.Errorf("file source ID is required")
	}
	return nil
}

func (k FileKey) ID() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		strings.TrimSpace(k.NamespaceID),
		strings.TrimSpace(string(k.SourceType)),
		strings.TrimSpace(k.SourceID),
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

type FileParse struct {
	ID                string               `bson:"_id" json:"id"`
	NamespaceID       string               `bson:"namespaceId" json:"namespaceId"`
	SourceType        contextv1.ObjectType `bson:"sourceType" json:"sourceType"`
	SourceID          string               `bson:"sourceId" json:"sourceId"`
	RequirementID     string               `bson:"requirementId,omitempty" json:"requirementId,omitempty"`
	StorageObjectID   string               `bson:"storageObjectId,omitempty" json:"storageObjectId,omitempty"`
	SourceFingerprint string               `bson:"sourceFingerprint" json:"sourceFingerprint"`
	Checksum          string               `bson:"checksum,omitempty" json:"checksum,omitempty"`
	MIMEType          string               `bson:"mimeType,omitempty" json:"mimeType,omitempty"`
	SizeBytes         int64                `bson:"sizeBytes,omitempty" json:"sizeBytes,omitempty"`
	Title             string               `bson:"title,omitempty" json:"title,omitempty"`
	PathText          string               `bson:"pathText,omitempty" json:"pathText,omitempty"`
	Status            FileStatus           `bson:"status" json:"status"`
	ActiveParseID     string               `bson:"activeParseId,omitempty" json:"activeParseId,omitempty"`
	ProcessingParseID string               `bson:"processingParseId,omitempty" json:"processingParseId,omitempty"`
	ParserVersion     int                  `bson:"parserVersion" json:"parserVersion"`
	NormalizerVersion int                  `bson:"normalizerVersion" json:"normalizerVersion"`
	TokenizerVersion  int                  `bson:"tokenizerVersion" json:"tokenizerVersion"`
	ExactVersion      int                  `bson:"exactVersion,omitempty" json:"exactVersion,omitempty"`
	ChunkCount        int                  `bson:"chunkCount,omitempty" json:"chunkCount,omitempty"`
	LineCount         int                  `bson:"lineCount,omitempty" json:"lineCount,omitempty"`
	SourceCreatedAt   time.Time            `bson:"sourceCreatedAt,omitempty" json:"sourceCreatedAt,omitempty"`
	ErrorCode         string               `bson:"errorCode,omitempty" json:"errorCode,omitempty"`
	ErrorMessage      string               `bson:"errorMessage,omitempty" json:"errorMessage,omitempty"`
	UpdatedAt         time.Time            `bson:"updatedAt" json:"updatedAt"`
	ReadyAt           *time.Time           `bson:"readyAt,omitempty" json:"readyAt,omitempty"`
}

func (p FileParse) Key() FileKey {
	return FileKey{NamespaceID: p.NamespaceID, SourceType: p.SourceType, SourceID: p.SourceID}
}

type ChunkSearch struct {
	Terms        string   `bson:"terms" json:"terms"`
	ExactTerms   []string `bson:"exactTerms,omitempty" json:"exactTerms,omitempty"`
	Version      int      `bson:"version" json:"version"`
	ExactVersion int      `bson:"exactVersion,omitempty" json:"exactVersion,omitempty"`
}

type FileChunk struct {
	ID                string               `bson:"_id" json:"id"`
	NamespaceID       string               `bson:"namespaceId" json:"namespaceId"`
	SourceType        contextv1.ObjectType `bson:"sourceType" json:"sourceType"`
	SourceID          string               `bson:"sourceId" json:"sourceId"`
	RequirementID     string               `bson:"requirementId,omitempty" json:"requirementId,omitempty"`
	ParseID           string               `bson:"parseId" json:"parseId"`
	ChunkNo           int                  `bson:"chunkNo" json:"chunkNo"`
	Title             string               `bson:"title,omitempty" json:"title,omitempty"`
	PathText          string               `bson:"pathText,omitempty" json:"pathText,omitempty"`
	Text              string               `bson:"text" json:"text"`
	StartLine         int                  `bson:"startLine" json:"startLine"`
	EndLine           int                  `bson:"endLine" json:"endLine"`
	LineMap           []int                `bson:"lineMap" json:"lineMap"`
	PageStart         int                  `bson:"pageStart,omitempty" json:"pageStart,omitempty"`
	PageEnd           int                  `bson:"pageEnd,omitempty" json:"pageEnd,omitempty"`
	SlideStart        int                  `bson:"slideStart,omitempty" json:"slideStart,omitempty"`
	SlideEnd          int                  `bson:"slideEnd,omitempty" json:"slideEnd,omitempty"`
	SheetName         string               `bson:"sheetName,omitempty" json:"sheetName,omitempty"`
	ContextSearch     ChunkSearch          `bson:"contextSearch" json:"contextSearch"`
	SourceFingerprint string               `bson:"sourceFingerprint" json:"sourceFingerprint"`
	SourceCreatedAt   time.Time            `bson:"sourceCreatedAt,omitempty" json:"sourceCreatedAt,omitempty"`
	CreatedAt         time.Time            `bson:"createdAt" json:"createdAt"`
}

type FileFailureQuery struct {
	NamespaceID string
	Statuses    []FileStatus
	SourceType  contextv1.ObjectType
	SourceID    string
	Limit       int
	Offset      int64
}

type FileFailure struct {
	NamespaceID       string               `json:"namespace_id"`
	SourceType        contextv1.ObjectType `json:"source_type"`
	SourceID          string               `json:"source_id"`
	RequirementID     string               `json:"requirement_id,omitempty"`
	Title             string               `json:"title,omitempty"`
	Status            FileStatus           `json:"status"`
	ErrorCode         string               `json:"error_code,omitempty"`
	ErrorMessage      string               `json:"error_message,omitempty"`
	ActiveParseID     string               `json:"active_parse_id,omitempty"`
	ProcessingParseID string               `json:"processing_parse_id,omitempty"`
	ParserVersion     int                  `json:"parser_version"`
	NormalizerVersion int                  `json:"normalizer_version"`
	TokenizerVersion  int                  `json:"tokenizer_version"`
	ChunkCount        int                  `json:"chunk_count"`
	ActiveChunkCount  int64                `json:"active_chunk_count"`
	ChunkCountMatches bool                 `json:"chunk_count_matches"`
	LineCount         int                  `json:"line_count"`
	UpdatedAt         time.Time            `json:"updated_at"`
}

type FileFailurePage struct {
	Items   []FileFailure `json:"items"`
	Limit   int           `json:"limit"`
	Offset  int64         `json:"offset"`
	Total   int64         `json:"total"`
	HasMore bool          `json:"has_more"`
}

func ChunkID(parseID string, chunkNo int) string {
	return fmt.Sprintf("%s:%08d", strings.TrimSpace(parseID), chunkNo)
}
