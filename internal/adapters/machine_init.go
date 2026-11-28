package adapters

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"smem/internal/memdir"
	"smem/internal/workspace"
)

// DiscoveredMemorySource describes one native agent memory directory mapped to a project or global scope.
type DiscoveredMemorySource struct {
	Agent           string       `json:"agent"`
	Label           string       `json:"label"`
	Source          string       `json:"source"`
	Dir             string       `json:"dir"`
	Scope           memdir.Scope `json:"scope"`
	TotalCount      int          `json:"total_count"`
	PendingCount    int          `json:"pending_count"`
	DefaultSelected bool         `json:"default_selected"`
	Selected        bool         `json:"selected"`
}

// DiscoveredProject represents a deduplicated local Git repository (with worktrees merged by RepoID).
type DiscoveredProject struct {
	RepoID            string                   `json:"repo_id"`
	Name              string                   `json:"name"`
	MainRepoRoot      string                   `json:"main_repo_root"`
	Worktrees         []string                 `json:"worktrees,omitempty"`
	ProjectDir        string                   `json:"project_dir"`
	SharedMode        bool                     `json:"shared_mode"`
	AlreadyConfigured bool                     `json:"already_configured"`
	DiscoveredVia     []string                 `json:"discovered_via"`
	Sources           []DiscoveredMemorySource `json:"sources,omitempty"`
	TotalMemories     int                      `json:"total_memories"`
	PendingMemories   int                      `json:"pending_memories"`
	Selected          bool                     `json:"selected"`
}

// ScanMachineOptions controls machine-wide discovery of agents, projects, and native memories.
type ScanMachineOptions struct {
	ScanDirs []string // Optional extra workspace roots (e.g. C:\code)
}

// MachineScanResult holds the aggregated machine-wide discovery plan ready for user confirmation.
type MachineScanResult struct {
	DetectedAgents    []string                 `json:"detected_agents"`
	ClaudeProfiles    []string                 `json:"claude_profiles,omitempty"`
	GlobalSources     []DiscoveredMemorySource `json:"global_sources,omitempty"`
	Projects          []DiscoveredProject      `json:"projects"`
	IgnoredNoiseCount int                      `json:"ignored_noise_count"`
	OrphanDirCount    int                      `json:"orphan_dir_count"`
}

// PersistBinResult reports whether SMem installed/updated its persistent binary in ~/.smem/bin.
type PersistBinResult struct {
	BinPath string `json:"bin_path"`
	Action  string `json:"action"` // "created", "updated", "unchanged", "external"
}

// ApplyMachineInitOptions configures execution of a MachineScanResult.
type ApplyMachineInitOptions struct {
	Agents          string
	ClaudeMode      string
	ProjectRules    bool
	NoImport        bool
	DryRun          bool
	ExplicitBin     string
	ForcePersistBin bool
}

// ProjectInitOutcome summarizes initialization and memory migration for one project.
type ProjectInitOutcome struct {
	RepoID         string          `json:"repo_id"`
	MainRepoRoot   string          `json:"main_repo_root"`
	ProjectDir     string          `json:"project_dir"`
	Actions        []PlannedAction `json:"actions,omitempty"`
	ImportResults  []ImportResult  `json:"import_results,omitempty"`
	Imported       int             `json:"imported"`
	Skipped        int             `json:"skipped"`
	SecretsBlocked int             `json:"secrets_blocked,omitempty"`
}

// MachineInitResult summarizes a full machine-wide initialization run.
type MachineInitResult struct {
	DryRun              bool                 `json:"dry_run"`
	PersistentBin       PersistBinResult     `json:"persistent_bin"`
	SelectedAgents      []string             `json:"selected_agents"`
	ClaudeMode          string               `json:"claude_mode"`
	GlobalDir           string               `json:"global_dir"`
	GlobalActions       []PlannedAction      `json:"global_actions"`
	GlobalImportResults []ImportResult       `json:"global_import_results,omitempty"`
	ProjectOutcomes     []ProjectInitOutcome `json:"project_outcomes"`
	TotalProjectsInit   int                  `json:"total_projects_init"`
	TotalImported       int                  `json:"total_imported"`
	TotalSkipped        int                  `json:"total_skipped"`
	TotalSecretsBlocked int                  `json:"total_secrets_blocked"`
}

// PersistentBinPath returns the canonical stable SMem binary path under ~/.smem/bin.
func PersistentBinPath(smemHome string) string {
	binName := "smem"
	if runtime.GOOS == "windows" {
		binName = "smem.exe"
	}
	return filepath.Join(smemHome, "bin", binName)
}

// EnsurePersistentBinary copies the running smem binary into ~/.smem/bin/smem(.exe) when appropriate
// so temporary npx invocations leave behind a permanent, <5ms native binary for MCP & Hooks.
func EnsurePersistentBinary(smemHome, explicitBin string, dryRun, forcePersist bool) (PersistBinResult, error) {
	if strings.TrimSpace(explicitBin) != "" {
		return PersistBinResult{BinPath: strings.TrimSpace(explicitBin), Action: "external"}, nil
	}

	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return PersistBinResult{BinPath: "smem", Action: "external"}, nil
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil && resolved != "" {
		exePath = resolved
	}

	baseLow := strings.ToLower(filepath.Base(exePath))
	isRealSmemExe := baseLow == "smem" || baseLow == "smem.exe"
	if !isRealSmemExe && !forcePersist {
		// Running inside `go test` binary; do not copy test binary into ~/.smem/bin/smem!
		return PersistBinResult{BinPath: "smem", Action: "external"}, nil
	}

	targetPath := PersistentBinPath(smemHome)
	if cleanPathKey(exePath) == cleanPathKey(targetPath) {
		return PersistBinResult{BinPath: targetPath, Action: "unchanged"}, nil
	}

	srcBytes, err := os.ReadFile(exePath)
	if err != nil {
		return PersistBinResult{BinPath: exePath, Action: "external"}, nil
	}

	action := "created"
	if dstBytes, err := os.ReadFile(targetPath); err == nil {
		if sha256.Sum256(srcBytes) == sha256.Sum256(dstBytes) {
			return PersistBinResult{BinPath: targetPath, Action: "unchanged"}, nil
		}
		action = "updated"
	}

	if dryRun {
		return PersistBinResult{BinPath: targetPath, Action: action}, nil
	}

	binDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(binDir, 0755); err != nil {
		return PersistBinResult{}, fmt.Errorf("创建 %s 失败：%w", binDir, err)
	}

	tmp, err := os.CreateTemp(binDir, ".smem-bin-*")
	if err != nil {
		return PersistBinResult{}, err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(srcBytes); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return PersistBinResult{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return PersistBinResult{}, err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmpPath, 0755)
	}

	if err := os.Rename(tmpPath, targetPath); err != nil {
		// On Windows, a running MCP smem.exe cannot be overwritten directly,
		// but NTFS allows renaming a running executable to .old first!
		oldPath := targetPath + ".old"
		_ = os.Remove(oldPath)
		if renErr := os.Rename(targetPath, oldPath); renErr == nil {
			if err2 := os.Rename(tmpPath, targetPath); err2 == nil {
				_ = os.Remove(oldPath)
				return PersistBinResult{BinPath: targetPath, Action: action}, nil
			}
			_ = os.Rename(oldPath, targetPath)
		}
		_ = os.Remove(tmpPath)
		return PersistBinResult{}, fmt.Errorf("更新本机二进制 %s 失败：%w", targetPath, err)
	}

	return PersistBinResult{BinPath: targetPath, Action: action}, nil
}

// ScanMachine discovers all AI coding agents, reverse-infers local Git projects from memory & history records,
// aggregates multi-account and worktree memories per project, and separates global memory sources.
func ScanMachine(baseLayout workspace.Layout, opts ScanMachineOptions) (MachineScanResult, error) {
	claudeProfiles := DiscoverClaudeProfiles(baseLayout.HomeDir)

	detected := DetectAgents(baseLayout)
	if len(claudeProfiles) > 0 && !containsString(detected, "claude") {
		detected = append(detected, "claude")
	}

	var profileLabels []string
	for _, cp := range claudeProfiles {
		profileLabels = append(profileLabels, fmt.Sprintf("%s (%s)", cp.Label, cp.ConfigDir))
	}

	projectsByID := make(map[string]*DiscoveredProject)
	seenProjectSourceDirs := make(map[string]map[string]bool) // repoID -> cleanDirKey -> bool
	seenGlobalSourceDirs := make(map[string]bool)
	var globalSources []DiscoveredMemorySource

	ignoredNoise := 0
	orphanDirs := 0

	resolveRepo := func(dirPath string) (workspace.Layout, bool) {
		l, err := workspace.Resolve(workspace.ResolveOptions{
			HomeDir:  baseLayout.HomeDir,
			SmemHome: baseLayout.SmemHome,
			CWD:      dirPath,
		})
		if err != nil || !l.InProject {
			return workspace.Layout{}, false
		}
		return l, true
	}

	ensureProject := func(projLayout workspace.Layout, viaAgent string) *DiscoveredProject {
		p, exists := projectsByID[projLayout.RepoID]
		if !exists {
			configured := fileContains(filepath.Join(projLayout.MainRepoRoot, ".claude", "settings.local.json"), "autoMemoryDirectory") ||
				fileContains(filepath.Join(projLayout.MainRepoRoot, ".claude", "settings.local.json"), "autoMemoryEnabled")
			p = &DiscoveredProject{
				RepoID:            projLayout.RepoID,
				Name:              filepath.Base(projLayout.MainRepoRoot),
				MainRepoRoot:      projLayout.MainRepoRoot,
				ProjectDir:        projLayout.ProjectDir(),
				SharedMode:        projLayout.SharedMode,
				AlreadyConfigured: configured,
				Selected:          true,
			}
			projectsByID[projLayout.RepoID] = p
			seenProjectSourceDirs[projLayout.RepoID] = make(map[string]bool)
		}
		if viaAgent != "" && !containsString(p.DiscoveredVia, viaAgent) {
			p.DiscoveredVia = append(p.DiscoveredVia, viaAgent)
		}
		if cleanPathKey(projLayout.RepoRoot) != cleanPathKey(p.MainRepoRoot) {
			alreadyWT := false
			for _, wt := range p.Worktrees {
				if cleanPathKey(wt) == cleanPathKey(projLayout.RepoRoot) {
					alreadyWT = true
					break
				}
			}
			if !alreadyWT && dirOrFileExists(projLayout.RepoRoot) {
				p.Worktrees = append(p.Worktrees, projLayout.RepoRoot)
			}
		}
		return p
	}

	addProjectSource := func(p *DiscoveredProject, projLayout workspace.Layout, agent, label, source, dir string) {
		if strings.TrimSpace(dir) == "" || !dirOrFileExists(dir) {
			return
		}
		dk := cleanPathKey(dir)
		// Never self-import from SMem's own active/local/bound project dirs!
		if dk == cleanPathKey(projLayout.ProjectDir()) || dk == cleanPathKey(projLayout.ProjectLocalDir) || dk == cleanPathKey(baseLayout.GlobalDir) {
			return
		}
		if projLayout.SharedMode && dk == cleanPathKey(projLayout.RepoSharedDir) {
			return
		}
		if seenProjectSourceDirs[p.RepoID][dk] {
			return
		}
		total, pending := CountPendingMarkdown(dir, source, p.ProjectDir)
		if total == 0 {
			return
		}
		seenProjectSourceDirs[p.RepoID][dk] = true
		p.Sources = append(p.Sources, DiscoveredMemorySource{
			Agent:           agent,
			Label:           label,
			Source:          source,
			Dir:             filepath.Clean(dir),
			Scope:           memdir.ScopeProject,
			TotalCount:      total,
			PendingCount:    pending,
			DefaultSelected: true,
			Selected:        true,
		})
		p.TotalMemories += total
		p.PendingMemories += pending
	}

	addGlobalSource := func(agent, label, source, dir string, defaultSelected bool) {
		if strings.TrimSpace(dir) == "" || !dirOrFileExists(dir) {
			return
		}
		dk := cleanPathKey(dir)
		if dk == cleanPathKey(baseLayout.GlobalDir) || seenGlobalSourceDirs[dk] {
			return
		}
		total, pending := CountPendingMarkdown(dir, source, baseLayout.GlobalDir)
		if total == 0 {
			return
		}
		seenGlobalSourceDirs[dk] = true
		globalSources = append(globalSources, DiscoveredMemorySource{
			Agent:           agent,
			Label:           label,
			Source:          source,
			Dir:             filepath.Clean(dir),
			Scope:           memdir.ScopeGlobal,
			TotalCount:      total,
			PendingCount:    pending,
			DefaultSelected: defaultSelected,
			Selected:        defaultSelected,
		})
	}

	// 1. Scan all Claude Code profiles (<configDir>/projects/<slug>) and reverse-infer project directories.
	for _, prof := range claudeProfiles {
		slugIndex, _ := BuildClaudeSlugIndex(prof)
		projectsRoot := filepath.Join(prof.ConfigDir, "projects")
		slugEntries, err := os.ReadDir(projectsRoot)
		if err != nil {
			continue
		}
		for _, de := range slugEntries {
			if !de.IsDir() {
				continue
			}
			slug := de.Name()
			slugDir := filepath.Join(projectsRoot, slug)
			memDir := filepath.Join(slugDir, "memory")

			inferredPath, method := InferClaudeProjectPath(slugDir, slug, slugIndex)

			// Memories recorded directly in $HOME belong to Global scope!
			if inferredPath != "" && cleanPathKey(inferredPath) == cleanPathKey(baseLayout.HomeDir) {
				addGlobalSource("claude", prof.Label+"（主目录全局记忆）", "claude", memDir, true)
				continue
			}

			// Filter ephemeral/temp/sandbox noise cleanly.
			existingPath := inferredPath
			if strings.HasSuffix(method, "_deleted") || (existingPath != "" && !dirOrFileExists(existingPath)) {
				existingPath = ""
			}
			if IsEphemeralClaudeSlug(slug, existingPath) || (existingPath != "" && IsEphemeralOrNoisePath(existingPath, baseLayout.HomeDir, baseLayout.SmemHome)) {
				ignoredNoise++
				continue
			}

			// Deleted or unresolvable path: check if non-empty memories were left behind.
			if inferredPath == "" || strings.HasSuffix(method, "_deleted") || !dirOrFileExists(inferredPath) {
				total, _ := CountPendingMarkdown(memDir, "claude", "")
				if total > 0 {
					orphanDirs++
				} else {
					ignoredNoise++
				}
				continue
			}

			projLayout, ok := resolveRepo(inferredPath)
			if !ok {
				// Non-Git directory on disk: ignore if empty, count as orphan if it had memories.
				total, _ := CountPendingMarkdown(memDir, "claude", "")
				if total > 0 {
					orphanDirs++
				} else {
					ignoredNoise++
				}
				continue
			}

			proj := ensureProject(projLayout, "claude")
			addProjectSource(proj, projLayout, "claude", prof.Label, "claude", memDir)
		}
	}

	// 2. Discover active local Git projects from tool histories (Claude .claude.json, Codex config.toml, Cursor, Windsurf).
	historyPaths := DiscoverToolHistoryPaths(baseLayout.HomeDir, claudeProfiles)
	for p, agents := range historyPaths {
		if cleanPathKey(p) == cleanPathKey(baseLayout.HomeDir) {
			continue
		}
		if IsEphemeralOrNoisePath(p, baseLayout.HomeDir, baseLayout.SmemHome) {
			ignoredNoise++
			continue
		}
		projLayout, ok := resolveRepo(p)
		if !ok {
			continue
		}
		for _, ag := range agents {
			ensureProject(projLayout, ag)
		}
	}

	// 3. Include current working directory if inside a Git repo, plus optional --scan-dir roots.
	if baseLayout.InProject && !IsEphemeralOrNoisePath(baseLayout.RepoRoot, baseLayout.HomeDir, baseLayout.SmemHome) {
		ensureProject(baseLayout, "cwd")
	}
	for _, scannedRepo := range ScanGitReposUnder(opts.ScanDirs, 3) {
		if IsEphemeralOrNoisePath(scannedRepo, baseLayout.HomeDir, baseLayout.SmemHome) {
			continue
		}
		if projLayout, ok := resolveRepo(scannedRepo); ok {
			ensureProject(projLayout, "scan")
		}
	}

	// 4. For every discovered Git project, check Cline memory-bank/ and team-shared .smem/memory/.
	hasAnyCline := false
	for _, p := range projectsByID {
		projLayout, ok := resolveRepo(p.MainRepoRoot)
		if !ok {
			continue
		}
		rootsToCheck := append([]string{p.MainRepoRoot}, p.Worktrees...)
		for _, r := range rootsToCheck {
			memBank := filepath.Join(r, "memory-bank")
			if dirOrFileExists(memBank) {
				hasAnyCline = true
				addProjectSource(p, projLayout, "cline", "Cline / Roo (memory-bank)", "cline", memBank)
			}
			if dirOrFileExists(filepath.Join(r, ".roo")) {
				hasAnyCline = true
				if !containsString(p.DiscoveredVia, "cline") {
					p.DiscoveredVia = append(p.DiscoveredVia, "cline")
				}
			}
		}
		// If repository contains team-shared .smem/memory/ and project isn't already in --shared direct mode,
		// surface unpulled team memories for one-shot import!
		if !projLayout.SharedMode {
			repoShared := filepath.Join(p.MainRepoRoot, ".smem", "memory")
			addProjectSource(p, projLayout, "smem-share", "仓库团队共享 (.smem/memory)", "dir", repoShared)
		}
	}
	if hasAnyCline && !containsString(detected, "cline") {
		detected = append(detected, "cline")
	}

	// 5. Global memory sources: Codex durable notes [x], Codex rollout_summaries [ ], Windsurf memories [x].
	codexHome := resolveCodexHome(baseLayout.HomeDir)
	for _, sub := range []string{"memories_v2", "memories"} {
		codexMemDir := filepath.Join(codexHome, sub)
		if dirOrFileExists(codexMemDir) {
			addGlobalSource("codex", "Codex CLI（长期记忆笔记）", "codex-notes", codexMemDir, true)
			rolloutDir := filepath.Join(codexMemDir, "rollout_summaries")
			if dirOrFileExists(rolloutDir) {
				// Unchecked by default so dozens of per-session chat summaries don't flood global MEMORY.md!
				addGlobalSource("codex", "Codex CLI（单次会话流水账 rollout_summaries）", "codex-rollouts", rolloutDir, false)
			}
			break
		}
	}
	windsurfMem := filepath.Join(baseLayout.HomeDir, ".codeium", "windsurf", "memories")
	if dirOrFileExists(windsurfMem) {
		addGlobalSource("windsurf", "Windsurf 原生记忆", "dir", windsurfMem, true)
	}

	// 6. Sort projects deterministically: pending memories desc -> total memories desc -> name asc.
	projects := make([]DiscoveredProject, 0, len(projectsByID))
	for _, p := range projectsByID {
		sort.Strings(p.DiscoveredVia)
		sort.Strings(p.Worktrees)
		projects = append(projects, *p)
	}
	sort.Slice(projects, func(i, j int) bool {
		if projects[i].PendingMemories != projects[j].PendingMemories {
			return projects[i].PendingMemories > projects[j].PendingMemories
		}
		if projects[i].TotalMemories != projects[j].TotalMemories {
			return projects[i].TotalMemories > projects[j].TotalMemories
		}
		ni := strings.ToLower(projects[i].Name)
		nj := strings.ToLower(projects[j].Name)
		if ni != nj {
			return ni < nj
		}
		return projects[i].RepoID < projects[j].RepoID
	})

	return MachineScanResult{
		DetectedAgents:    detected,
		ClaudeProfiles:    profileLabels,
		GlobalSources:     globalSources,
		Projects:          projects,
		IgnoredNoiseCount: ignoredNoise,
		OrphanDirCount:    orphanDirs,
	}, nil
}

// ApplyMachineInit executes global tool setup, per-project directory wiring, and batch memory migration.
func ApplyMachineInit(baseLayout workspace.Layout, scan MachineScanResult, opts ApplyMachineInitOptions) (MachineInitResult, error) {
	if opts.ClaudeMode == "" {
		opts.ClaudeMode = "native"
	}
	if opts.ClaudeMode != "native" && opts.ClaudeMode != "managed" {
		return MachineInitResult{}, fmt.Errorf("无效的 --claude-mode %q（仅支持 native 或 managed）", opts.ClaudeMode)
	}

	selectedAgents, err := resolveSelectedAgents(opts.Agents, scan.DetectedAgents)
	if err != nil {
		return MachineInitResult{}, err
	}

	persistRes, err := EnsurePersistentBinary(baseLayout.SmemHome, opts.ExplicitBin, opts.DryRun, opts.ForcePersistBin)
	if err != nil {
		return MachineInitResult{}, err
	}

	// 1. Run global (user-level) agent setup once using a non-project layout view.
	globalOnlyLayout := workspace.Layout{
		HomeDir:    baseLayout.HomeDir,
		SmemHome:   baseLayout.SmemHome,
		GlobalDir:  baseLayout.GlobalDir,
		BackupsDir: baseLayout.BackupsDir,
		CWD:        baseLayout.HomeDir,
		InProject:  false,
	}
	globalSetupRes, err := RunSetup(globalOnlyLayout, SetupOptions{
		Agents:     strings.Join(selectedAgents, ","),
		ClaudeMode: opts.ClaudeMode,
		DryRun:     opts.DryRun,
		SmemBin:    persistRes.BinPath,
	})
	if err != nil {
		return MachineInitResult{}, err
	}

	out := MachineInitResult{
		DryRun:         opts.DryRun,
		PersistentBin:  persistRes,
		SelectedAgents: selectedAgents,
		ClaudeMode:     opts.ClaudeMode,
		GlobalDir:      baseLayout.GlobalDir,
		GlobalActions:  globalSetupRes.Actions,
	}

	// 2. Import selected Global memory sources.
	if !opts.NoImport {
		globalStore := memdir.NewStore(globalOnlyLayout)
		for _, gs := range scan.GlobalSources {
			if !gs.Selected {
				continue
			}
			impRes, err := RunImport(globalStore, ImportOptions{
				From:   gs.Source,
				Path:   gs.Dir,
				Scope:  memdir.ScopeGlobal,
				DryRun: opts.DryRun,
			})
			if err != nil {
				return out, fmt.Errorf("导入全局记忆 %s（%s）失败：%w", gs.Label, gs.Dir, err)
			}
			out.GlobalImportResults = append(out.GlobalImportResults, impRes)
			out.TotalImported += impRes.Imported
			out.TotalSkipped += impRes.Skipped
			out.TotalSecretsBlocked += countSecretSkips(impRes.Items)
		}
	}

	// 3. Initialize every selected local Git project & import its aggregated memories.
	hasClaude := containsString(selectedAgents, "claude")
	hasCline := containsString(selectedAgents, "cline")
	hasCopilot := containsString(selectedAgents, "copilot")

	for _, proj := range scan.Projects {
		if !proj.Selected {
			continue
		}
		projLayout, err := workspace.Resolve(workspace.ResolveOptions{
			HomeDir:  baseLayout.HomeDir,
			SmemHome: baseLayout.SmemHome,
			CWD:      proj.MainRepoRoot,
		})
		if err != nil || !projLayout.InProject {
			continue
		}

		outcome := ProjectInitOutcome{
			RepoID:       proj.RepoID,
			MainRepoRoot: proj.MainRepoRoot,
			ProjectDir:   projLayout.ProjectDir(),
		}

		if !opts.DryRun {
			if err := os.MkdirAll(projLayout.ProjectDir(), 0700); err != nil {
				return out, err
			}
		}

		// Apply project-level wiring across MainRepoRoot + any active worktrees on disk.
		allRoots := append([]string{proj.MainRepoRoot}, proj.Worktrees...)
		for _, root := range allRoots {
			rootLayout := projLayout
			rootLayout.RepoRoot = root

			var projActions []PlannedAction
			if hasClaude {
				localSettings := filepath.Join(root, ".claude", "settings.local.json")
				desc := "配置 autoMemoryDirectory 原生直连 SMem 项目记忆目录"
				if opts.ClaudeMode == "managed" {
					desc = "关闭 Claude 原生 Auto Memory，统一经由 SMem MCP 托管读写"
				}
				act, err := planJSONPatch("claude", "claude-native", localSettings, desc, false, func(obj map[string]any) {
					if opts.ClaudeMode == "native" {
						obj["autoMemoryEnabled"] = true
						obj["autoMemoryDirectory"] = rootLayout.ProjectDir()
					} else {
						obj["autoMemoryEnabled"] = false
						delete(obj, "autoMemoryDirectory")
					}
				})
				if err != nil {
					return out, err
				}
				projActions = append(projActions, act)
			}

			// Only write .roo/mcp.json in repositories that actually use Roo/Cline!
			if hasCline && (dirOrFileExists(filepath.Join(root, ".roo")) || dirOrFileExists(filepath.Join(root, "memory-bank"))) {
				cActs, err := planCline(rootLayout, SetupOptions{SmemBin: persistRes.BinPath})
				if err != nil {
					return out, err
				}
				projActions = append(projActions, cActs...)
			}

			if opts.ProjectRules {
				pActs, err := planProjectUniversalRules(rootLayout, SetupOptions{SmemBin: persistRes.BinPath, ProjectRules: true})
				if err != nil {
					return out, err
				}
				projActions = append(projActions, pActs...)
				if hasCopilot {
					instPath := filepath.Join(root, ".github", "copilot-instructions.md")
					ca, err := planMarkdownPatch("copilot", "rules", instPath, "维护仓库 Copilot 说明中的 SMem 用法段", AgentsRuleBlock, false)
					if err != nil {
						return out, err
					}
					projActions = append(projActions, ca)
				}
			}

			if !opts.DryRun {
				for i := range projActions {
					a := &projActions[i]
					if a.Action == "unchanged" || len(bytes.TrimSpace(a.after)) == 0 {
						continue
					}
					backup, err := backupAndWriteFile(baseLayout.BackupsDir, a.Path, a.after, a.perm)
					if err != nil {
						return out, err
					}
					a.BackupPath = backup
				}
				if hasClaude {
					_ = ensureGitExclude(root, ".claude/settings.local.json")
				}
			}
			outcome.Actions = append(outcome.Actions, projActions...)
		}

		// Import all selected memory sources mapped to this project.
		if !opts.NoImport {
			projStore := memdir.NewStore(projLayout)
			for _, src := range proj.Sources {
				if !src.Selected {
					continue
				}
				impRes, err := RunImport(projStore, ImportOptions{
					From:   src.Source,
					Path:   src.Dir,
					Scope:  memdir.ScopeProject,
					DryRun: opts.DryRun,
				})
				if err != nil {
					return out, fmt.Errorf("导入项目 %s 记忆（%s）失败：%w", proj.Name, src.Dir, err)
				}
				outcome.ImportResults = append(outcome.ImportResults, impRes)
				outcome.Imported += impRes.Imported
				outcome.Skipped += impRes.Skipped
				sec := countSecretSkips(impRes.Items)
				outcome.SecretsBlocked += sec

				out.TotalImported += impRes.Imported
				out.TotalSkipped += impRes.Skipped
				out.TotalSecretsBlocked += sec
			}
		}

		out.ProjectOutcomes = append(out.ProjectOutcomes, outcome)
		out.TotalProjectsInit++
	}

	return out, nil
}

func countSecretSkips(items []ImportedItem) int {
	n := 0
	for _, it := range items {
		if it.Status == "skipped_secret" {
			n++
		}
	}
	return n
}
