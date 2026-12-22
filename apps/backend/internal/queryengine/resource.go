package queryengine

// Resource 是可查询资源的公共定义（如 requirement / project / bug）。
type Resource struct {
	Entity        string   `json:"entity"`
	Label         string   `json:"label"`
	Table         string   `json:"table"`
	Alias         string   `json:"alias"`
	Fields        []*Field `json:"fields"`
	DefaultFields []*Field `json:"-"` // 不暴露给页面
}
