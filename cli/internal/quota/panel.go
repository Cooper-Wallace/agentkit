package quota

import (
	"fmt"
	"strings"

	"github.com/Cooper-Wallace/agentkit/cli/internal/catalog"
)

// PanelOptions configures multi-model design review panel seat resolution.
type PanelOptions struct {
	QuotaFile string
	Harness   string
	Seats     []string
}

// PanelSeatAssignment describes a resolved seat for a multi-model design review panel.
type PanelSeatAssignment struct {
	Seat             string  `json:"seat"`
	Tier             string  `json:"tier"`
	Focus            string  `json:"focus"`
	Model            string  `json:"model"`
	SubagentAlias    string  `json:"subagent_alias,omitempty"`
	Family           string  `json:"family"`
	RemainingPercent float64 `json:"remaining_percent"`
	DegradedFallback bool    `json:"degraded_fallback"`
	Reason           string  `json:"reason"`
}

// PanelResolution summarizes the resolved panel seats, family diversity, and quota health.
type PanelResolution struct {
	Harness          string                `json:"harness"`
	Seats            []PanelSeatAssignment `json:"seats"`
	DistinctFamilies []string              `json:"distinct_families"`
	DiversityMet     bool                  `json:"diversity_met"`
	WrapupNeeded     bool                  `json:"wrapup_needed"`
	EarliestReset    string                `json:"earliest_reset"`
}

type panelSeatSpec struct {
	Name                  string
	Tier                  string
	Focus                 string
	RequireDistinctFamily bool
	PreferredFamilies     []string
}

var canonicalPanelSeats = map[string]panelSeatSpec{
	"architect": {
		Name:                  "architect",
		Tier:                  "frontier",
		Focus:                 "architecture, invariants, coupling, and failure modes",
		RequireDistinctFamily: false,
		PreferredFamilies:     []string{"argon", "gemini", "claude"},
	},
	"adversarial-critic": {
		Name:                  "adversarial-critic",
		Tier:                  "adversarial",
		Focus:                 "security boundaries, concurrency races, edge cases, and rollback safety",
		RequireDistinctFamily: true,
		PreferredFamilies:     []string{"claude", "argon", "gemini"},
	},
	"pragmatist": {
		Name:                  "pragmatist",
		Tier:                  "balanced",
		Focus:                 "simplicity, developer experience, testability, and delivery velocity",
		RequireDistinctFamily: false,
		PreferredFamilies:     []string{"gemini", "claude", "argon"},
	},
}

var defaultPanelSeatOrder = []string{"architect", "adversarial-critic", "pragmatist"}

type harnessModelBinding struct {
	DisplayModel  string
	SubagentAlias string
}

func normalizePanelHarness(raw string) (string, string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "antigravity", "all":
		return "antigravity", "antigravity", nil
	case "antigravity-app", "app":
		return "antigravity-app", "antigravity", nil
	case "antigravity-cli", "cli", "agy":
		return "antigravity-cli", "antigravity", nil
	case "claude-code", "claude":
		return "claude-code", "claude-code", nil
	case "generic":
		return "generic", "generic", nil
	default:
		return "", "", fmt.Errorf("unsupported panel harness %q (supported: antigravity, antigravity-app, antigravity-cli, claude-code, generic)", raw)
	}
}

func bindModelForHarness(adapter, family, tier string) harnessModelBinding {
	switch adapter {
	case "antigravity":
		switch family {
		case "argon":
			if tier == "balanced" {
				return harnessModelBinding{DisplayModel: "Gemini Carbon (Medium)", SubagentAlias: "pro"}
			}
			return harnessModelBinding{DisplayModel: "Gemini Carbon (High)", SubagentAlias: "pro"}
		case "claude":
			if tier == "balanced" {
				return harnessModelBinding{DisplayModel: "Claude Sonnet 5.5", SubagentAlias: "inherit"}
			}
			return harnessModelBinding{DisplayModel: "Claude Opus 5.5", SubagentAlias: "inherit"}
		default: // "gemini"
			switch tier {
			case "frontier":
				return harnessModelBinding{DisplayModel: "Gemini Neon (High)", SubagentAlias: "flash"}
			case "adversarial":
				return harnessModelBinding{DisplayModel: "Gemini Neon (XHigh)", SubagentAlias: "flash"}
			default:
				return harnessModelBinding{DisplayModel: "Gemini Helium (High)", SubagentAlias: "flash"}
			}
		}

	case "claude-code":
		switch tier {
		case "frontier", "adversarial":
			return harnessModelBinding{DisplayModel: "opus", SubagentAlias: "opus"}
		default:
			return harnessModelBinding{DisplayModel: "sonnet", SubagentAlias: "sonnet"}
		}

	default: // "generic"
		return harnessModelBinding{
			DisplayModel:  fmt.Sprintf("tier:%s", tier),
			SubagentAlias: tier,
		}
	}
}

// ResolvePanel resolves model-agnostic design review panel seats to healthy, diverse
// concrete models for the requested harness based on current quota telemetry.
func ResolvePanel(opts PanelOptions) (PanelResolution, error) {
	displayHarness, adapter, err := normalizePanelHarness(opts.Harness)
	if err != nil {
		return PanelResolution{}, err
	}

	seatNames := opts.Seats
	if len(seatNames) == 0 {
		seatNames = defaultPanelSeatOrder
	}

	specs := make([]panelSeatSpec, 0, len(seatNames))
	for _, rawSeat := range seatNames {
		key := strings.ToLower(strings.TrimSpace(rawSeat))
		if key == "" {
			continue
		}
		spec, ok := canonicalPanelSeats[key]
		if !ok {
			return PanelResolution{}, fmt.Errorf("unknown panel seat %q (supported: architect, adversarial-critic, pragmatist)", rawSeat)
		}
		specs = append(specs, spec)
	}
	if len(specs) == 0 {
		return PanelResolution{}, fmt.Errorf("at least one panel seat is required")
	}

	status, err := Status(opts.QuotaFile)
	if err != nil {
		return PanelResolution{}, err
	}

	quotaCat, _ := catalog.LoadEmbeddedQuota()
	switchThresh := 0.15
	if quotaCat != nil && quotaCat.Thresholds.SwitchThreshold > 0 {
		switchThresh = quotaCat.Thresholds.SwitchThreshold
	}

	usedFamilies := make(map[string]bool)
	assignments := make([]PanelSeatAssignment, 0, len(specs))
	distinctSet := make(map[string]bool)
	var distinctList []string

	for _, spec := range specs {
		chosenFamily := ""
		degradedFallback := false
		reason := ""

		switch adapter {
		case "claude-code":
			chosenFamily = "claude"
			rem := status.Groups["claude"].RemainingFraction
			if rem <= switchThresh {
				degradedFallback = true
				reason = fmt.Sprintf("Claude quota degraded (%.1f%%); assigned %s within claude-code harness", status.Groups["claude"].RemainingPercent, spec.Tier)
			} else {
				reason = fmt.Sprintf("Assigned %s tier on claude-code harness (claude %.1f%%)", spec.Tier, status.Groups["claude"].RemainingPercent)
			}

		case "generic":
			chosenFamily = spec.PreferredFamilies[0]
			reason = fmt.Sprintf("Abstract %s tier binding for generic harness", spec.Tier)

		default: // "antigravity"
			// Pass 1: healthy preferred family respecting distinct-family preference
			if spec.RequireDistinctFamily {
				for _, fam := range spec.PreferredFamilies {
					if !usedFamilies[fam] && status.Groups[fam].RemainingFraction > switchThresh {
						chosenFamily = fam
						reason = fmt.Sprintf("Selected distinct healthy family %s (%.1f%%) for %s seat", fam, status.Groups[fam].RemainingPercent, spec.Name)
						break
					}
				}
			}
			// Pass 2: any healthy preferred family
			if chosenFamily == "" {
				for _, fam := range spec.PreferredFamilies {
					if status.Groups[fam].RemainingFraction > switchThresh {
						chosenFamily = fam
						if fam != spec.PreferredFamilies[0] {
							degradedFallback = true
							reason = fmt.Sprintf("Primary family %s degraded (%.1f%%); fell back to healthy %s (%.1f%%)",
								spec.PreferredFamilies[0], status.Groups[spec.PreferredFamilies[0]].RemainingPercent,
								fam, status.Groups[fam].RemainingPercent)
						} else {
							reason = fmt.Sprintf("Selected healthy primary family %s (%.1f%%) for %s seat", fam, status.Groups[fam].RemainingPercent, spec.Name)
						}
						break
					}
				}
			}
			// Pass 3: all families degraded — pick highest remaining fraction
			if chosenFamily == "" {
				degradedFallback = true
				bestFam := spec.PreferredFamilies[0]
				bestFrac := -1.0
				for _, fam := range spec.PreferredFamilies {
					if rem := status.Groups[fam].RemainingFraction; rem > bestFrac {
						bestFrac = rem
						bestFam = fam
					}
				}
				chosenFamily = bestFam
				reason = fmt.Sprintf("All quota groups degraded; assigned highest remaining family %s (%.1f%%)", bestFam, status.Groups[bestFam].RemainingPercent)
			}
		}

		usedFamilies[chosenFamily] = true
		if !distinctSet[chosenFamily] {
			distinctSet[chosenFamily] = true
			distinctList = append(distinctList, chosenFamily)
		}

		binding := bindModelForHarness(adapter, chosenFamily, spec.Tier)
		assignments = append(assignments, PanelSeatAssignment{
			Seat:             spec.Name,
			Tier:             spec.Tier,
			Focus:            spec.Focus,
			Model:            binding.DisplayModel,
			SubagentAlias:    binding.SubagentAlias,
			Family:           chosenFamily,
			RemainingPercent: status.Groups[chosenFamily].RemainingPercent,
			DegradedFallback: degradedFallback,
			Reason:           reason,
		})
	}

	diversityMet := len(specs) < 2 || len(distinctList) >= 2

	return PanelResolution{
		Harness:          displayHarness,
		Seats:            assignments,
		DistinctFamilies: distinctList,
		DiversityMet:     diversityMet,
		WrapupNeeded:     status.WrapupNeeded,
		EarliestReset:    status.EarliestReset,
	}, nil
}

// FormatPanelTable renders a PanelResolution as a readable terminal table.
func FormatPanelTable(res PanelResolution) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("Design Review Panel Resolution (harness: %s, diversity_met: %v, wrapup_needed: %v)\n",
		res.Harness, res.DiversityMet, res.WrapupNeeded))

	headers := []string{"Seat", "Tier", "Model", "Family", "Quota %"}
	rows := make([][]string, 0, len(res.Seats))
	for _, s := range res.Seats {
		rows = append(rows, []string{
			s.Seat,
			s.Tier,
			s.Model,
			s.Family,
			fmt.Sprintf("%.1f%%", s.RemainingPercent),
		})
	}

	colWidths := make([]int, len(headers))
	for i, h := range headers {
		colWidths[i] = len(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if len(cell) > colWidths[i] {
				colWidths[i] = len(cell)
			}
		}
	}

	for i, h := range headers {
		if i > 0 {
			sb.WriteString("  ")
		}
		sb.WriteString(fmt.Sprintf("%-*s", colWidths[i], h))
	}
	sb.WriteString("\n")
	for i, w := range colWidths {
		if i > 0 {
			sb.WriteString("  ")
		}
		sb.WriteString(strings.Repeat("-", w))
	}
	sb.WriteString("\n")
	for _, row := range rows {
		for i, cell := range row {
			if i > 0 {
				sb.WriteString("  ")
			}
			sb.WriteString(fmt.Sprintf("%-*s", colWidths[i], cell))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}
