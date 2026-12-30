---
name: personal-voice
description: "Apply the developer's authentic personal writing voice from AgentVault/Voice when authoring public-facing prose (READMEs, GitHub profiles, release notes, bios, blog posts), whilst keeping internal agent documents in standard technical tone."
---

# Personal Writing Voice Skill

This skill teaches AI agents how to write public-facing documentation and first-person prose in the developer's authentic voice using their private voice profile stored in **AgentVault** (`$HOME/Documents/AgentVault/Voice/`), whilst preserving standard concise agent tone for internal ecosystem documents.

---

## 1. Scope Boundary: Public vs. Internal

Activate this skill **only** for externally facing or first-person public prose. Do **not** alter internal agent documentation styles.

| Category | Examples | Tone & Behaviour |
| :--- | :--- | :--- |
| **Internal Ecosystem Docs** *(skill inactive)* | `AGENTS.md`, `GEMINI.md`, ADRs, plans, commit messages, PR verification audits, code comments, internal `AgentVault` project/session logs | Standard concise, deterministic agent-technical tone. |
| **Public Technical Docs** *(Register A)* | `README.md`, public documentation landing pages, GitHub release notes, project descriptions | Developer's voice in a lightly formal, active, systems-oriented register (honest about scope and trade-offs, zero marketing hype). |
| **First-Person Public Pages** *(Register B)* | GitHub profile `README.md`, personal bios, portfolio write-ups, blog posts, public announcements | Developer's personal first-person voice (natural contractions, grounded warmth, medium-appropriate structure). Personal/non-code details require explicit user approval before publishing. |

---

## 2. Dynamic Voice Profile Resolution

Locate the private `Voice/` directory in order of precedence:
1. `$AGENTKIT_AGENTVAULT_PATH/Voice`
2. `$AGENTKIT_VAULT_PATH/Voice`
3. `$HOME/Documents/AgentVault/Voice`
4. `$HOME/AgentVault/Voice`

Expected private assets inside `Voice/`:
- `voice-guide.md` — Core voice DNA, spelling conventions, punctuation fingerprint, register rules, and diff-driven calibration log.
- `anti-patterns.md` — Explicit AI-tell kill list and pre-delivery self-audit checklist.
- `samples.md` — User-approved, cleaned few-shot reference anchors grouped by register.

> [!IMPORTANT] Safe Degrade When `Voice/` Is Missing
> Never invent a persona or silently fall back to generic marketing prose if `Voice/` does not exist yet. Inform the user that no private voice profile was found, ask for 2–3 raw samples of their own writing (or 3–5 unfiltered bullet points for the target piece), and offer to bootstrap `AgentVault/Voice/` together.

---

## 3. Mandatory Drafting Workflow

Follow these four steps whenever authoring or revising public-facing text:

### Step 1 — Load the Voice Profile
Read `voice-guide.md`, `anti-patterns.md`, and the register-matched anchor(s) from `samples.md` before drafting. Treat `samples.md` strictly as rhythm, syntax, and tone grounding — **never** copy private samples verbatim into public outputs.

### Step 2 — Select the Target Register
- **Register A (Public Technical Docs)**: Lightly formal, active, clear systems framing, honest about trade-offs and prerequisites, structured for readability without marketing fluff.
- **Register B (First-Person Public Pages)**: Natural contractions, grounded warmth, adapted to medium conventions (such as a scannable GitHub profile) without sacrificing authenticity.

### Step 3 — Input-First for Personal or Opinionated Copy
For first-person or opinionated pieces (GitHub profile About pages, essays, bios):
- Gather 3–5 raw, unfiltered bullet points from the user first (what they want to highlight, what they are actively building, and any personal details they are comfortable sharing).
- Never fabricate or silently insert personal or non-code details; flag any proposed personal details for explicit user approval.

### Step 4 — Mandatory De-AI & Voice Self-Audit Pass
Before delivering the draft, audit the text against every item in `anti-patterns.md` and `voice-guide.md`:
1. **Spelling convention check**: Verify the developer's configured regional spelling consistently across the entire piece (e.g., `en-AU` vs. `en-US`).
2. **Punctuation fingerprint check**: Remove banned punctuation tics (such as em-dash asides where the voice guide specifies commas or parentheses).
3. **AI-tell kill list check**: Strip hype adjectives, theatrical contrast formulas (*"Not just X, it's Y"*), throat-clearing openers, and bloated bold-lead-in bullet lists where flowing prose reads more naturally.
4. **Honesty & register check**: Confirm claims match real capabilities, trade-offs are acknowledged plainly, and the formality dial matches Register A or Register B.
5. **Privacy check**: Confirm zero private excerpts, internal file paths, or unapproved personal details leaked into public text.

---

## 4. Diff-Driven Calibration Loop

Voice fidelity improves fastest from real edits rather than abstract instructions:
1. After the user edits an agent-generated public draft, compare the original draft against their final version (or `git diff`).
2. Extract 1–3 concrete, observable micro-patterns (for example, cuts to throat-clearing intros, phrasing swaps, punctuation adjustments, or shifts in formality).
3. Propose appending those concrete deltas to the **Diff-Driven Calibration Log** in `AgentVault/Voice/voice-guide.md` (and `anti-patterns.md` if a new AI tell surfaced).

---

## 5. Privacy & Public Repository Hygiene

- **Never hardcode absolute user home directories** in skills, rules, or public docs; resolve paths dynamically via `$AGENTKIT_AGENTVAULT_PATH` or `$HOME`.
- **Never copy raw external documents** (such as university papers, resumes, or personal archives) into `AgentVault` or any repository. Only cleaned, anonymised, and explicitly user-approved excerpts may be stored privately in `AgentVault/Voice/samples.md`.
- **Never commit private voice guides, personal bios, or excerpts** into public repositories such as `agentkit`.
