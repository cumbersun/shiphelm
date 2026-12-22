package usage

// Collect 聚合各 Agent 额度（Claude OAuth /usage、Codex wham/usage；Cursor 无官方 API）。
func Collect() Snapshot {
	return Snapshot{
		Claude: probeClaude(),
		Codex:  probeCodex(),
		Cursor: ProviderSnapshot{
			Available: false,
			Message:   "Cursor 不暴露用量 API，请在 Cursor 设置中查看用量",
		},
	}
}
