package gitlab

// TreeEntry 对应 GitLab repository tree API 返回的单条条目。
type TreeEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // "blob" or "tree"
	Path string `json:"path"`
}

// Branch 对应 GitLab repository branch API 返回的分支信息。
type Branch struct {
	Name   string       `json:"name"`
	Commit BranchCommit `json:"commit"`
}

// BranchCommit 是分支 HEAD commit 摘要。
type BranchCommit struct {
	ID             string `json:"id"`
	ShortID        string `json:"short_id"`
	CommittedDate  string `json:"committed_date"`
	CommittedTitle string `json:"title"`
}
