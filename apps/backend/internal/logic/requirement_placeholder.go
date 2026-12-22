package logic

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// "无归属"占位实体（T37，取代 T32 的配置中心方案）。
//
// 背景：PD 拍板批量建需求默认不填项目和业务线，但平台强制要求这两项，
// "无项目的需求"在数据模型里不存在，于是用真实存在的占位实体顶上。
//
// 为什么不再走配置中心（T32 的做法是把两个 ID 配进 Nacos）：
//   - 配置只有一对 ID，而 projects.space_id 是单值——占位项目只能属于一个空间。
//     其他空间的人建需求会落到配置里那个空间的占位项目下，**在自己空间里永远看不见，
//     而且不报任何错**。静默失效，最贵的一类问题。
//   - ID 各环境不同，抄错了占位判定永远不命中，同样静默失效。
//   - 占位实体本质是数据约定，不是配置：它有天然稳定的键，不需要人去配环境相关的 ID。
//
// 判定为什么锚在项目上（2026-08-20 连测试库核实后的设计）：
//   - projects.project_key 有 uk_projects_project_key 唯一约束，是这个数据模型里
//     **唯一有真实唯一性保证**的字段；
//   - business 表在测试库里**只有主键，没有 (parent_id, name) 唯一约束**（本地 docker 库有，
//     线上没有），也**没有 extra 字段**可打机器标记。按 name='无' 判定会把用户自建的
//     同名业务线误伤成占位。所以业务线不给独立的键，从占位项目经 project_business 反查。
//
// 占位实体的 name 仍叫"无"，但那只是展示兜底（万一有路径漏了置空，用户看到"无"还算能懂），
// 不承担任何判定职责。

// placeholderProjectKeyPrefix 占位项目 project_key 的固定前缀，后面接空间 ID。
// 长度核实：前缀 25 + uuid 36 = 61 ≤ project_key 的 varchar(64)。
const placeholderProjectKeyPrefix = "__placeholder_no_owner__:"

// placeholderProjectKeyForSpace 给定空间的占位项目 project_key。
func placeholderProjectKeyForSpace(spaceID string) string {
	return placeholderProjectKeyPrefix + strings.TrimSpace(spaceID)
}

// isPlaceholderProjectKey 判断某个 project_key 是否为占位项目。
// 列表渲染等热路径直接用它——project_key 已经在查询结果里，判定零额外查询。
func isPlaceholderProjectKey(projectKey string) bool {
	return strings.HasPrefix(strings.TrimSpace(projectKey), placeholderProjectKeyPrefix)
}

// placeholderOwnership 某个空间的占位归属。
type placeholderOwnership struct {
	ProjectID  string
	BusinessID string
}

// resolvePlaceholderOwnership 查出某空间的占位项目与配套占位业务线。
//
// 业务线是从占位项目经 project_business 反查的，不按名字找——理由见文件头。
// 该空间没建过占位实体时返回 found=false，由调用方给出可行动错误（提示为该空间跑一次脚本），
// 绝不能静默回落到别的空间的占位实体。
func resolvePlaceholderOwnership(ctx context.Context, db *gorm.DB, spaceID string) (placeholderOwnership, bool, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" || db == nil {
		return placeholderOwnership{}, false, nil
	}
	var row struct {
		ProjectID  string `gorm:"column:project_id"`
		BusinessID string `gorm:"column:business_id"`
	}
	err := db.WithContext(ctx).
		Table("projects p").
		Select("p.id AS project_id, COALESCE(pb.business_id::text, '') AS business_id").
		Joins("LEFT JOIN project_business pb ON pb.project_id = p.id").
		Where("p.project_key = ? AND p.deleted_at IS NULL", placeholderProjectKeyForSpace(spaceID)).
		// 关联理论上只有一条；真出现多条时按 business_id 排序取最小的，保证同一批
		// 请求解析出的业务线是稳定的，不会时而 A 时而 B。
		Order("pb.business_id ASC NULLS LAST").
		Limit(1).
		Scan(&row).Error
	if err != nil {
		return placeholderOwnership{}, false, err
	}
	if strings.TrimSpace(row.ProjectID) == "" {
		return placeholderOwnership{}, false, nil
	}
	return placeholderOwnership{
		ProjectID:  strings.TrimSpace(row.ProjectID),
		BusinessID: strings.TrimSpace(row.BusinessID),
	}, true, nil
}

// errUnknownSpaceOrPlaceholderMissing 区分两种长得很像、但处理方式完全相反的失败：
//
//  1. **空间根本不存在**（多半是 space_id 抄错/模型写错一位）→ 要让人立刻看出是 ID 错了；
//  2. 空间存在，但还没为它准备占位实体 → 才是"请管理员执行初始化脚本"。
//
// 为什么必须分开：2026-08-30 真机实测，模型把 space_id 的第 4 位 c 写成了 f
// （6c6c376f… → 6c6f376f…）。业务线列表静默返回 total:0，建需求则报
// "该空间还没有启用「无归属」默认项目，请管理员执行 manual__t32…sql"——
// 于是排查方向变成"去给一个根本不存在的空间跑初始化脚本"，整轮 E2E 白跑。
//
// 错误文案会被 Abee 原样转述给用户，所以要把"ID 可能抄错"这条最可能的原因直接写出来。
func errUnknownSpaceOrPlaceholderMissing(ctx context.Context, db *gorm.DB, spaceID string) error {
	spaceID = strings.TrimSpace(spaceID)
	if db != nil && spaceID != "" {
		var count int64
		// 用 id::text 比较：spaceID 可能压根不是合法 UUID，直接比 uuid 列会报类型错误，
		// 那样又会变成另一条看不懂的报错。
		if err := db.WithContext(ctx).Table("spaces").
			Where("id::text = ? AND deleted_at IS NULL", spaceID).
			Count(&count).Error; err == nil && count == 0 {
			return fmt.Errorf("%w: 指定的空间不存在（space_id=%s）。"+
				"最常见的原因是这个 ID 抄错了一位——请从当前页面上下文信封的 space.id 重新取值后重试；"+
				"不要为这个 ID 执行任何初始化脚本", ErrAgentValidation, spaceID)
		}
	}
	return errPlaceholderNotPreparedForSpace(spaceID)
}

// errPlaceholderNotPreparedForSpace 该空间还没准备占位实体时的可行动错误。
// 文案会被 Abee 原样转述给用户，所以要说清楚"缺什么、谁来补、怎么补"。
func errPlaceholderNotPreparedForSpace(spaceID string) error {
	return fmt.Errorf(
		"%w: 当前空间还没有启用「无归属」默认项目，批量建需求无法省略项目和业务线。"+
			"请管理员为该空间执行一次 scripts/sql/manual__t32_requirement_placeholder_owner.sql"+
			"（space_id=%s），或者在本次调用里明确指定 project_id 和 business_id",
		ErrAgentValidation, spaceID)
}

// isPlaceholderBusinessID 判断某个业务线是否为"无归属"占位业务线。
//
// 占位业务线是全局共用的（business 表没有空间字段，靠 space_business 多对多挂到各空间），
// 所以判据是"它是否被任意一个占位项目关联"，与需求当前在哪个空间无关。
// 这样即便需求的项目已经被改成一个 space_id 为空的真实项目，业务线侧的判定依然成立。
//
// 前缀匹配用 left()，不用 LIKE：project_key 前缀里含下划线，而下划线在 LIKE 里是
// 单字符通配符，'__placeholder...' 会把 'XXplaceholder...' 也匹配上。
func isPlaceholderBusinessID(ctx context.Context, db *gorm.DB, businessIDs ...string) (bool, error) {
	if db == nil {
		return false, nil
	}
	var wanted []string
	for _, id := range businessIDs {
		if id = strings.TrimSpace(id); id != "" {
			wanted = append(wanted, id)
		}
	}
	if len(wanted) == 0 {
		return false, nil
	}
	var count int64
	err := db.WithContext(ctx).
		Table("project_business pb").
		Joins("JOIN projects p ON p.id = pb.project_id").
		Where("pb.business_id IN ? AND p.deleted_at IS NULL AND left(p.project_key, ?) = ?",
			wanted, len(placeholderProjectKeyPrefix), placeholderProjectKeyPrefix).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// spacesWithPlaceholderPrepared 从候选空间里挑出**已经准备好占位实体**的那些。
//
// 用途：用户有多个授权空间、模型又没传 space_id 时，靠"哪些空间真的启用了这个功能"
// 再收敛一次。多数情况下只有一个空间跑过脚本，歧义自然消失；仍然多于一个才报错请用户指明。
func spacesWithPlaceholderPrepared(ctx context.Context, db *gorm.DB, candidates []string) ([]string, error) {
	if db == nil || len(candidates) == 0 {
		return nil, nil
	}
	var rows []struct {
		SpaceID string `gorm:"column:space_id"`
	}
	err := db.WithContext(ctx).
		Table("projects").
		Select("DISTINCT space_id::text AS space_id").
		Where("space_id IN ? AND deleted_at IS NULL AND left(project_key, ?) = ?",
			candidates, len(placeholderProjectKeyPrefix), placeholderProjectKeyPrefix).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	prepared := make([]string, 0, len(rows))
	for _, r := range rows {
		if id := strings.TrimSpace(r.SpaceID); id != "" {
			prepared = append(prepared, id)
		}
	}
	return prepared, nil
}

// resolveOrCreatePlaceholderOwnership 解析该空间的占位归属；**没有就按需建一个**（幂等）。
//
// 为什么改成自建（2026-09-01 QC 实测）：占位项目原本只能由管理员逐空间跑一次
// scripts/sql/manual__t32_requirement_placeholder_owner.sql，线上 61 个空间只准备了 2 个。
// 于是绝大多数空间里，用户说"建条需求"→ 模型省略项目 → 后端报"请管理员执行脚本"→
// 模型转头追问项目 → 用户再确认一轮。PD 拍板的"不填归属也能建"在这些空间里等于没生效，
// 表现出来就是建需求要确认三次，而建 Bug 只要一次。
//
// 自建是安全的：占位项目是**数据约定**而非业务数据——键（project_key）唯一且带空间后缀，
// 内容固定，建出来与管理员跑脚本的结果一字不差；重复建由唯一约束挡住。
//
// 两条底线：
//  1. **空间必须真实存在**才建。模型抄错一位 space_id 是实测发生过的事
//     （6c6c376f… → 6c6f376f…），给不存在的空间凭空造项目会把错误彻底掩埋。
//  2. 建不出来也**不吞错**：仍然回落到原来那条可行动错误，让人能查。
//
// 不建占位业务线：占位业务线因跨空间可见性泄漏已于 2026-08-29 永久废除（F17），
// 业务线缺省留 NULL，只有项目是必需的（requirements.project_id NOT NULL）。
func resolveOrCreatePlaceholderOwnership(ctx context.Context, db *gorm.DB, spaceID string) (placeholderOwnership, bool, error) {
	placeholder, found, err := resolvePlaceholderOwnership(ctx, db, spaceID)
	if err != nil || found {
		return placeholder, found, err
	}
	spaceID = strings.TrimSpace(spaceID)
	if db == nil || spaceID == "" {
		return placeholderOwnership{}, false, nil
	}
	exists, err := spaceExists(ctx, db, spaceID)
	if err != nil || !exists {
		// 空间不存在时原样返回 not found，由调用方的 errUnknownSpaceOrPlaceholderMissing
		// 去区分"ID 抄错了"和"没准备占位"——那条区分是排查方向的关键，不能在这里吃掉。
		return placeholderOwnership{}, false, err
	}
	// 与 manual__t32 脚本第 3 步逐字段对齐（status 必须落在 CHECK 允许的集合里）。
	// ON CONFLICT DO NOTHING 兜并发：uk_projects_project_key 保证同一空间只会有一行。
	if err := db.WithContext(ctx).Exec(`
		INSERT INTO public.projects (id, project_key, name, description, status, space_id, meta, extra, created_at, updated_at)
		VALUES (gen_random_uuid(), ?, '无', ?, 'planning', ?::uuid, '{}'::jsonb, '{}'::jsonb, now(), now())
		ON CONFLICT (project_key) DO NOTHING`,
		placeholderProjectKeyForSpace(spaceID),
		placeholderProjectDescription,
		spaceID,
	).Error; err != nil {
		return placeholderOwnership{}, false, err
	}
	// 回读确认。这一步不是多余的：唯一键上如果躺着一行**已软删**的同键占位项目，
	// 上面的 INSERT 会被 DO NOTHING 静默跳过，而解析仍然查不到（解析过滤 deleted_at）。
	// 这种情况必须让它回落到可行动错误，而不是假装建好了。
	return resolvePlaceholderOwnership(ctx, db, spaceID)
}

// placeholderProjectDescription 占位项目的说明文案，与 manual__t32 脚本保持一致。
const placeholderProjectDescription = "T37 占位项目：建需求未指定项目时的默认归属。界面上显示为空，这类需求补全归属后才能推进流程。请勿删除、请勿用于真实项目。"

// spaceExists 空间是否真实存在（未软删）。
// 用 id::text 比较：传进来的值可能压根不是合法 UUID，直接比 uuid 列会报类型错误。
func spaceExists(ctx context.Context, db *gorm.DB, spaceID string) (bool, error) {
	var count int64
	if err := db.WithContext(ctx).Table("spaces").
		Where("id::text = ? AND deleted_at IS NULL", strings.TrimSpace(spaceID)).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
