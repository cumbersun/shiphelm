package contextrepo

import "time"

const (
	CollectionTopicDocuments   = "topic_documents"
	CollectionTopicArtifacts   = "topic_artifacts"
	CollectionActivityComments = "activity_comments"
)

type SourceKind string

const (
	SourceTopicDocument   SourceKind = "topic_documents"
	SourceTopicArtifact   SourceKind = "topic_artifacts"
	SourceActivityComment SourceKind = "activity_comments"
	SourceFileChunk       SourceKind = "ctx_file_chunks"
)

func (s SourceKind) Valid() bool {
	return s == SourceTopicDocument || s == SourceTopicArtifact || s == SourceActivityComment || s == SourceFileChunk
}

type ContextSearch struct {
	Terms           string    `bson:"terms" json:"terms"`
	ExactTerms      []string  `bson:"exactTerms,omitempty" json:"exactTerms,omitempty"`
	Version         int       `bson:"version" json:"version"`
	ExactVersion    int       `bson:"exactVersion,omitempty" json:"exactVersion,omitempty"`
	SourceUpdatedAt time.Time `bson:"sourceUpdatedAt,omitempty" json:"sourceUpdatedAt,omitempty"`
}

type BackfillItem struct {
	Source        SourceKind
	ID            string
	Title         string
	Content       string
	ContentFormat string
	PathText      string
	Revision      string
	UpdatedAt     time.Time
}
