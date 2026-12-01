package automan

import _ "embed"

// Skill is docs/SKILL.md, the guide agents read before they use a phone
// through Automan. Settings › Agents installs it where an agent reads skills
// (~/.claude/skills/automan/SKILL.md for Claude Code), and each start of
// Automan brings those copies up to this text.
//
//go:embed docs/SKILL.md
var Skill string
