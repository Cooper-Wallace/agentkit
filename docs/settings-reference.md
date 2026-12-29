# Antigravity CLI Settings Reference

Google Antigravity CLI stores user preferences, permission overrides, and security workspace boundaries in `~/.gemini/antigravity-cli/settings.json`.

---

## 1. Schema & Anatomy

A complete, standard `settings.json` has the following structure:

```json
{
  "allowNonWorkspaceAccess": true,
  "colorScheme": "dark",
  "model": "Gemini Neon (High)",
  "effort": "high",
  "orchestrator": {
    "planner": "Gemini Carbon (Medium)",
    "executor": "Gemini Helium (High)"
  },
  "permissions": {
    "allow": [
      "command(which)",
      "command(cat)",
      "command(git status)",
      "command(pytest)"
    ]
  },
  "trustedWorkspaces": [
    "/home/cooper",
    "/home/cooper/Projects",
    "/home/cooper/Documents/AgentVault",
    "/home/cooper/Projects/agentkit",
    "/home/cooper/Projects/repokit"
  ]
}
```

### Key Fields

| Field | Type | Description | Default |
| :--- | :--- | :--- | :--- |
| `allowNonWorkspaceAccess` | boolean | Allows the agent to read/write files and execute commands outside explicitly trusted workspaces. | `true` |
| `colorScheme` | string | Terminal UI color theme (`"dark"` or `"light"`). | `"dark"` |
| `model` | string | Preferred default AI model (e.g., `"Gemini Neon (High)"`). | `"Gemini Neon (High)"` |
| `effort` | string | Optional reasoning effort level (`"low"`, `"medium"`, `"high"`, `"xhigh"`). | `—` |
| `orchestrator` | object | Optional two-phase Plan & Execute overrides containing `planner` and `executor` model names. | `—` |
| `permissions` | object | Contains security rule overrides for tool actions. | `{}` |
| `permissions.allow` | list[string] | List of pre-approved commands in `command(...)` format. | `[]` |
| `trustedWorkspaces` | list[string] | Absolute filesystem paths trusted for workspace operations, unprompted file access, and local hook discovery. Includes Obsidian AgentVault (`~/Documents/AgentVault` or `~/AgentVault`) and core projects (`~/Projects/agentkit`, `~/Projects/repokit`) automatically via `agentkit apply` and `agentkit vault init`. | `[]` |

> [!TIP]
> **Automatic Whitelisting of Obsidian AgentVault and Core Projects (`trustedWorkspaces`)**:
> During autonomous multi-agent workflows, agents regularly inspect `$HOME/Documents/AgentVault/User-Input/pending/` for offline user directives, persist session handoffs to `Sessions/`, maintain living project documentation in `Projects/`, and inspect sibling codebases (`~/Projects/agentkit`, `~/Projects/repokit`). To prevent interactive confirmation prompts from interrupting autonomous workers, `agentkit apply` and `agentkit vault init` automatically ensure the active AgentVault path (`$HOME/Documents/AgentVault` or `$HOME/AgentVault`) and core project repositories (`$HOME/Projects/agentkit`, `$HOME/Projects/repokit`) are present in `trustedWorkspaces`.

---

## 2. Permission String Syntax

Antigravity CLI and App evaluate rules in strict precedence order: **`Deny > Ask > Allow`**.

- **Binary / Prefix Match**: `command(ls)` or `command(git status)`
  Pre-approves exact word/token prefixes on POSIX shells (e.g., `command(gh)` matches clean `gh pr checks 36`).
- **Regular Expression Match**: `command(regex:<pattern>)`
  Evaluates whitespace-separated tokens as anchored regexes (`^(?:token)$`) on POSIX shells, or matches the full line on exact-match fallback / Windows shells (e.g., `command(regex:gh (pr|issue|run|release|api|repo|search|project|auth|status) .*)`). Avoid spaces inside regex parentheses so both token-level and full-line compilation succeed.
- **Global Namespace Wildcard**: `command(*)` matches all commands. Inline argument globs (e.g., `command(agentkit task *)`) match a literal `*` rather than wildcarding arguments.
- **Exact-Match Triggers**: Constructs such as `2>&1`, `$(...)`, backticks, `${var%%...}`, and `for`/`if` shell scripts disable prefix matching and fall back to exact-match or **Ask** (even in **Auto** mode).
- **Deny Guardrails**: `permissions.deny` (CLI) and `userSettings.globalPermissionGrants.deny` (App) override matching `allow` rules (for example, blocking `command(gh pr merge)` and `command(gh repo delete)` while allowing general `gh` workflows).

---

## 3. CLI Management Commands

Inside the Antigravity TUI:
- `/permissions`: Interactive editor to view, add, or revoke command permissions.
- `/settings`: Interactive viewer and toggle for user preferences (such as theme and copyOnSelect).

Using `agentkit` (or `ak`):
- `agentkit audit`: Validates current `settings.json` against the standard baseline.
- `agentkit apply`: Merges missing baseline permissions while preserving custom workspaces.
- `agentkit diff`: Compares active permissions with the baseline.
- `agentkit snapshot`: Lists permissions approved on the machine that are not yet tracked in git.
