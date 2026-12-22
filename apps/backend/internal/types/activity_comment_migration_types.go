package types

// ActivityCommentMigrationRequest controls a one-object or full legacy comment
// migration. Full migration must be requested explicitly with migrateAll=true.
type ActivityCommentMigrationRequest struct {
	MigrateAll bool   `json:"migrateAll"`
	ObjectType string `json:"objectType,omitempty"`
	ObjectID   string `json:"objectId,omitempty"`
	DryRun     bool   `json:"dryRun,omitempty"`
	Overwrite  bool   `json:"overwrite,omitempty"`
}

// ActivityCommentMigrationIssue describes a dirty source row or a row-level
// write failure without aborting the remainder of the migration.
type ActivityCommentMigrationIssue struct {
	CommentID  string `json:"commentId,omitempty"`
	ObjectType string `json:"objectType,omitempty"`
	ObjectID   string `json:"objectId,omitempty"`
	Message    string `json:"message"`
}

// ActivityCommentMigrationResponse summarizes one migration execution.
type ActivityCommentMigrationResponse struct {
	DryRun     bool                            `json:"dryRun"`
	MigrateAll bool                            `json:"migrateAll"`
	ObjectType string                          `json:"objectType,omitempty"`
	ObjectID   string                          `json:"objectId,omitempty"`
	Overwrite  bool                            `json:"overwrite"`
	Total      int64                           `json:"total"`
	Inserted   int64                           `json:"inserted"`
	Updated    int64                           `json:"updated"`
	Skipped    int64                           `json:"skipped"`
	Failed     int64                           `json:"failed"`
	Warnings   []ActivityCommentMigrationIssue `json:"warnings,omitempty"`
	Errors     []ActivityCommentMigrationIssue `json:"errors,omitempty"`
	Duration   string                          `json:"duration"`
}
