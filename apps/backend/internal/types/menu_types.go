package types

// MenuKey 菜单键
type MenuKey string

const (
	MenuKeyProjects     MenuKey = "projects"
	MenuKeyRequirements MenuKey = "requirements"
	MenuKeyUserGroups   MenuKey = "user_groups"
	MenuKeyBusinesses   MenuKey = "businesses"
)

// MenuItem 菜单项定义
type MenuItem struct {
	Key        MenuKey `json:"key"`
	Name       string  `json:"name"`
	Order      int     `json:"order"`
	Permission string  `json:"permission,omitempty"` // 权限标识，空表示所有用户可见
}

// GetAdminMenus 获取管理员菜单（静态配置）
func GetAdminMenus() []MenuItem {
	return []MenuItem{
		{Key: MenuKeyProjects, Name: "项目", Order: 1},
		{Key: MenuKeyRequirements, Name: "需求", Order: 2},
		{Key: MenuKeyUserGroups, Name: "群组", Order: 3, Permission: "SPACE_ADMIN"},
		{Key: MenuKeyBusinesses, Name: "业务线", Order: 4, Permission: "SPACE_ADMIN"},
	}
}

// GetUserMenus 获取普通用户菜单（静态配置）
func GetUserMenus() []MenuItem {
	return []MenuItem{
		{Key: MenuKeyProjects, Name: "项目", Order: 1},
		{Key: MenuKeyRequirements, Name: "需求", Order: 2},
	}
}
