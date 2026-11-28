package adapters

import (
	"bufio"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"smem/internal/workspace"
)

// ClaudeProfile represents one Claude Code configuration root on the machine
// (e.g., default ~/.claude, $CLAUDE_CONFIG_DIR, or multi-account switcher profiles).
type ClaudeProfile struct {
	Label      string
	ConfigDir  string
	ClaudeJSON string
}

// DiscoverClaudeProfiles finds all active Claude Code config directories on the machine,
// automatically skipping backup/temporary snapshots so old backups are not double-counted.
func DiscoverClaudeProfiles(homeDir string) []ClaudeProfile {
	seen := make(map[string]bool)
	var out []ClaudeProfile

	add := func(label, cfgDir, claudeJSON string) {
		cfgDir = strings.TrimSpace(cfgDir)
		if cfgDir == "" {
			return
		}
		abs, err := filepath.Abs(cfgDir)
		if err != nil {
			return
		}
		abs = filepath.Clean(abs)
		key := cleanPathKey(abs)
		if seen[key] {
			return
		}
		if !dirOrFileExists(abs) && (claudeJSON == "" || !dirOrFileExists(claudeJSON)) {
			return
		}
		seen[key] = true
		if claudeJSON == "" {
			claudeJSON = filepath.Join(abs, ".claude.json")
		}
		out = append(out, ClaudeProfile{
			Label:      label,
			ConfigDir:  abs,
			ClaudeJSON: claudeJSON,
		})
	}

	defaultDir := filepath.Join(homeDir, ".claude")
	defaultJSON := filepath.Join(homeDir, ".claude.json")
	add("Claude Code", defaultDir, defaultJSON)

	if envDir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); envDir != "" {
		add("Claude Code (CLAUDE_CONFIG_DIR)", envDir, filepath.Join(envDir, ".claude.json"))
	}

	// Scan ~/.claude-* multi-account directories while skipping backups.
	if entries, err := os.ReadDir(homeDir); err == nil {
		for _, de := range entries {
			if !de.IsDir() {
				continue
			}
			name := de.Name()
			low := strings.ToLower(name)
			if strings.HasPrefix(low, ".claude-") && !isBackupLikeDirName(low) {
				full := filepath.Join(homeDir, name)
				if dirOrFileExists(filepath.Join(full, "projects")) {
					add("Claude Code ("+name+")", full, filepath.Join(full, ".claude.json"))
				}
			}
		}
	}

	// Scan ~/.config/claude* if present.
	dotConfig := filepath.Join(homeDir, ".config")
	if entries, err := os.ReadDir(dotConfig); err == nil {
		for _, de := range entries {
			if !de.IsDir() {
				continue
			}
			name := de.Name()
			low := strings.ToLower(name)
			if strings.HasPrefix(low, "claude") && !isBackupLikeDirName(low) {
				full := filepath.Join(dotConfig, name)
				if dirOrFileExists(filepath.Join(full, "projects")) {
					add("Claude Code (.config/"+name+")", full, filepath.Join(full, ".claude.json"))
				}
			}
		}
	}

	// Scan reclaude multi-account profiles (~/.reclaude or sibling rec-account-*/config).
	for _, recDir := range discoverReclaudeDirs(homeDir) {
		add("Claude Code (多账号 "+filepath.Base(filepath.Dir(recDir))+")", recDir, filepath.Join(recDir, ".claude.json"))
	}

	return out
}

func discoverReclaudeDirs(homeDir string) []string {
	var found []string
	reclaudeRoot := filepath.Join(homeDir, ".reclaude")
	if entries, err := os.ReadDir(reclaudeRoot); err == nil {
		for _, de := range entries {
			full := filepath.Join(reclaudeRoot, de.Name())
			if de.IsDir() {
				if dirOrFileExists(filepath.Join(full, "projects")) {
					found = append(found, full)
				}
				if cfg := filepath.Join(full, "config"); dirOrFileExists(filepath.Join(cfg, "projects")) {
					found = append(found, cfg)
				}
				continue
			}
			if strings.HasSuffix(strings.ToLower(de.Name()), ".json") {
				found = append(found, extractConfigDirsFromJSON(full)...)
			}
		}
	}
	// Also check parent directory of homeDir for rec-account-*/config layouts if readable.
	parent := filepath.Dir(homeDir)
	if parent != homeDir {
		if entries, err := os.ReadDir(parent); err == nil {
			for _, de := range entries {
				if !de.IsDir() {
					continue
				}
				if strings.HasPrefix(strings.ToLower(de.Name()), "rec-account-") {
					cfg := filepath.Join(parent, de.Name(), "config")
					if dirOrFileExists(filepath.Join(cfg, "projects")) {
						found = append(found, cfg)
					}
				}
			}
		}
	}
	return found
}

func extractConfigDirsFromJSON(jsonPath string) []string {
	raw, err := os.ReadFile(jsonPath)
	if err != nil || len(raw) > 2*1024*1024 {
		return nil
	}
	var anyVal any
	if err := json.Unmarshal(raw, &anyVal); err != nil {
		return nil
	}
	var dirs []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				kl := strings.ToLower(k)
				if s, ok := child.(string); ok && (strings.Contains(kl, "config") || strings.Contains(kl, "dir") || strings.Contains(kl, "path")) {
					if dirOrFileExists(filepath.Join(s, "projects")) {
						dirs = append(dirs, s)
					}
				} else {
					walk(child)
				}
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(anyVal)
	return dirs
}

func isBackupLikeDirName(low string) bool {
	for _, kw := range []string{"backup", ".bak", "-bak", "_bak", ".old", "-old", "tmp", "temp"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// BuildClaudeSlugIndex maps sanitized Claude project slugs back to exact project paths
// recorded in .claude.json's "projects" map.
func BuildClaudeSlugIndex(profile ClaudeProfile) (slugToPath map[string]string, allPaths []string) {
	slugToPath = make(map[string]string)
	seenPaths := make(map[string]bool)

	candidates := []string{profile.ClaudeJSON, filepath.Join(profile.ConfigDir, ".claude.json")}
	for _, jsonFile := range candidates {
		if strings.TrimSpace(jsonFile) == "" {
			continue
		}
		for _, p := range readClaudeJSONProjectKeys(jsonFile) {
			clean := filepath.Clean(p)
			pk := cleanPathKey(clean)
			if !seenPaths[pk] {
				seenPaths[pk] = true
				allPaths = append(allPaths, clean)
			}
			sk := slugLookupKey(workspace.SanitizeClaudeSlug(clean))
			if prev, exists := slugToPath[sk]; !exists || (!dirOrFileExists(prev) && dirOrFileExists(clean)) {
				slugToPath[sk] = clean
			}
		}
	}
	return slugToPath, allPaths
}

func readClaudeJSONProjectKeys(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var wrapper struct {
		Projects map[string]json.RawMessage `json:"projects"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil
	}
	out := make([]string, 0, len(wrapper.Projects))
	for k := range wrapper.Projects {
		k = strings.TrimSpace(k)
		if k != "" {
			out = append(out, k)
		}
	}
	return out
}

// InferClaudeProjectPath resolves the real filesystem path corresponding to a ~/.claude/projects/<slug> directory
// using a 3-layer deterministic cascade:
//  1. Exact match in .claude.json "projects" map ("claude_json")
//  2. Session metadata in sessions-index.json or *.jsonl transcript header "cwd" ("session_cwd")
//  3. Segment-by-segment filesystem prefix matching against real directories on disk ("fs_match")
func InferClaudeProjectPath(slugDir, slug string, slugIndex map[string]string) (string, string) {
	if slugIndex != nil {
		if p, ok := slugIndex[slugLookupKey(slug)]; ok && p != "" {
			if dirOrFileExists(p) {
				return filepath.Clean(p), "claude_json"
			}
			// Keep as fallback if session/fs also confirms deleted path.
			defer func() {}()
		}
	}

	if p := readClaudeSessionPath(slugDir, slug); p != "" {
		if dirOrFileExists(p) {
			return filepath.Clean(p), "session_cwd"
		}
	}

	if p := MatchClaudeSlugOnDisk(slug); p != "" {
		return filepath.Clean(p), "fs_match"
	}

	// Return deleted historical path if .claude.json or session recorded it (so caller can classify noise vs orphan).
	if slugIndex != nil {
		if p, ok := slugIndex[slugLookupKey(slug)]; ok && p != "" {
			return filepath.Clean(p), "claude_json_deleted"
		}
	}
	if p := readClaudeSessionPath(slugDir, slug); p != "" {
		return filepath.Clean(p), "session_cwd_deleted"
	}

	return "", ""
}

func readClaudeSessionPath(slugDir, expectedSlug string) string {
	if strings.TrimSpace(slugDir) == "" {
		return ""
	}

	// 1. Check sessions-index.json if present.
	idxFile := filepath.Join(slugDir, "sessions-index.json")
	if raw, err := os.ReadFile(idxFile); err == nil && len(raw) > 0 && len(raw) < 4*1024*1024 {
		if p := extractPathFromSessionIndex(raw, expectedSlug); p != "" {
			return p
		}
	}

	// 2. Check up to 3 most recent *.jsonl files (first 20 lines only).
	entries, err := os.ReadDir(slugDir)
	if err != nil {
		return ""
	}
	type fileMod struct {
		path string
		mod  int64
	}
	var jsonls []fileMod
	for _, de := range entries {
		if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".jsonl") {
			continue
		}
		full := filepath.Join(slugDir, de.Name())
		var mod int64
		if info, err := de.Info(); err == nil {
			mod = info.ModTime().UnixNano()
		}
		jsonls = append(jsonls, fileMod{path: full, mod: mod})
	}
	sort.Slice(jsonls, func(i, j int) bool { return jsonls[i].mod > jsonls[j].mod })
	limit := len(jsonls)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		if p := extractCWDFromJSONL(jsonls[i].path, expectedSlug); p != "" {
			return p
		}
	}
	return ""
}

func extractPathFromSessionIndex(raw []byte, expectedSlug string) string {
	var anyVal any
	if err := json.Unmarshal(raw, &anyVal); err != nil {
		return ""
	}
	var candidates []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, key := range []string{"originalPath", "projectPath", "cwd"} {
				if s, ok := x[key].(string); ok && strings.TrimSpace(s) != "" {
					candidates = append(candidates, strings.TrimSpace(s))
				}
			}
			for _, child := range x {
				walk(child)
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(anyVal)

	for _, c := range candidates {
		if expectedSlug == "" || slugEqual(workspace.SanitizeClaudeSlug(c), expectedSlug) {
			return filepath.Clean(c)
		}
	}
	if len(candidates) > 0 {
		return filepath.Clean(candidates[0])
	}
	return ""
}

func extractCWDFromJSONL(path, expectedSlug string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	var fallback string
	for lineNo := 0; lineNo < 20 && scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.Contains(line, `"cwd"`) {
			continue
		}
		var rec struct {
			CWD string `json:"cwd"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err == nil && strings.TrimSpace(rec.CWD) != "" {
			clean := filepath.Clean(strings.TrimSpace(rec.CWD))
			if expectedSlug == "" || slugEqual(workspace.SanitizeClaudeSlug(clean), expectedSlug) {
				return clean
			}
			if fallback == "" {
				fallback = clean
			}
		}
	}
	return fallback
}

// MatchClaudeSlugOnDisk reconstructs an existing directory path from a Claude slug
// by walking real filesystem directories and matching sanitized path prefixes.
// This accurately distinguishes directory separators from hyphens/dots/underscores inside folder names.
func MatchClaudeSlugOnDisk(slug string) string {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return ""
	}

	// Windows drive root: e.g. "C--code-my-app" -> root "C:\"
	if runtime.GOOS == "windows" && len(slug) >= 3 && isASCIILetter(slug[0]) && slug[1] == '-' && slug[2] == '-' {
		driveRoot := strings.ToUpper(slug[:1]) + `:\`
		if dirOrFileExists(driveRoot) {
			if slugEqual(workspace.SanitizeClaudeSlug(driveRoot), slug) || len(slug) == 3 {
				return filepath.Clean(driveRoot)
			}
			return MatchClaudeSlugFromRoot(driveRoot, slug)
		}
	}

	// Unix absolute root: e.g. "-Users-alice-my-app" -> root "/"
	if runtime.GOOS != "windows" && strings.HasPrefix(slug, "-") {
		if slug == "-" {
			return "/"
		}
		return MatchClaudeSlugFromRoot("/", slug)
	}

	return ""
}

// MatchClaudeSlugFromRoot resolves targetSlug starting from a known ancestor directory on disk.
func MatchClaudeSlugFromRoot(rootDir, targetSlug string) string {
	rootClean := filepath.Clean(rootDir)
	if slugEqual(workspace.SanitizeClaudeSlug(rootClean), targetSlug) {
		return rootClean
	}
	return walkSlugDir(rootClean, targetSlug, 0)
}

func walkSlugDir(currentDir, targetSlug string, depth int) string {
	if depth > 16 {
		return ""
	}
	entries, err := os.ReadDir(currentDir)
	if err != nil {
		return ""
	}

	type candidate struct {
		path    string
		slugLen int
		exact   bool
	}
	var matches []candidate

	for _, de := range entries {
		if !de.IsDir() {
			// Follow directory symlinks if they resolve to a directory, skip plain files.
			if de.Type()&os.ModeSymlink == 0 {
				continue
			}
			info, err := os.Stat(filepath.Join(currentDir, de.Name()))
			if err != nil || !info.IsDir() {
				continue
			}
		}
		candPath := filepath.Join(currentDir, de.Name())
		candSlug := workspace.SanitizeClaudeSlug(candPath)
		if slugEqual(candSlug, targetSlug) {
			matches = append(matches, candidate{path: candPath, slugLen: len(candSlug), exact: true})
			continue
		}
		if len(candSlug) < len(targetSlug) && slugHasPrefix(targetSlug, candSlug) && targetSlug[len(candSlug)] == '-' {
			matches = append(matches, candidate{path: candPath, slugLen: len(candSlug), exact: false})
		}
	}

	// Prefer exact hit first, then longer matched prefixes (e.g. "foo-bar" before "foo").
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].exact != matches[j].exact {
			return matches[i].exact
		}
		return matches[i].slugLen > matches[j].slugLen
	})

	for _, m := range matches {
		if m.exact {
			return m.path
		}
		if hit := walkSlugDir(m.path, targetSlug, depth+1); hit != "" {
			return hit
		}
	}
	return ""
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func slugLookupKey(s string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(s)
	}
	return s
}

func slugEqual(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func slugHasPrefix(s, prefix string) bool {
	if len(prefix) > len(s) {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(s[:len(prefix)], prefix)
	}
	return strings.HasPrefix(s, prefix)
}

// IsEphemeralOrNoisePath returns true for OS temp dirs, background agent sandboxes,
// and SMem's own internal storage directory so machine-wide scans stay clean.
func IsEphemeralOrNoisePath(p, homeDir, smemHome string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return true
	}
	clean := filepath.Clean(p)
	slashLow := strings.ToLower(filepath.ToSlash(clean))
	homeSlash := ""
	if strings.TrimSpace(homeDir) != "" {
		homeSlash = strings.ToLower(filepath.ToSlash(filepath.Clean(homeDir)))
	}

	if smemHome != "" {
		smemSlash := strings.ToLower(filepath.ToSlash(filepath.Clean(smemHome)))
		if slashLow == smemSlash || strings.HasPrefix(slashLow, smemSlash+"/") {
			return true
		}
	}

	// Always reject explicit ephemeral agent sandboxes & internal subdirs.
	alwaysNoise := []string{
		"/.openmausbot/task-workspaces",
		"omb-claude-background-",
		"/.codex/.sandbox",
		"/node_modules/",
		"/.git/",
	}
	for _, m := range alwaysNoise {
		if strings.Contains(slashLow, m) {
			return true
		}
	}

	// Reject <homeDir>/AppData/Local/Temp explicitly even in isolated test homes.
	if homeSlash != "" {
		homeTemp := homeSlash + "/appdata/local/temp"
		if slashLow == homeTemp || strings.HasPrefix(slashLow, homeTemp+"/") {
			return true
		}
	}

	// Reject OS temp directories UNLESS homeDir itself lives inside that temp dir (e.g. go test t.TempDir()).
	if tmp := strings.TrimSpace(os.TempDir()); tmp != "" {
		tmpSlash := strings.ToLower(filepath.ToSlash(filepath.Clean(tmp)))
		homeInsideTmp := homeSlash != "" && (homeSlash == tmpSlash || strings.HasPrefix(homeSlash, tmpSlash+"/"))
		if !homeInsideTmp && (slashLow == tmpSlash || strings.HasPrefix(slashLow, tmpSlash+"/")) {
			return true
		}
	}

	homeInSystemTemp := homeSlash != "" && (strings.Contains(homeSlash, "/appdata/local/temp/") ||
		strings.HasPrefix(homeSlash, "/tmp/") || strings.Contains(homeSlash, "/var/folders/"))
	if !homeInSystemTemp {
		for _, m := range []string{"/appdata/local/temp/", "/appdata/local/temp", "/private/tmp/", "/var/folders/"} {
			if strings.Contains(slashLow, m) {
				return true
			}
		}
		if runtime.GOOS != "windows" && (slashLow == "/tmp" || strings.HasPrefix(slashLow, "/tmp/")) {
			return true
		}
	}
	return false
}

// IsEphemeralClaudeSlug detects temporary/sandbox Claude slugs when their directory was already deleted.
func IsEphemeralClaudeSlug(slug string, existingResolvedPath string) bool {
	low := strings.ToLower(slug)
	for _, m := range []string{
		"-openmausbot-task-workspaces-",
		"omb-claude-background-",
	} {
		if strings.Contains(low, m) {
			return true
		}
	}
	if strings.TrimSpace(existingResolvedPath) == "" {
		for _, m := range []string{
			"-appdata-local-temp-",
			"-tmp-",
			"-var-folders-",
		} {
			if strings.Contains(low, m) {
				return true
			}
		}
	}
	return false
}

// DiscoverToolHistoryPaths gathers local project paths recorded across AI coding tools
// (Claude Code, Codex CLI, Cursor, Windsurf) so smem init can initialize all active projects at once.
func DiscoverToolHistoryPaths(homeDir string, claudeProfiles []ClaudeProfile) map[string][]string {
	byKey := make(map[string]string)
	agentsByKey := make(map[string][]string)

	record := func(rawPath, agent string) {
		rawPath = strings.TrimSpace(rawPath)
		if rawPath == "" {
			return
		}
		clean := filepath.Clean(rawPath)
		if !filepath.IsAbs(clean) || !dirOrFileExists(clean) {
			return
		}
		k := cleanPathKey(clean)
		if _, ok := byKey[k]; !ok {
			byKey[k] = clean
		}
		if !containsString(agentsByKey[k], agent) {
			agentsByKey[k] = append(agentsByKey[k], agent)
		}
	}

	// 1. Claude Code .claude.json project keys
	for _, prof := range claudeProfiles {
		_, paths := BuildClaudeSlugIndex(prof)
		for _, p := range paths {
			record(p, "claude")
		}
	}

	// 2. Codex CLI config.toml [projects."..."] + .codex-global-state.json
	codexHome := resolveCodexHome(homeDir)
	for _, p := range readCodexProjectPaths(codexHome) {
		record(p, "codex")
	}

	// 3. Cursor & Windsurf workspaceStorage/*/workspace.json
	for _, p := range readVSCodeLikeWorkspaces(homeDir, "Cursor", ".cursor") {
		record(p, "cursor")
	}
	for _, p := range readVSCodeLikeWorkspaces(homeDir, "Windsurf", filepath.Join(".codeium", "windsurf")) {
		record(p, "windsurf")
	}

	out := make(map[string][]string, len(byKey))
	for k, clean := range byKey {
		out[clean] = agentsByKey[k]
	}
	return out
}

func readCodexProjectPaths(codexHome string) []string {
	var out []string

	// Parse [projects."..."] or [projects.'...'] headers in config.toml
	if raw, err := os.ReadFile(filepath.Join(codexHome, "config.toml")); err == nil {
		scanner := bufio.NewScanner(strings.NewReader(string(raw)))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "[projects.") || !strings.HasSuffix(line, "]") {
				continue
			}
			inner := strings.TrimSpace(line[len("[projects.") : len(line)-1])
			if len(inner) >= 2 && inner[0] == '"' && inner[len(inner)-1] == '"' {
				var unquoted string
				if err := json.Unmarshal([]byte(inner), &unquoted); err == nil && unquoted != "" {
					out = append(out, unquoted)
				}
			} else if len(inner) >= 2 && inner[0] == '\'' && inner[len(inner)-1] == '\'' {
				out = append(out, inner[1:len(inner)-1])
			}
		}
	}

	// Parse .codex-global-state.json workspace root arrays if present
	if raw, err := os.ReadFile(filepath.Join(codexHome, ".codex-global-state.json")); err == nil && len(raw) < 4*1024*1024 {
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err == nil {
			for _, key := range []string{"electron-saved-workspace-roots", "active-workspace-roots"} {
				if arr, ok := obj[key].([]any); ok {
					for _, it := range arr {
						if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
							out = append(out, s)
						}
					}
				}
			}
		}
	}

	return out
}

func readVSCodeLikeWorkspaces(homeDir, appName, dotRel string) []string {
	var storageRoots []string
	switch runtime.GOOS {
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			storageRoots = append(storageRoots, filepath.Join(appData, appName, "User", "workspaceStorage"))
		}
	case "darwin":
		storageRoots = append(storageRoots, filepath.Join(homeDir, "Library", "Application Support", appName, "User", "workspaceStorage"))
	default:
		storageRoots = append(storageRoots, filepath.Join(homeDir, ".config", appName, "User", "workspaceStorage"))
	}
	storageRoots = append(storageRoots, filepath.Join(homeDir, dotRel, "User", "workspaceStorage"))

	var out []string
	for _, root := range storageRoots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if !de.IsDir() {
				continue
			}
			wsJSON := filepath.Join(root, de.Name(), "workspace.json")
			raw, err := os.ReadFile(wsJSON)
			if err != nil || len(raw) > 64*1024 {
				continue
			}
			var ws struct {
				Folder string `json:"folder"`
			}
			if err := json.Unmarshal(raw, &ws); err == nil && strings.HasPrefix(ws.Folder, "file://") {
				if p := fileURIToLocalPath(ws.Folder); p != "" {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

func fileURIToLocalPath(rawURI string) string {
	u, err := url.Parse(rawURI)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	decoded, err := url.PathUnescape(u.Path)
	if err != nil {
		decoded = u.Path
	}
	if runtime.GOOS == "windows" && len(decoded) >= 3 && decoded[0] == '/' && isASCIILetter(decoded[1]) && decoded[2] == ':' {
		decoded = decoded[1:]
	}
	return filepath.FromSlash(decoded)
}

// ScanGitReposUnder walks user-specified code roots up to maxDepth to discover local Git repositories.
func ScanGitReposUnder(roots []string, maxDepth int) []string {
	if maxDepth <= 0 {
		maxDepth = 3
	}
	var repos []string
	seen := make(map[string]bool)

	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > maxDepth {
			return
		}
		if dirOrFileExists(filepath.Join(dir, ".git")) {
			clean := filepath.Clean(dir)
			k := cleanPathKey(clean)
			if !seen[k] {
				seen[k] = true
				repos = append(repos, clean)
			}
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, de := range entries {
			if !de.IsDir() {
				continue
			}
			name := de.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			switch strings.ToLower(name) {
			case "node_modules", "vendor", "dist", "build", "target", "out", "bin", "obj":
				continue
			}
			walk(filepath.Join(dir, name), depth+1)
		}
	}

	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if abs, err := filepath.Abs(r); err == nil && dirOrFileExists(abs) {
			walk(abs, 0)
		}
	}
	return repos
}
