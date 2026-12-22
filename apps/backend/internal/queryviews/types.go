/*
 * @file internal/queryviews/types.go
 * @module query-views
 * @description 查询视图归档、权限与配置支持。
 * @owner hankin
 */
// Package queryviews owns view organization and display settings, never work-item state.
// @owner hankin
package queryviews

import (
	"fmt"
	"github.com/google/uuid"
	"slices"
	"strings"
	"unicode/utf8"
)

type Actor struct {
	ID              string
	Admin           bool
	Member, Managed []string
	ManagedSpaces   []string
	PMOSpaces       []string
}
type Permissions struct {
	CanEdit             bool `json:"canEdit"`
	CanEditInfo         bool `json:"canEditInfo"`
	CanDelete           bool `json:"canDelete"`
	CanCopy             bool `json:"canCopy"`
	CanChangeVisibility bool `json:"canChangeVisibility"`
}

func CanMaintainView(a Actor, owner, scope string) bool {
	return a.ID == owner || (a.Admin && scope != "personal")
}

func PermissionsFor(a Actor, owner, business string, collaborator bool) Permissions {
	maintain := a.Admin || slices.Contains(a.Managed, business) || (len(a.Managed) == 0 && a.ID == owner && slices.Contains(a.Member, business))
	return Permissions{CanEdit: maintain || collaborator, CanEditInfo: maintain, CanDelete: maintain, CanCopy: maintain, CanChangeVisibility: maintain}
}

type Folder struct {
	DisplayOnly    bool     `json:"displayOnly,omitempty" gorm:"-"`
	Scope          string   `json:"scope" gorm:"column:scope"`
	OwnerID        string   `json:"ownerId" gorm:"column:owner_id"`
	ReadUserIDs    []string `json:"readUserIds" gorm:"column:read_user_ids;serializer:json"`
	WriteUserIDs   []string `json:"writeUserIds" gorm:"column:write_user_ids;serializer:json"`
	ID             string   `json:"id" gorm:"column:id"`
	SpaceID        string   `json:"spaceId" gorm:"column:space_id"`
	BusinessID     string   `json:"businessId" gorm:"column:business_id"`
	ParentID       string   `json:"parentId" gorm:"column:parent_id"`
	Name           string   `json:"name" gorm:"column:name"`
	CanCreateChild bool     `json:"canCreateChild" gorm:"-"`
	CanMaintain    bool     `json:"canMaintain" gorm:"-"`
}

// Creation is narrower than maintaining existing folders.
func CanCreateRootFolder(a Actor, space string) bool {
	return a.Admin || slices.Contains(a.ManagedSpaces, space)
}
func CanCreateSpaceView(a Actor, space string) bool {
	return CanCreateRootFolder(a, space) || slices.Contains(a.PMOSpaces, space)
}
func ValidateViewCreation(a Actor, scope, space string, folder Folder) error {
	if scope != "space" {
		return nil
	}
	if !CanCreateSpaceView(a, space) || folder.ID == "" || folder.Scope != "space" || folder.SpaceID != space {
		return ErrForbidden
	}
	return nil
}

func CanMaintainFolder(a Actor, f Folder) bool {
	if f.Scope == "personal" {
		return a.ID != "" && a.ID == f.OwnerID
	}
	return a.Admin || slices.Contains(a.ManagedSpaces, f.SpaceID) || slices.Contains(a.PMOSpaces, f.SpaceID) || (f.BusinessID != "" && slices.Contains(a.Managed, f.BusinessID))
}

func CanReadFolder(a Actor, f Folder) bool {
	return f.Scope != "personal" || (a.ID != "" && (a.ID == f.OwnerID || slices.Contains(f.ReadUserIDs, a.ID) || slices.Contains(f.WriteUserIDs, a.ID)))
}

func FolderViewPermissions(a Actor, f Folder) Permissions {
	maintain := CanMaintainFolder(a, f)
	edit := maintain || (CanReadFolder(a, f) && slices.Contains(f.WriteUserIDs, a.ID))
	return Permissions{CanEdit: edit, CanEditInfo: maintain, CanDelete: maintain, CanCopy: maintain, CanChangeVisibility: false}
}

type Business struct {
	MemberIDs []string `json:"memberIds" gorm:"-"`
	ParentID  string   `json:"parentId,omitempty"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
}
type Settings struct {
	ReadBusinessIDs []string          `json:"readBusinessIds,omitempty"`
	Ownership       string            `json:"ownership,omitempty"`
	ShowTerminated  *bool             `json:"showTerminated,omitempty"`
	SourceSpaceIDs  []string          `json:"sourceSpaceIds,omitempty"`
	SourceSpaceID   string            `json:"sourceSpaceId"`
	FolderID        string            `json:"folderId"`
	ViewType        string            `json:"viewType"`
	Description     string            `json:"description"`
	Color           string            `json:"color"`
	ColumnWidths    map[string]int    `json:"columnWidths"`
	ColumnNames     map[string]string `json:"columnNames"`
	FixedLeft       []string          `json:"fixedLeft"`
	ItemIDs         []string          `json:"itemIds"`
	Revision        int64             `json:"revision"`
}

// SourceSpaces keeps the data source independent of visibility. Old views retain their saved range.
func SourceSpaces(s Settings, legacy []string) []string {
	if s.SourceSpaceIDs != nil {
		return s.SourceSpaceIDs
	}
	if s.SourceSpaceID != "" {
		return []string{s.SourceSpaceID}
	}
	return legacy
}

// Preserve omitted sources for older clients; an explicit legacy source change replaces the range.
func PreserveSourceSpaces(next *Settings, current Settings) {
	if next.SourceSpaceIDs == nil && (next.SourceSpaceID == "" || next.SourceSpaceID == current.SourceSpaceID) {
		next.SourceSpaceIDs = current.SourceSpaceIDs
	}
	if next.SourceSpaceID == "" {
		next.SourceSpaceID = current.SourceSpaceID
	}
	if len(next.SourceSpaceIDs) > 0 {
		next.SourceSpaceID = next.SourceSpaceIDs[0]
	}
}

func (s *Settings) initializeCollections() {
	if s.ColumnWidths == nil {
		s.ColumnWidths = map[string]int{}
	}
	if s.ColumnNames == nil {
		s.ColumnNames = map[string]string{}
	}
	if s.FixedLeft == nil {
		s.FixedLeft = []string{}
	}
	if s.ItemIDs == nil {
		s.ItemIDs = []string{}
	}
}
func (s *Settings) Validate() error {
	if len(s.ReadBusinessIDs) > 1000 {
		return fmt.Errorf("最多选择 1000 条业务线")
	}
	for i, id := range s.ReadBusinessIDs {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return fmt.Errorf("无效的可见业务线")
		}
		s.ReadBusinessIDs[i] = parsed.String()
	}

	s.initializeCollections()
	if s.ViewType == "" {
		s.ViewType = "condition"
	}
	if s.Color == "" {
		s.Color = "none"
	}
	if s.ViewType != "condition" && s.ViewType != "fixed" {
		return fmt.Errorf("无效的视图类型")
	}
	if !slices.Contains([]string{"none", "priority", "status", "type"}, s.Color) {
		return fmt.Errorf("无效的颜色规则")
	}
	if utf8.RuneCountInString(s.Description) > 80 {
		return fmt.Errorf("描述最多 80 字")
	}
	for key, w := range s.ColumnWidths {
		maxWidth := 480
		// Schedule columns contain node, owner and date subcolumns.
		if key == "node_schedules" {
			maxWidth = 960
		}
		if w < 60 || w > maxWidth {
			return fmt.Errorf("列宽须为 60–%dpx", maxWidth)
		}
	}
	for _, n := range s.ColumnNames {
		if strings.TrimSpace(n) == "" || utf8.RuneCountInString(n) > 50 {
			return fmt.Errorf("列名须为 1–50 字")
		}
	}
	if len(s.ItemIDs) > 5000 {
		return fmt.Errorf("固定视图最多添加 5000 个工作项")
	}
	return nil
}

type Favorite struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type Catalog struct {
	Folders            []Folder   `json:"folders"`
	Businesses         []Business `json:"businesses"`
	Favorites          []Favorite `json:"favorites"`
	CanCreateRoot      bool       `json:"canCreateRoot"`
	CanCreateSpaceView bool       `json:"canCreateSpaceView"`
}
