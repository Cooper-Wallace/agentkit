# Changelog

## 2.2.0 (2026-12-30)

### Features

* **skills:** add personal-voice skill and public writing boundary directive (#41) (1f7b8ce)

## 2.1.0 (2026-12-29)

### Features

* **permissions:** add gh regex rules, deny guardrails, git push allow, and command hygiene directives (#39) (9fcb8c4)

## 2.0.0 (2026-12-29)

### Breaking Changes

* **task:** replace dag stub with agent-native task tracker, GitHub sync, and hooks (#36) (cfba645)

### Bug Fixes

* **task:** support multi-root workspaces, fresh last_synced, and parent cycle checks (#38) (e902b02)
* **release:** restore GoReleaser cli/cmd/agentkit entrypoint and add path test (#35) (773cc92)

## 1.1.1 (2026-12-28)

### Bug Fixes

* **vault:** replace legacy riced-kubuntu-os references with riced-linux (#32) (7f6178d)

### Maintenance & CI

* **repokit:** automated sync of governance standards and workflows (#34) (fc87f61)

## 1.1.0 (2026-12-28)

### Features

* **release:** embed runtime assets, add update command, and default install.sh to GitHub releases (#31) (ff9ed77)
* **caffeine:** add OS-native applets, retire tray, and adopt modular cli/ layout (#30) (cbd5682)
* **panel:** add portable multi-model design review panel, harness.Adapter interface, and ADR 0016 (#28) (2e650f4)
* **roles:** add portable role registry, multi-agent delivery skill, and plugin Custom Agents (#27) (514232f)
* **hooks:** add swarm-aware stop/quota guards, delegation policy, and quota resolve-panel (#26) (5fba949)
* **caffeine:** native pure-Go system tray and retire web HUD (#21) (dd6ee4d)
* **app:** add Antigravity App config governance support (#24) (7533f1d)
* **models:** align configs, hooks, and quota routing with Gemini Helium and current model names (#23) (2fce9f6)

### Maintenance & CI

* **repokit:** automated sync of governance standards and workflows (#29) (aaf9d21)
* **repokit:** automated sync of governance standards and workflows (#22) (b7d7b75)

## 1.0.0 (2026-12-02)

### Features

* **governance:** codify Rayblue benchmark standards, evidence scaffold, and audit checks (#11) (edd4372)
* **models:** uplift directives, profiles, hooks, and quota routing for Gemini 4 models (#9) (2d9f9da)
* **core:** port agentkit core engine to Go 1.23+ with embedded catalogs, caffeine daemon, vault, and DAG engine (#8) (d21a14b)
* **caffeine:** finalise vault sync mock tests, codify dock-based caffeine HUD ADR 0013, and formulate Go/TS migration plan (#7) (8f24c45)
* **governance:** align stop-gate with CI, add git vault sync, and codify enterprise standards (#5) (e624e5f)
* **wake:** implement cross-platform agent wake-lock, system tray, and autostart (#2) (b7ec022)
* **orchestration:** implement autonomous-orchestrator plugin and deterministic git hooks (#1) (8cb88ed)
* **mcp:** add declarative mcp catalog, audit diagnostics, and env advisories (443caad)
* **templates:** add plugin and lifecycle hook archetypes and guide (e5cb4ac)
* initialize antigravity-standardise workspace and agy-standardise CLI (a0fff97)

### Bug Fixes

* **harness:** refine python test trigger and whitelist go/ts tooling (#4) (517489d)
* **ci:** skip validate-pr on push events to main (#3) (2a024d0)

### Maintenance & CI

* **repokit:** automated sync of governance standards and workflows (#20) (6548896)
* **deps-dev:** bump vite and vitest in /ui (#19) (f278460)
* **repokit:** automated sync of governance standards and workflows (#18) (f306b72)
* **repokit:** automated sync of governance standards and workflows (#12) (e5ccc8a)
* **repokit:** automated sync of governance standards and workflows (#6) (d945717)
