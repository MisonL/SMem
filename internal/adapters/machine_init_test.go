package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"smem/internal/memdir"
	"smem/internal/workspace"
)

func TestInferClaudeProjectPathThreeLayersAndHyphenNames(t *testing.T) {
	tmp := t.TempDir()
	// Resolve symlinks / Windows 8.3 short names so filesystem slug matching sees canonical names.
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = real
	}

	repoHyphen := filepath.Join(tmp, "code", "AI-Coding-Firewall")
	repoSession := filepath.Join(tmp, "code", "fleet-studio-v2")
	repoJSON := filepath.Join(tmp, "code", "astrbot-plugin-yebot")
	for _, d := range []string{repoHyphen, repoSession, repoJSON} {
		if err := os.MkdirAll(filepath.Join(d, ".git"), 0755); err != nil {
			t.Fatal(err)
		}
	}

	home := filepath.Join(tmp, "home")
	claudeDir := filepath.Join(home, ".claude")
	claudeJSON := filepath.Join(home, ".claude.json")
	if err := os.MkdirAll(filepath.Join(claudeDir, "projects"), 0755); err != nil {
		t.Fatal(err)
	}

	// Layer 1: .claude.json projects map
	jsonRaw := `{"projects": {` + `"` + strings.ReplaceAll(repoJSON, `\`, `\\`) + `": {"allowedTools": []}}}`
	if err := os.WriteFile(claudeJSON, []byte(jsonRaw), 0600); err != nil {
		t.Fatal(err)
	}
	prof := ClaudeProfile{Label: "Claude Code", ConfigDir: claudeDir, ClaudeJSON: claudeJSON}
	slugIdx, _ := BuildClaudeSlugIndex(prof)

	slug1 := workspace.SanitizeClaudeSlug(repoJSON)
	got1, method1 := InferClaudeProjectPath(filepath.Join(claudeDir, "projects", slug1), slug1, slugIdx)
	if cleanPathKey(got1) != cleanPathKey(repoJSON) || method1 != "claude_json" {
		t.Fatalf("Layer 1 failed: got (%q, %q), want (%q, claude_json)", got1, method1, repoJSON)
	}

	// Layer 2: JSONL session transcript cwd (not in .claude.json)
	slug2 := workspace.SanitizeClaudeSlug(repoSession)
	slug2Dir := filepath.Join(claudeDir, "projects", slug2)
	if err := os.MkdirAll(slug2Dir, 0755); err != nil {
		t.Fatal(err)
	}
	sessionLine := `{"type":"user","cwd":"` + strings.ReplaceAll(repoSession, `\`, `\\`) + `","message":"hi"}` + "\n"
	if err := os.WriteFile(filepath.Join(slug2Dir, "sess-1.jsonl"), []byte(sessionLine), 0600); err != nil {
		t.Fatal(err)
	}
	got2, method2 := InferClaudeProjectPath(slug2Dir, slug2, slugIdx)
	if cleanPathKey(got2) != cleanPathKey(repoSession) || method2 != "session_cwd" {
		t.Fatalf("Layer 2 failed: got (%q, %q), want (%q, session_cwd)", got2, method2, repoSession)
	}

	// Layer 3: Pure filesystem prefix backtracking (no .claude.json entry, no session jsonl, hyphenated folder name!)
	slug3 := workspace.SanitizeClaudeSlug(repoHyphen)
	slug3Dir := filepath.Join(claudeDir, "projects", slug3)
	if err := os.MkdirAll(filepath.Join(slug3Dir, "memory"), 0755); err != nil {
		t.Fatal(err)
	}
	got3, method3 := InferClaudeProjectPath(slug3Dir, slug3, slugIdx)
	if cleanPathKey(got3) != cleanPathKey(repoHyphen) || method3 != "fs_match" {
		t.Fatalf("Layer 3 fs_match failed on hyphenated repo: got (%q, %q), want (%q, fs_match)", got3, method3, repoHyphen)
	}
}

func TestScanAndApplyMachineInitMergesMultiAccountWorktreesAndFiltersNoise(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	tmp := t.TempDir()
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = real
	}

	home := filepath.Join(tmp, "home")
	smemHome := filepath.Join(home, ".smem")
	codeRoot := filepath.Join(tmp, "code")

	// Repo 1: main repo + git worktree + hyphenated name
	repo1 := filepath.Join(codeRoot, "my-saas-app")
	repo1WT := filepath.Join(codeRoot, "my-saas-app-wt1")
	wtGitDir := filepath.Join(repo1, ".git", "worktrees", "wt1")
	if err := os.MkdirAll(wtGitDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo1, ".git", "info"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repo1WT, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo1WT, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0644); err != nil {
		t.Fatal(err)
	}

	// Repo 2: recorded ONLY in Codex config.toml [projects."..."], zero legacy memories
	repo2 := filepath.Join(codeRoot, "clean-go-service")
	if err := os.MkdirAll(filepath.Join(repo2, ".git", "info"), 0755); err != nil {
		t.Fatal(err)
	}

	// Repo 3: has Cline memory-bank
	repo3 := filepath.Join(codeRoot, "cline-project")
	if err := os.MkdirAll(filepath.Join(repo3, ".git", "info"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo3, "memory-bank"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo3, "memory-bank", "arch.md"), []byte("Cline 架构约束：所有接口走 gRPC。\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Seed default Claude (~/.claude) memory on repo1 + sub-account (~/.claude-work) memory on repo1WT!
	claudeMainMem := workspace.ClaudeNativeMemoryDirIn(filepath.Join(home, ".claude"), repo1)
	claudeWorkMem := workspace.ClaudeNativeMemoryDirIn(filepath.Join(home, ".claude-work"), repo1WT)
	// Also seed a backup dir (~/.claude-backup-2026) that MUST be ignored, plus a Temp sandbox slug that MUST be ignored!
	claudeBackupMem := workspace.ClaudeNativeMemoryDirIn(filepath.Join(home, ".claude-backup-2026"), repo1)
	tempNoiseSlugDir := filepath.Join(home, ".claude", "projects", "C--Users-test-AppData-Local-Temp-omb-claude-background-xyz", "memory")

	for _, d := range []string{claudeMainMem, claudeWorkMem, claudeBackupMem, tempNoiseSlugDir} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(claudeMainMem, "deploy.md"), []byte("发版必须先跑数据库备份。\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeWorkMem, "worktree_note.md"), []byte("子账号在工作树沉淀的灰度验证规则。\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(claudeBackupMem, "stale_backup.md"), []byte("备份目录不应重复导入。\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tempNoiseSlugDir, "noise.md"), []byte("临时后台任务噪音。\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Seed Codex config.toml with repo2 + repo3, plus Codex durable notes AND rollout_summaries!
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(filepath.Join(codexHome, "memories", "extensions"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(codexHome, "memories", "rollout_summaries"), 0755); err != nil {
		t.Fatal(err)
	}
	codexTOML := "[projects.\"" + strings.ReplaceAll(repo2, `\`, `\\`) + "\"]\ntrust_level = \"trusted\"\n" +
		"[projects.\"" + strings.ReplaceAll(repo3, `\`, `\\`) + "\"]\ntrust_level = \"trusted\"\n"
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(codexTOML), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "memories", "extensions", "style.md"), []byte("全局偏好：讲解设计使用大白话。\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "memories", "rollout_summaries", "2026-09-01-chat.md"), []byte("单次会话流水账内容。\n"), 0600); err != nil {
		t.Fatal(err)
	}

	baseLayout, err := workspace.Resolve(workspace.ResolveOptions{HomeDir: home, SmemHome: smemHome, CWD: home})
	if err != nil {
		t.Fatal(err)
	}

	scan, err := ScanMachine(baseLayout, ScanMachineOptions{})
	if err != nil {
		t.Fatalf("ScanMachine failed: %v", err)
	}

	if scan.IgnoredNoiseCount == 0 {
		t.Fatalf("expected temp sandbox noise to be counted in IgnoredNoiseCount")
	}
	if len(scan.Projects) != 3 {
		t.Fatalf("expected 3 deduplicated projects (repo1+wt merged, repo2, repo3), got %d: %+v", len(scan.Projects), scan.Projects)
	}

	// Verify repo1 merged main + worktree + 2 Claude profiles (excluding backup!) = 2 pending memories
	if scan.Projects[0].MainRepoRoot != repo1 || scan.Projects[0].PendingMemories != 2 {
		t.Fatalf("expected repo1 first with 2 merged memories, got %+v", scan.Projects[0])
	}

	// Verify GlobalSources has Codex durable notes (Selected=true) and rollout_summaries (Selected=false!)
	if len(scan.GlobalSources) != 2 {
		t.Fatalf("expected 2 global sources (codex-notes + codex-rollouts), got %+v", scan.GlobalSources)
	}
	if !scan.GlobalSources[0].Selected || scan.GlobalSources[0].Source != "codex-notes" {
		t.Fatalf("expected codex-notes selected by default, got %+v", scan.GlobalSources[0])
	}
	if scan.GlobalSources[1].Selected || scan.GlobalSources[1].Source != "codex-rollouts" {
		t.Fatalf("expected codex-rollouts UNSELECTED by default, got %+v", scan.GlobalSources[1])
	}

	// Apply machine init!
	initRes, err := ApplyMachineInit(baseLayout, scan, ApplyMachineInitOptions{
		Agents:     "claude,codex,cline",
		ClaudeMode: "native",
	})
	if err != nil {
		t.Fatalf("ApplyMachineInit failed: %v", err)
	}

	// Expect: 1 global durable note + 2 repo1 memories + 1 repo3 cline memory = 4 imported (rollout_summaries & backup skipped!)
	if initRes.TotalImported != 4 || initRes.TotalProjectsInit != 3 {
		t.Fatalf("expected 4 imported across 3 projects, got %+v", initRes)
	}

	// Both repo1 AND its worktree repo1WT AND zero-memory repo2 should now have .claude/settings.local.json wired & excluded!
	for _, root := range []string{repo1, repo1WT, repo2, repo3} {
		if !fileContains(filepath.Join(root, ".claude", "settings.local.json"), "autoMemoryDirectory") {
			t.Fatalf("expected .claude/settings.local.json configured in %s", root)
		}
	}
	// Only repo3 (which had memory-bank) should get .roo/mcp.json; repo1 & repo2 stay clean!
	if !fileContains(filepath.Join(repo3, ".roo", "mcp.json"), `"smem"`) {
		t.Fatalf("expected .roo/mcp.json in repo3")
	}
	if dirOrFileExists(filepath.Join(repo1, ".roo")) || dirOrFileExists(filepath.Join(repo2, ".roo")) {
		t.Fatalf("unexpected .roo created in non-Cline repos")
	}

	// Re-scanning after ApplyMachineInit must report PendingMemories == 0 everywhere (100% idempotent)!
	scanAfter, err := ScanMachine(baseLayout, ScanMachineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range scanAfter.Projects {
		if p.PendingMemories != 0 {
			t.Fatalf("expected 0 pending memories on second scan for %s, got %d", p.Name, p.PendingMemories)
		}
	}
	for _, gs := range scanAfter.GlobalSources {
		if gs.Source == "codex-notes" && gs.PendingCount != 0 {
			t.Fatalf("expected 0 pending global codex-notes on second scan, got %d", gs.PendingCount)
		}
	}

	// Verify global store only contains durable note, NOT rollout_summaries
	globalStore := memdir.NewStore(baseLayout)
	renderedIdx, _, err := globalStore.RenderCombinedIndex("global")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(renderedIdx, "style") && !strings.Contains(renderedIdx, "大白话") {
		// Check via Search
		hits, _ := globalStore.Search(memdir.SearchOptions{Query: "大白话", Scope: "global"})
		if len(hits) == 0 {
			t.Fatalf("expected durable global note searchable, index=%s", renderedIdx)
		}
	}
	rolloutHits, _ := globalStore.Search(memdir.SearchOptions{Query: "流水账", Scope: "global"})
	if len(rolloutHits) != 0 {
		t.Fatalf("rollout_summaries should not have been imported when unselected")
	}
}
