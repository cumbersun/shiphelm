// Package notifications owns personal inbox state; Activity remains the content source.
package notifications

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

var ErrConflict = errors.New("消息状态已变化，请刷新后重试")
var ErrExpired = errors.New("消息列表已过期，请刷新后重试")

// Versions are ordered source positions, never client timestamps.
func Version(at time.Time, sequence int64, id string) string {
	return fmt.Sprintf("%020d:%020d:%s", at.UnixMilli(), sequence, id)
}
func Key(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type Group struct {
	ID                 string `json:"id" bson:"id"`
	Kind               string `json:"kind,omitempty" bson:"kind"`
	Reason             string `json:"reason,omitempty" bson:"reason,omitempty"`
	NodeCode           string `json:"nodeCode,omitempty" bson:"nodeCode"`
	TaskCompleted      bool   `json:"taskCompleted,omitempty" bson:"taskCompleted"`
	LegacyRead         bool   `json:"-" bson:"legacyRead"`
	Category           string `json:"category" bson:"category"`
	ObjectType         string `json:"objectType" bson:"objectType"`
	ObjectID           string `json:"objectId" bson:"objectId"`
	ObjectTitle        string `json:"objectTitle" bson:"objectTitle"`
	ObjectNo           string `json:"objectNo,omitempty" bson:"objectNo"`
	ProjectID          string `json:"projectId,omitempty" bson:"projectId"`
	ProjectName        string `json:"projectName,omitempty" bson:"projectName"`
	ContextLabel       string `json:"contextLabel,omitempty" bson:"contextLabel"`
	RequirementID      string `json:"requirementId,omitempty" bson:"requirementId"`
	RequirementTitle   string `json:"requirementTitle,omitempty" bson:"requirementTitle"`
	RequirementNo      string `json:"requirementNo,omitempty" bson:"requirementNo"`
	SpaceID            string `json:"spaceId,omitempty" bson:"spaceId"`
	RootID             string `json:"rootId" bson:"rootId"`
	RootType           string `json:"rootType" bson:"rootType"`
	LatestID           string `json:"latestId" bson:"latestId"`
	LatestType         string `json:"latestType" bson:"latestType"`
	Author             string `json:"author" bson:"author"`
	AuthorID           string `json:"authorId,omitempty" bson:"authorId"`
	AvatarURL          string `json:"avatarUrl,omitempty" bson:"avatarUrl"`
	Preview            string `json:"preview" bson:"preview"`
	At                 int64  `json:"at" bson:"at"`
	Count              int    `json:"count" bson:"count"`
	Version            string `json:"version" bson:"version"`
	UnreadVersion      string `json:"-" bson:"unreadVersion"`
	Unread             bool   `json:"unread" bson:"unread"`
	Archived           bool   `json:"archived" bson:"archived"`
	Revision           int64  `json:"revision" bson:"revision"`
	Legacy             bool   `json:"legacy,omitempty" bson:"legacy"`
	AnnouncementID     string `json:"announcementId,omitempty" bson:"announcementId,omitempty"`
	AnnouncementType   string `json:"announcementType,omitempty" bson:"announcementType,omitempty"`
	AnnouncementStatus string `json:"announcementStatus,omitempty" bson:"announcementStatus,omitempty"`
	ContentRevision    int64  `json:"contentRevision,omitempty" bson:"contentRevision,omitempty"`
	manualUnread       bool
}
type Value struct {
	ReadThrough    string `bson:"readThrough"`
	ManualUnread   bool   `bson:"manualUnread"`
	ArchiveThrough string `bson:"archiveThrough"`
}
type State struct {
	ID               string `bson:"_id"`
	UserID           string `bson:"userId"`
	GroupID          string `bson:"groupId"`
	Value            `bson:",inline"`
	Revision         int64  `bson:"revision"`
	Operation        string `bson:"operation"`
	Action           string `bson:"action"`
	OperationVersion string `bson:"operationVersion"`
	Before           Value  `bson:"before"`
}
type Target struct {
	Kind     string `json:"kind,omitempty" bson:"kind,omitempty"`
	ID       string `json:"id" bson:"id"`
	Version  string `json:"version" bson:"version"`
	Revision int64  `json:"revision" bson:"revision"`
}

func (g Group) Target() Target {
	return Target{ID: g.ID, Kind: g.Kind, Version: g.Version, Revision: g.Revision}
}
func (g Group) WithState(s State) Group {
	g.manualUnread = s.ManualUnread
	g.Unread = (s.ManualUnread || g.UnreadVersion > s.ReadThrough) && g.AnnouncementStatus != "withdrawn"
	g.Archived = s.ArchiveThrough != "" && s.ArchiveThrough >= g.Version
	g.Revision = s.Revision
	return g
}

// HasUnreadSince uses a lower-bound Version made from the cutoff and empty
// source ID. A manual unread applies to the whole recent conversation.
func (g Group) HasUnreadSince(cutoff string) bool {
	return g.Unread && !g.Archived && g.Version >= cutoff && (g.manualUnread || g.UnreadVersion >= cutoff)
}

func Apply(s State, g Group, t Target, action, operation string) (State, error) {
	if g.AnnouncementStatus == "withdrawn" && (action == "read" || action == "unread") {
		return s, ErrConflict
	}
	if operation == "" || t.ID != g.ID || t.Version == "" || t.Version > g.Version {
		return s, ErrConflict
	}
	if s.Operation == operation {
		if s.Action == action && s.OperationVersion == t.Version {
			return s, nil
		}
		return s, ErrConflict
	}
	if s.Revision != t.Revision {
		return s, ErrConflict
	}
	before := s.Value
	switch action {
	case "read":
		if t.Version > s.ReadThrough {
			s.ReadThrough = t.Version
		}
		s.ManualUnread = false
	case "unread":
		s.ManualUnread = true
	case "archive":
		if t.Version != g.Version {
			return s, ErrConflict
		}
		s.ArchiveThrough = t.Version
	case "restore":
		s.ArchiveThrough = ""
	default:
		return s, ErrConflict
	}
	s.Before = before
	s.Revision++
	s.Operation = operation
	s.Action = action
	s.OperationVersion = t.Version
	return s, nil
}
func Undo(s State, g Group, operation string) (State, error) {
	if g.AnnouncementStatus == "withdrawn" && (s.Action == "read" || s.Action == "unread") {
		return s, ErrConflict
	}
	if s.Operation != operation || s.OperationVersion != g.Version || s.Action == "undo" {
		return s, ErrConflict
	}
	s.Value = s.Before
	s.Revision++
	s.Action = "undo"
	return s, nil
}
