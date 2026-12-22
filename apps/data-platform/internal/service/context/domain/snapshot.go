package domain

import "time"

type BinaryRef struct {
	Provider  string
	Bucket    string
	ObjectKey string
	Checksum  string
}

type FileSourceSnapshot struct {
	Ref             ObjectRef
	RequirementID   string
	StorageObjectID string
	Title           string
	PathText        string
	MIMEType        string
	SizeBytes       int64
	Status          string
	CreatedAt       time.Time
	Deleted         bool
	Unsupported     bool
	Fingerprint     string
	BinaryRef       *BinaryRef
}
