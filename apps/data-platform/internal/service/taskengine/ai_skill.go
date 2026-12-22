package taskengine

import _ "embed"

// aiSkillContext is a stable user-message prefix, loaded at build time rather
// than from the process working directory. Only TaskEngine injects this skill.
// When its semantics change, bump PromptVersion to invalidate old AI reuse.
//
//go:embed skills/abee-task-progress-ai-context/SKILL.md
var aiSkillContext string
