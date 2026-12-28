package agentkit

import "embed"

//go:embed all:config
var ConfigFS embed.FS

//go:embed harness/rules/AGENTS.md all:harness/plugins all:harness/roles all:harness/adapters all:project/skills project/tools/*.py
var RuntimeAssetsFS embed.FS
