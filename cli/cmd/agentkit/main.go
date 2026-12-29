package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cooper-Wallace/agentkit/cli/internal/apply"
	"github.com/Cooper-Wallace/agentkit/cli/internal/audit"
	"github.com/Cooper-Wallace/agentkit/cli/internal/catalog"
	"github.com/Cooper-Wallace/agentkit/cli/internal/diff"
	"github.com/Cooper-Wallace/agentkit/cli/internal/quota"
	"github.com/Cooper-Wallace/agentkit/cli/internal/template"
)

var version = "1.0.0"

func printHelp(w io.Writer) {
	fmt.Fprintf(w, `agentkit %s - Declarative AI Agent Harness Governance, Quota Telemetry, and Standardization.

Usage:
  agentkit <command> [options]

Commands:
  audit [options]
      Audit machine compliance against standardized agent directives, permissions, and tools.
      Options: --fix, --json, --harness <antigravity|antigravity-cli|antigravity-app>, --settings-path <path>, --app-config-path <path>, --project-dir <dir>, --data-dir <dir>, --from-source, --source-dir <dir>

  apply [options]
      Idempotently apply permissions, global directives, MCP servers, and orchestration profiles.
      Options: --dry-run, --harness <antigravity|antigravity-cli|antigravity-app>, --profile <name>, --settings-path <path>, --app-config-path <path>, --data-dir <dir>, --from-source, --source-dir <dir>

  diff [options]
      Diff local configuration against repository standard baselines.
      Options: --json, --harness <antigravity|antigravity-cli|antigravity-app>, --settings-path <path>, --app-config-path <path>

  profile [show|switch <name>]
      Inspect or switch the active multi-model cognitive orchestration profile.

  quota [status|route --complexity <low|med|high>|resolve-panel] [options]
      Inspect language model quota telemetry, route tasks, or resolve multi-model design review panel seats.
      Options: --json, --file <path>, --harness <antigravity|antigravity-app|antigravity-cli|claude-code|generic>, --seats <csv>

  template [options]
      Scaffold project-level agent directives or lifecycle hooks.
      Options: --type <agents|gemini|project-gemini|hook|evidence>, --target <dir>, --name <name>, --desc <desc>, --lang <lang>, --test <cmd>, --force

  snapshot [options]
      Export or display unmanaged local permissions and MCP servers.
      Options: --output <dir>, --json, --harness <antigravity|antigravity-cli|antigravity-app>, --settings-path <path>, --app-config-path <path>

  caffeine <command> [options]
      Manage ambient sleep inhibition, multi-agent lease arbitration, and OS-native desktop applets.
      Commands: status, daemon, notify, override, cancel, autostart, applet, log, watch

  wake [duration]
      Shorthand to force sleep inhibition lock ON (e.g. agentkit wake 1h).

  sleep
      Shorthand to release manual sleep inhibition lock.

  vault [status|init|ingest|sync|note] [options]
      Manage Obsidian AgentVault notes, ingest offline inputs, and sync project state.
      Options: --path <dir>, --project <name>, --dry-run, --no-push, --json, --section <name>, --content <text>, --tag <tag>

  task <subcommand> [options]
      Manage agent-native project task DAGs in AgentVault with GitHub Issues sync.
      Subcommands: add, list, show, ready, claim, done, update, dep, note, graph, sync, import, promote, compact, canvas

  hook <guard-quota|notify-wake|filter-and-wrap|headroom-wrap|task-session-sync|guard-task-files> [options]
      Execute native Go harness lifecycle hooks (quota guard, wake notify, Headroom CCR, task sync & file guard).

  update [options]
      Inspect and self-update agentkit from official GitHub Releases (SHA-256 verified).
      Options: --check, --force, --dry-run, --version <vX.Y.Z>, --json, --help

  version, -v, --version
      Print agentkit version.

  help, -h, --help
      Show this help message.
`, version)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		printHelp(stdout)
		return 1
	}

	command := args[0]
	cmdArgs := args[1:]

	switch command {
	case "help", "-h", "--help":
		printHelp(stdout)
		return 0

	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "agentkit version %s\n", version)
		return 0

	case "audit":
		return runAudit(cmdArgs, stdout, stderr)

	case "apply":
		return runApply(cmdArgs, stdout, stderr)

	case "diff":
		return runDiff(cmdArgs, stdout, stderr)

	case "profile":
		return runProfile(cmdArgs, stdout, stderr)

	case "quota":
		return runQuota(cmdArgs, stdout, stderr)

	case "template":
		return runTemplate(cmdArgs, stdout, stderr)

	case "snapshot":
		return runSnapshot(cmdArgs, stdout, stderr)

	case "caffeine":
		return RunCaffeine("caffeine", cmdArgs, stdout, stderr)

	case "wake":
		return RunCaffeine("wake", cmdArgs, stdout, stderr)

	case "sleep":
		return RunCaffeine("sleep", cmdArgs, stdout, stderr)

	case "vault":
		return runVault(cmdArgs, stdout, stderr)

	case "task":
		return runTask(cmdArgs, stdout, stderr)

	case "hook":
		return runHook(cmdArgs, stdout, stderr)

	case "update":
		return runUpdate(cmdArgs, stdout, stderr)

	default:
		fmt.Fprintf(stderr, "Unknown command: %s\n", command)
		printHelp(stderr)
		return 1
	}
}

func runAudit(args []string, stdout, stderr io.Writer) int {
	opts := audit.AuditOptions{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--json":
			opts.JSON = true
		case "--fix":
			opts.Fix = true
		case "--verbose", "-v":
			opts.Verbose = true
		case "--settings-path":
			if i+1 < len(args) {
				i++
				opts.SettingsPath = args[i]
			}
		case "--app-config-path":
			if i+1 < len(args) {
				i++
				opts.AppConfigPath = args[i]
			}
		case "--mcp-path":
			if i+1 < len(args) {
				i++
				opts.MCPPath = args[i]
			}
		case "--project-dir":
			if i+1 < len(args) {
				i++
				opts.ProjectDir = args[i]
			}
		case "--harness":
			if i+1 < len(args) {
				i++
				opts.Harness = args[i]
			}
		case "--data-dir":
			if i+1 < len(args) {
				i++
				opts.DataDir = args[i]
			}
		case "--from-source":
			opts.FromSource = true
		case "--source-dir":
			if i+1 < len(args) {
				i++
				opts.SourceDir = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--settings-path=") {
				opts.SettingsPath = strings.TrimPrefix(arg, "--settings-path=")
			} else if strings.HasPrefix(arg, "--app-config-path=") {
				opts.AppConfigPath = strings.TrimPrefix(arg, "--app-config-path=")
			} else if strings.HasPrefix(arg, "--mcp-path=") {
				opts.MCPPath = strings.TrimPrefix(arg, "--mcp-path=")
			} else if strings.HasPrefix(arg, "--project-dir=") {
				opts.ProjectDir = strings.TrimPrefix(arg, "--project-dir=")
			} else if strings.HasPrefix(arg, "--harness=") {
				opts.Harness = strings.TrimPrefix(arg, "--harness=")
			} else if strings.HasPrefix(arg, "--data-dir=") {
				opts.DataDir = strings.TrimPrefix(arg, "--data-dir=")
			} else if strings.HasPrefix(arg, "--source-dir=") {
				opts.SourceDir = strings.TrimPrefix(arg, "--source-dir=")
			}
		}
	}

	res, err := audit.Run(opts)
	if err != nil {
		fmt.Fprintf(stderr, "Audit error: %v\n", err)
		return 1
	}

	if opts.JSON {
		data, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "JSON marshal error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
	} else {
		fmt.Fprint(stdout, audit.FormatAudit(res))
	}

	if res.Compliant {
		return 0
	}
	return 1
}

func runApply(args []string, stdout, stderr io.Writer) int {
	opts := apply.ApplyOptions{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--dry-run":
			opts.DryRun = true
		case "--no-backup":
			opts.NoBackup = true
		case "--no-mcp":
			opts.NoMCP = true
		case "--no-plugins":
			opts.NoPlugins = true
		case "--link-home":
			opts.LinkHome = true
		case "--profile", "--model-profile":
			if i+1 < len(args) {
				i++
				opts.ModelProfile = args[i]
			}
		case "--settings-path":
			if i+1 < len(args) {
				i++
				opts.SettingsPath = args[i]
			}
		case "--app-config-path":
			if i+1 < len(args) {
				i++
				opts.AppConfigPath = args[i]
			}
		case "--harness":
			if i+1 < len(args) {
				i++
				opts.Harness = args[i]
			}
		case "--data-dir":
			if i+1 < len(args) {
				i++
				opts.DataDir = args[i]
			}
		case "--from-source":
			opts.FromSource = true
		case "--source-dir":
			if i+1 < len(args) {
				i++
				opts.SourceDir = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--profile=") {
				opts.ModelProfile = strings.TrimPrefix(arg, "--profile=")
			} else if strings.HasPrefix(arg, "--model-profile=") {
				opts.ModelProfile = strings.TrimPrefix(arg, "--model-profile=")
			} else if strings.HasPrefix(arg, "--settings-path=") {
				opts.SettingsPath = strings.TrimPrefix(arg, "--settings-path=")
			} else if strings.HasPrefix(arg, "--app-config-path=") {
				opts.AppConfigPath = strings.TrimPrefix(arg, "--app-config-path=")
			} else if strings.HasPrefix(arg, "--harness=") {
				opts.Harness = strings.TrimPrefix(arg, "--harness=")
			} else if strings.HasPrefix(arg, "--data-dir=") {
				opts.DataDir = strings.TrimPrefix(arg, "--data-dir=")
			} else if strings.HasPrefix(arg, "--source-dir=") {
				opts.SourceDir = strings.TrimPrefix(arg, "--source-dir=")
			}
		}
	}

	res, err := apply.Apply(opts)
	if err != nil {
		fmt.Fprintf(stderr, "Apply error: %v\n", err)
		return 1
	}

	for _, msg := range res.Messages {
		fmt.Fprintln(stdout, msg)
	}
	if opts.DryRun {
		fmt.Fprintln(stdout, "\n[DRY-RUN] Preview complete. No files were modified.")
	} else {
		fmt.Fprintf(stdout, "\n[SUCCESS] Standardization successfully applied! (Active profile: %s)\n", res.ConfiguredProfile)
	}
	return 0
}

func runDiff(args []string, stdout, stderr io.Writer) int {
	opts := diff.DiffOptions{}
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--json":
			asJSON = true
		case "--no-mcp":
			opts.NoMCP = true
		case "--settings-path":
			if i+1 < len(args) {
				i++
				opts.SettingsPath = args[i]
			}
		case "--app-config-path":
			if i+1 < len(args) {
				i++
				opts.AppConfigPath = args[i]
			}
		case "--mcp-path":
			if i+1 < len(args) {
				i++
				opts.MCPPath = args[i]
			}
		case "--harness":
			if i+1 < len(args) {
				i++
				opts.Harness = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--settings-path=") {
				opts.SettingsPath = strings.TrimPrefix(arg, "--settings-path=")
			} else if strings.HasPrefix(arg, "--app-config-path=") {
				opts.AppConfigPath = strings.TrimPrefix(arg, "--app-config-path=")
			} else if strings.HasPrefix(arg, "--mcp-path=") {
				opts.MCPPath = strings.TrimPrefix(arg, "--mcp-path=")
			} else if strings.HasPrefix(arg, "--harness=") {
				opts.Harness = strings.TrimPrefix(arg, "--harness=")
			}
		}
	}

	res, err := diff.Diff(opts)
	if err != nil {
		fmt.Fprintf(stderr, "Diff error: %v\n", err)
		return 1
	}

	if asJSON {
		data, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			fmt.Fprintf(stderr, "JSON marshal error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
	} else {
		fmt.Fprint(stdout, diff.FormatDiff(res))
	}
	return 0
}

func runProfile(args []string, stdout, stderr io.Writer) int {
	profCat, err := catalog.LoadEmbeddedProfiles()
	if err != nil {
		fmt.Fprintf(stderr, "Load profiles catalog error: %v\n", err)
		return 1
	}

	subcmd := "show"
	var targetProfile string
	applyOpts := apply.ApplyOptions{
		NoMCP:       true,
		NoPlugins:   true,
		ProfileOnly: true,
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--dry-run":
			applyOpts.DryRun = true
		case "--settings-path":
			if i+1 < len(args) {
				i++
				applyOpts.SettingsPath = args[i]
			}
		case "--gemini-dir":
			if i+1 < len(args) {
				i++
				applyOpts.GeminiDir = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--settings-path=") {
				applyOpts.SettingsPath = strings.TrimPrefix(arg, "--settings-path=")
			} else if strings.HasPrefix(arg, "--gemini-dir=") {
				applyOpts.GeminiDir = strings.TrimPrefix(arg, "--gemini-dir=")
			} else if subcmd == "show" {
				subcmd = arg
			} else if targetProfile == "" {
				targetProfile = arg
			}
		}
	}

	switch subcmd {
	case "show", "list":
		fmt.Fprintln(stdout, "Available Multi-Model Cognitive Orchestration Profiles:")
		for name, p := range profCat.Profiles {
			defMark := ""
			if name == profCat.DefaultProfile {
				defMark = " (default)"
			}
			fmt.Fprintf(stdout, "\n• %s%s:\n    Description: %s\n    Root Model:  %s\n    Worker:      %s\n",
				name, defMark, p.Description, p.RootModel, p.WorkerModel)
		}
		return 0

	case "switch":
		if targetProfile == "" {
			fmt.Fprintln(stderr, "Profile name required. Usage: agentkit profile switch <name>")
			return 1
		}
		// Resolve alias
		if alias, ok := profCat.DeprecatedAliases[targetProfile]; ok {
			fmt.Fprintf(stderr, "Warning: '%s' is deprecated, using '%s'\n", targetProfile, alias)
			targetProfile = alias
		}
		if _, ok := profCat.Profiles[targetProfile]; !ok {
			fmt.Fprintf(stderr, "Unknown profile: %s\n", targetProfile)
			return 1
		}
		applyOpts.ModelProfile = targetProfile
		res, err := apply.Apply(applyOpts)
		if err != nil {
			fmt.Fprintf(stderr, "Failed to switch profile: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Switched active orchestration profile to: %s\n", res.ConfiguredProfile)
		return 0

	default:
		// Check if argument is a profile name directly
		if alias, ok := profCat.DeprecatedAliases[subcmd]; ok {
			subcmd = alias
		}
		if _, ok := profCat.Profiles[subcmd]; ok {
			applyOpts.ModelProfile = subcmd
			res, err := apply.Apply(applyOpts)
			if err != nil {
				fmt.Fprintf(stderr, "Failed to switch profile: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "Switched active orchestration profile to: %s\n", res.ConfiguredProfile)
			return 0
		}
		fmt.Fprintf(stderr, "Unknown profile subcommand or profile: %s\n", subcmd)
		return 1
	}
}

func runQuota(args []string, stdout, stderr io.Writer) int {
	subcmd := "status"
	var complexity string
	var quotaFile string
	var harness string
	var seatsCSV string
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "status":
			subcmd = "status"
		case "route":
			subcmd = "route"
		case "resolve-panel":
			subcmd = "resolve-panel"
		case "--json":
			asJSON = true
		case "--file":
			if i+1 < len(args) {
				i++
				quotaFile = args[i]
			}
		case "--complexity":
			if i+1 < len(args) {
				i++
				complexity = args[i]
			}
		case "--harness":
			if i+1 < len(args) {
				i++
				harness = args[i]
			}
		case "--seats":
			if i+1 < len(args) {
				i++
				seatsCSV = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--complexity=") {
				complexity = strings.TrimPrefix(arg, "--complexity=")
			} else if strings.HasPrefix(arg, "--file=") {
				quotaFile = strings.TrimPrefix(arg, "--file=")
			} else if strings.HasPrefix(arg, "--harness=") {
				harness = strings.TrimPrefix(arg, "--harness=")
			} else if strings.HasPrefix(arg, "--seats=") {
				seatsCSV = strings.TrimPrefix(arg, "--seats=")
			}
		}
	}

	if subcmd == "status" {
		status, err := quota.Status(quotaFile)
		if err != nil {
			fmt.Fprintf(stderr, "Quota status error: %v\n", err)
			return 1
		}
		if asJSON {
			data, _ := json.MarshalIndent(status, "", "  ")
			fmt.Fprintln(stdout, string(data))
		} else {
			fmt.Fprint(stdout, quota.FormatStatusTable(status))
		}
		return 0
	}

	if subcmd == "route" {
		if complexity == "" {
			fmt.Fprintln(stderr, "Complexity flag required. Usage: agentkit quota route --complexity <low|med|high>")
			return 1
		}
		res, err := quota.Route(quotaFile, complexity)
		if err != nil {
			fmt.Fprintf(stderr, "Quota route error: %v\n", err)
			return 1
		}
		if asJSON {
			data, _ := json.MarshalIndent(res, "", "  ")
			fmt.Fprintln(stdout, string(data))
		} else {
			fmt.Fprintf(stdout, "Model:  %s\nGroup:  %s\nReason: %s\n", res.Model, res.Group, res.Reason)
		}
		return 0
	}

	if subcmd == "resolve-panel" {
		var seats []string
		if strings.TrimSpace(seatsCSV) != "" {
			for _, part := range strings.Split(seatsCSV, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					seats = append(seats, trimmed)
				}
			}
		}
		res, err := quota.ResolvePanel(quota.PanelOptions{
			QuotaFile: quotaFile,
			Harness:   harness,
			Seats:     seats,
		})
		if err != nil {
			fmt.Fprintf(stderr, "Quota resolve-panel error: %v\n", err)
			return 1
		}
		if asJSON {
			data, _ := json.MarshalIndent(res, "", "  ")
			fmt.Fprintln(stdout, string(data))
		} else {
			fmt.Fprint(stdout, quota.FormatPanelTable(res))
		}
		return 0
	}

	return 1
}

func runTemplate(args []string, stdout, stderr io.Writer) int {
	opts := template.Options{Type: "agents"}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--legacy":
			opts.Type = "gemini"
		case "--force", "-f":
			opts.Force = true
		case "-t", "--type":
			if i+1 < len(args) {
				i++
				opts.Type = args[i]
			}
		case "--target", "--output", "-o":
			if i+1 < len(args) {
				i++
				opts.TargetDir = args[i]
			}
		case "-n", "--name":
			if i+1 < len(args) {
				i++
				opts.ProjectName = args[i]
			}
		case "-d", "--desc", "--description":
			if i+1 < len(args) {
				i++
				opts.Description = args[i]
			}
		case "-l", "--lang", "--language":
			if i+1 < len(args) {
				i++
				opts.Language = args[i]
			}
		case "--test":
			if i+1 < len(args) {
				i++
				opts.TestCommand = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--type=") {
				opts.Type = strings.TrimPrefix(arg, "--type=")
			} else if strings.HasPrefix(arg, "--target=") {
				opts.TargetDir = strings.TrimPrefix(arg, "--target=")
			} else if strings.HasPrefix(arg, "--output=") {
				opts.TargetDir = strings.TrimPrefix(arg, "--output=")
			} else if strings.HasPrefix(arg, "--name=") {
				opts.ProjectName = strings.TrimPrefix(arg, "--name=")
			} else if strings.HasPrefix(arg, "--desc=") {
				opts.Description = strings.TrimPrefix(arg, "--desc=")
			}
		}
	}

	if err := template.Scaffold(opts); err != nil {
		fmt.Fprintf(stderr, "Template error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Scaffolded %s template in %s\n", opts.Type, opts.TargetDir)
	return 0
}

func runSnapshot(args []string, stdout, stderr io.Writer) int {
	var outputDir string
	var settingsPath string
	var appConfigPath string
	var harness string
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch arg {
		case "--json":
			asJSON = true
		case "--output", "-o":
			if i+1 < len(args) {
				i++
				outputDir = args[i]
			}
		case "--settings-path":
			if i+1 < len(args) {
				i++
				settingsPath = args[i]
			}
		case "--app-config-path":
			if i+1 < len(args) {
				i++
				appConfigPath = args[i]
			}
		case "--harness":
			if i+1 < len(args) {
				i++
				harness = args[i]
			}
		default:
			if strings.HasPrefix(arg, "--output=") {
				outputDir = strings.TrimPrefix(arg, "--output=")
			} else if strings.HasPrefix(arg, "--settings-path=") {
				settingsPath = strings.TrimPrefix(arg, "--settings-path=")
			} else if strings.HasPrefix(arg, "--app-config-path=") {
				appConfigPath = strings.TrimPrefix(arg, "--app-config-path=")
			} else if strings.HasPrefix(arg, "--harness=") {
				harness = strings.TrimPrefix(arg, "--harness=")
			}
		}
	}

	dRes, err := diff.Diff(diff.DiffOptions{
		Harness:       harness,
		SettingsPath:  settingsPath,
		AppConfigPath: appConfigPath,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Snapshot error: %v\n", err)
		return 1
	}

	snapshotData := map[string]interface{}{
		"unmanaged_permissions": dRes.CustomPermissions,
		"unmanaged_mcp_servers": dRes.CustomMCPServers,
	}
	if dRes.AppConfigPath != "" {
		snapshotData["unmanaged_app_permissions"] = dRes.AppCustomPermissions
	}

	if asJSON {
		data, _ := json.MarshalIndent(snapshotData, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return 0
	}

	if outputDir != "" {
		_ = os.MkdirAll(outputDir, 0755)
		data, _ := json.MarshalIndent(snapshotData, "", "  ")
		outFile := filepath.Join(outputDir, "snapshot.json")
		if err := os.WriteFile(outFile, data, 0644); err != nil {
			fmt.Fprintf(stderr, "Failed to write snapshot file: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Snapshot saved to: %s\n", outFile)
		return 0
	}

	fmt.Fprintln(stdout, "Snapshot: Unmanaged Local Configurations")
	if len(dRes.CustomPermissions) == 0 {
		fmt.Fprintln(stdout, "  No unmanaged permissions found.")
	} else {
		fmt.Fprintf(stdout, "  Found %d unmanaged permissions:\n", len(dRes.CustomPermissions))
		for _, p := range dRes.CustomPermissions {
			fmt.Fprintf(stdout, "    • %s\n", p)
		}
	}
	if dRes.AppConfigPath != "" {
		if len(dRes.AppCustomPermissions) == 0 {
			fmt.Fprintln(stdout, "  No unmanaged App permissions found.")
		} else {
			fmt.Fprintf(stdout, "  Found %d unmanaged App permissions:\n", len(dRes.AppCustomPermissions))
			for _, p := range dRes.AppCustomPermissions {
				fmt.Fprintf(stdout, "    • %s\n", p)
			}
		}
	}
	if len(dRes.CustomMCPServers) == 0 {
		fmt.Fprintln(stdout, "  No unmanaged MCP servers found.")
	} else {
		fmt.Fprintf(stdout, "  Found %d unmanaged MCP servers:\n", len(dRes.CustomMCPServers))
		for _, s := range dRes.CustomMCPServers {
			fmt.Fprintf(stdout, "    • %s\n", s)
		}
	}
	return 0
}
