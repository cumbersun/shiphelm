package acceptance

import "strings"

// Stage is the immutable report environment. A report can be opened by the
// fixed PD task title, or by a PD participant's task on one of the three
// acceptance node titles.
type Stage string

const (
	StageTest       Stage = "test"
	StagePreRelease Stage = "pre_release"
	StageProduction Stage = "production"
)

var titleStages = map[string]Stage{
	"PD验收":   StageTest,
	"PD预发验收": StagePreRelease,
	"PD线上验收": StageProduction,
}

var nodeTitleStages = map[string]Stage{
	"测试验证": StageTest,
	"预发验证": StagePreRelease,
	"生产发布": StageProduction,
}

func StageForTitle(title string) (Stage, bool) {
	stage, ok := titleStages[strings.TrimSpace(title)]
	return stage, ok
}

func StageForNodeTitle(title string) (Stage, bool) {
	stage, ok := nodeTitleStages[strings.TrimSpace(title)]
	return stage, ok
}
