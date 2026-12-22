package version

import "runtime/debug"

// 发版时通过 -ldflags 注入
var (
	Version   = "0.5.1"
	BuildTime = ""
	Commit    = "workflow功能支持"
)

// LocalVersion 返回当前本地版本号
func LocalVersion() string {
	return Version
}

// BuildInfo 返回构建信息
func BuildInfo() (buildTime, commit string) {
	if BuildTime != "" {
		buildTime = BuildTime
	}
	if Commit != "" {
		commit = Commit
	}
	return
}

// ReadBuildInfo 从 Go binary 嵌入信息读取构建信息（降级方案）
func ReadBuildInfo() (buildTime, commit string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.time":
			buildTime = s.Value
		case "vcs.revision":
			if len(s.Value) > 7 {
				commit = s.Value[:7]
			} else {
				commit = s.Value
			}
		}
	}
	return
}
