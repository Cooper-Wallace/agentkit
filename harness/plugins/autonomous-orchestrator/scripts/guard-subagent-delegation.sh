#!/usr/bin/env bash
# guard-subagent-delegation.sh: PreToolUse hook enforcing subagent delegation for project code edits (agentkit).
set -euo pipefail

# Support CLI test / dry-run mode
if [[ "${1:-}" == "--dry-run" ]]; then
  echo '{"status": "dry-run", "message": "guard-subagent-delegation.sh is operational"}'
  exit 0
elif [[ "${1:-}" == "--test" && -n "${2:-}" ]]; then
  INPUT_JSON="$2"
else
  INPUT_JSON="$(cat)"
fi

# Extract relevant fields from hook input payload
if command -v jq >/dev/null 2>&1; then
  TARGET_PATH="$(echo "$INPUT_JSON" | jq -r '.toolCall.args.Path // ""' 2>/dev/null || true)"
  TRANSCRIPT_PATH="$(echo "$INPUT_JSON" | jq -r '.transcriptPath // ""' 2>/dev/null || true)"
  ARTIFACT_DIR="$(echo "$INPUT_JSON" | jq -r '.artifactDirectoryPath // ""' 2>/dev/null || true)"
  MODEL_NAME="$(echo "$INPUT_JSON" | jq -r '.modelName // ""' 2>/dev/null || true)"
else
  TARGET_PATH="$(python3 -c 'import sys, json; print(json.loads(sys.stdin.read() or "{}").get("toolCall", {}).get("args", {}).get("Path", ""))' <<< "$INPUT_JSON" 2>/dev/null || true)"
  TRANSCRIPT_PATH="$(python3 -c 'import sys, json; print(json.loads(sys.stdin.read() or "{}").get("transcriptPath", ""))' <<< "$INPUT_JSON" 2>/dev/null || true)"
  ARTIFACT_DIR="$(python3 -c 'import sys, json; print(json.loads(sys.stdin.read() or "{}").get("artifactDirectoryPath", ""))' <<< "$INPUT_JSON" 2>/dev/null || true)"
  MODEL_NAME="$(python3 -c 'import sys, json; print(json.loads(sys.stdin.read() or "{}").get("modelName", ""))' <<< "$INPUT_JSON" 2>/dev/null || true)"
fi

# 1. Developer bypass override and delegation policy selection
# AGENTKIT_DELEGATION_POLICY:
#   - balanced (default): allows worker/execution models (neon, helium, flash, lite, hydrogen, haiku),
#                         subagents, swarm workers, and post-exit_plan_mode turns to edit directly;
#                         blocks frontier root orchestrators (Carbon/Argon/Opus/Sonnet).
#   - strict:             model-agnostic subagent-first mode — blocks ALL standalone root sessions
#                         (including Neon/Hydrogen) from editing project files directly, allowing only
#                         subagents, swarm workers, and post-exit_plan_mode execution turns.
#   - off:                bypasses delegation checks completely.
DELEGATION_POLICY="$(echo "${AGENTKIT_DELEGATION_POLICY:-balanced}" | tr '[:upper:]' '[:lower:]')"
if [[ "${AGY_ALLOW_ROOT_EDIT:-0}" == "1" || "${AGENTKIT_ALLOW_ROOT_EDIT:-0}" == "1" || "$DELEGATION_POLICY" == "off" ]]; then
  echo '{"decision": "allow", "reason": "Bypassed via AGY_ALLOW_ROOT_EDIT/AGENTKIT_ALLOW_ROOT_EDIT or AGENTKIT_DELEGATION_POLICY=off"}'
  exit 0
fi

# 2. Allow if Path is empty, inside artifact directory, scratch, .gemini configurations, or Obsidian AgentVault
if [[ -z "$TARGET_PATH" ]]; then
  echo '{"decision": "allow"}'
  exit 0
fi

AGENTVAULT_DOCS="${HOME}/Documents/AgentVault"
AGENTVAULT_HOME="${HOME}/AgentVault"
CUSTOM_VAULT="${AGENTKIT_AGENTVAULT_PATH:-${AGENTKIT_VAULT_PATH:-}}"

if [[ "$TARGET_PATH" == *"/.gemini/"* ]] || \
   [[ "$TARGET_PATH" == *"/brain/"* ]] || \
   { [[ -n "$ARTIFACT_DIR" ]] && [[ "$TARGET_PATH" == "$ARTIFACT_DIR"* ]]; } || \
   [[ "$TARGET_PATH" == "${AGENTVAULT_DOCS}"* ]] || \
   [[ "$TARGET_PATH" == "${AGENTVAULT_HOME}"* ]] || \
   { [[ -n "$CUSTOM_VAULT" ]] && [[ "$TARGET_PATH" == "${CUSTOM_VAULT}"* ]]; }; then
  echo '{"decision": "allow"}'
  exit 0
fi

# 3. In balanced (default) policy, allow execution/worker models directly.
# In strict policy, model family alone does not exempt a root session — it must be a subagent,
# swarm worker, or post-exit_plan_mode execution phase.
if [[ "$DELEGATION_POLICY" != "strict" ]]; then
  MODEL_LOWER="$(echo "$MODEL_NAME" | tr '[:upper:]' '[:lower:]')"
  if [[ "$MODEL_LOWER" == *"neon"* ]] || [[ "$MODEL_LOWER" == *"helium"* ]] || [[ "$MODEL_LOWER" == *"flash"* ]] || [[ "$MODEL_LOWER" == *"lite"* ]] || [[ "$MODEL_LOWER" == *"hydrogen"* ]] || [[ "$MODEL_LOWER" == *"haiku"* ]]; then
    echo '{"decision": "allow"}'
    exit 0
  fi
fi

# 4. Check if conversation is a subagent, swarm worker, or active post-exit_plan_mode execution phase
IS_SUBAGENT="${IS_SUBAGENT:-${AGY_IS_SUBAGENT:-${IS_SWARM_WORKER:-0}}}"

if [[ "$IS_SUBAGENT" != "1" && "$IS_SUBAGENT" != "true" && -n "$TRANSCRIPT_PATH" && -f "$TRANSCRIPT_PATH" ]]; then
  TRANSCRIPT_CHECK="$(python3 -c '
import sys, json
first_input = ""
in_execution_phase = False
try:
    with open(sys.argv[1], encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            d = json.loads(line)
            stype = d.get("type", "")
            content = str(d.get("content", "") or "")
            if stype == "USER_INPUT":
                if not first_input:
                    first_input = content
                in_execution_phase = False
            elif "[plan review]" in content.lower():
                in_execution_phase = False
            elif stype == "PLANNER_RESPONSE":
                for tc in d.get("tool_calls") or []:
                    if isinstance(tc, dict) and tc.get("name") == "exit_plan_mode":
                        in_execution_phase = True
                        break
except Exception:
    pass
print("EXECUTION_PHASE" if in_execution_phase else first_input)
' "$TRANSCRIPT_PATH" 2>/dev/null || true)"

  if [[ "$TRANSCRIPT_CHECK" == "EXECUTION_PHASE" ]]; then
    IS_SUBAGENT=1
  elif echo "$TRANSCRIPT_CHECK" | grep -Eiq '(\[complexity:[[:space:]]*(low|med|high)\]|You are (Worker|a .* subagent|a swarm worker)|<SUBAGENT|<SWARM_BRIEF)'; then
    IS_SUBAGENT=1
  fi
fi

if [[ "$IS_SUBAGENT" == "1" || "$IS_SUBAGENT" == "true" ]]; then
  echo '{"decision": "allow"}'
  exit 0
fi

# 5. Root Orchestrator Gatekeeping
if [[ "$DELEGATION_POLICY" == "strict" ]]; then
  echo '{"decision": "deny", "reason": "ORCHESTRATOR VIOLATION (AGENTKIT_DELEGATION_POLICY=strict): Root session must not call edit_file/write_file on project files directly outside a post-exit_plan_mode execution phase. Delegate implementation to a worker subagent via invoke_subagent or a /swarm worker."}'
  exit 0
fi
echo '{"decision": "deny", "reason": "ORCHESTRATOR VIOLATION: Root session (Gemini Carbon / Gemini Argon / Claude Opus 5.5 / Claude Sonnet 5.5) must not call edit_file/write_file on project files directly outside a post-exit_plan_mode execution phase. Delegate implementation to a worker subagent via invoke_subagent(Model=\"flash\") or finalize the plan with exit_plan_mode."}'
exit 0
