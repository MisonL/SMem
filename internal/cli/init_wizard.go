package cli

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"strings"

	"smem/internal/adapters"
	"smem/internal/workspace"
)

type multiDirFlag []string

func (m *multiDirFlag) String() string {
	return strings.Join(*m, ",")
}

func (m *multiDirFlag) Set(val string) error {
	for _, part := range strings.Split(val, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			*m = append(*m, p)
		}
	}
	return nil
}

type initChecklistRow struct {
	kind         string // "global", "project", "zero_batch"
	globalIndex  int
	projectIndex int
	batchIndices []int
}

func runInit(args []string, layout workspace.Layout, in io.Reader, out, errOut io.Writer) error {
	fs := flag.NewFlagSet("smem init", flag.ContinueOnError)
	fs.SetOutput(errOut)

	var yes bool
	fs.BoolVar(&yes, "yes", false, "免交互一键执行推荐勾选项（全局接入 + 全机项目桥接 + 历史记忆导入）")
	fs.BoolVar(&yes, "y", false, "同 --yes，免交互一键执行")
	dryRun := fs.Bool("dry-run", false, "仅全机扫描并预览拟执行的汇总清单，不写入磁盘")
	agentsSpec := fs.String("agents", "auto", "auto、all 或逗号分隔的工具名")
	claudeMode := fs.String("claude-mode", "native", "Claude Code 协同模式：native（推荐）或 managed")
	projectRules := fs.Bool("project-rules", false, "在每个本地仓库根目录额外维护 AGENTS.md 与 SKILL.md（默认关闭，保持仓库干净）")
	noImport := fs.Bool("no-import", false, "仅初始化全局工具与本地项目桥接，跳过历史记忆导入")
	smemBin := fs.String("bin", "", "显式指定写入工具配置的 smem 可执行文件路径")
	asJSON := fs.Bool("json", false, "输出 JSON")
	var scanDirs multiDirFlag
	fs.Var(&scanDirs, "scan-dir", "额外扫描指定代码根目录下的 Git 仓库（可逗号分隔或重复传入）")

	if err := fs.Parse(args); err != nil {
		return err
	}

	scan, err := adapters.ScanMachine(layout, adapters.ScanMachineOptions{
		ScanDirs: scanDirs,
	})
	if err != nil {
		return err
	}

	applyOpts := adapters.ApplyMachineInitOptions{
		Agents:       *agentsSpec,
		ClaudeMode:   *claudeMode,
		ProjectRules: *projectRules,
		NoImport:     *noImport,
		DryRun:       *dryRun,
		ExplicitBin:  strings.TrimSpace(*smemBin),
	}

	// JSON mode: non-interactive deterministic output.
	if *asJSON {
		if *dryRun || (!yes && !isInteractiveInput(in)) {
			previewRes, err := adapters.ApplyMachineInit(layout, scan, adapters.ApplyMachineInitOptions{
				Agents:       applyOpts.Agents,
				ClaudeMode:   applyOpts.ClaudeMode,
				ProjectRules: applyOpts.ProjectRules,
				NoImport:     applyOpts.NoImport,
				DryRun:       true,
				ExplicitBin:  applyOpts.ExplicitBin,
			})
			if err != nil {
				return err
			}
			return writeJSON(out, map[string]any{
				"scan":   scan,
				"result": previewRes,
			})
		}
		execRes, err := adapters.ApplyMachineInit(layout, scan, applyOpts)
		if err != nil {
			return err
		}
		return writeJSON(out, map[string]any{
			"scan":   scan,
			"result": execRes,
		})
	}

	// Preview binary & target agents header for human display.
	previewBin, err := adapters.EnsurePersistentBinary(layout.SmemHome, applyOpts.ExplicitBin, true, false)
	if err != nil {
		return err
	}

	if *dryRun {
		_, _ = fmt.Fprintln(out, "=== SMem 全机一键初始化预览（--dry-run，未写入任何文件） ===")
		renderMachineScanHeader(out, layout, scan, previewBin)
		rows := buildInitChecklistRows(scan, false)
		renderMachineChecklist(out, scan, rows, *noImport)
		renderScanFootnotes(out, scan)
		_, _ = fmt.Fprintln(out, "\n提示：去掉 `--dry-run` 即可交互勾选执行，或附加 `--yes` 直接一键导入并初始化。")
		return nil
	}

	if !yes {
		if !isInteractiveInput(in) {
			_, _ = fmt.Fprintln(out, "=== SMem 全机扫描汇总（当前为非交互终端） ===")
			renderMachineScanHeader(out, layout, scan, previewBin)
			rows := buildInitChecklistRows(scan, false)
			renderMachineChecklist(out, scan, rows, *noImport)
			renderScanFootnotes(out, scan)
			_, _ = fmt.Fprintln(out, "\n提示：请在交互终端运行 `smem init`（或 `npx smem-cli`）回车确认，或附加 `--yes` 免交互一键完成全部初始化与导入。")
			return nil
		}

		confirmed, err := promptInteractiveMachineInit(&scan, layout, previewBin, *noImport, in, out)
		if err != nil {
			return err
		}
		if !confirmed {
			_, _ = fmt.Fprintln(out, "已取消全机初始化（未修改任何文件）。")
			return nil
		}
	} else {
		_, _ = fmt.Fprintln(out, "=== SMem 全机一键初始化（--yes 自动执行） ===")
		renderMachineScanHeader(out, layout, scan, previewBin)
		renderScanFootnotes(out, scan)
	}

	res, err := adapters.ApplyMachineInit(layout, scan, applyOpts)
	if err != nil {
		return err
	}

	renderMachineInitOutcome(out, res)
	return nil
}

func renderMachineScanHeader(out io.Writer, layout workspace.Layout, scan adapters.MachineScanResult, binRes adapters.PersistBinResult) {
	agentsLabel := strings.Join(scan.DetectedAgents, ", ")
	if agentsLabel == "" {
		agentsLabel = "claude, codex（默认兜底）"
	}
	_, _ = fmt.Fprintf(out, "- 检测到的 AI 工具：%s\n", agentsLabel)
	_, _ = fmt.Fprintf(out, "- 统一命令固化位置：%s\n", binRes.BinPath)
	_, _ = fmt.Fprintf(out, "- 全局记忆目录：    %s\n", layout.GlobalDir)

	withPending := 0
	totalPending := 0
	for _, p := range scan.Projects {
		if p.PendingMemories > 0 {
			withPending++
			totalPending += p.PendingMemories
		}
	}
	for _, gs := range scan.GlobalSources {
		if gs.Selected {
			totalPending += gs.PendingCount
		}
	}
	_, _ = fmt.Fprintf(out, "- 全机项目汇总：    共发现 %d 个本地 Git 项目（其中 %d 个含待导入记忆，预计新增导入 %d 条）\n",
		len(scan.Projects), withPending, totalPending)
}

func buildInitChecklistRows(scan adapters.MachineScanResult, expandZeroProjects bool) []initChecklistRow {
	var rows []initChecklistRow
	for i := range scan.GlobalSources {
		rows = append(rows, initChecklistRow{kind: "global", globalIndex: i})
	}

	var zeroIndices []int
	for i, p := range scan.Projects {
		if p.TotalMemories > 0 {
			rows = append(rows, initChecklistRow{kind: "project", projectIndex: i})
		} else {
			zeroIndices = append(zeroIndices, i)
		}
	}

	if len(zeroIndices) > 0 {
		if expandZeroProjects || len(zeroIndices) <= 5 {
			for _, idx := range zeroIndices {
				rows = append(rows, initChecklistRow{kind: "project", projectIndex: idx})
			}
		} else {
			rows = append(rows, initChecklistRow{kind: "zero_batch", batchIndices: zeroIndices})
		}
	}
	return rows
}

func renderMachineChecklist(out io.Writer, scan adapters.MachineScanResult, rows []initChecklistRow, noImport bool) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "\n（未在工具历史记录中发现本地项目或待导入记忆，将仅完成本机 AI 工具全局接入）")
		return
	}

	_, _ = fmt.Fprintln(out, "\n待执行汇总清单（`[x]` 表示已勾选）：")
	for idx, r := range rows {
		num := idx + 1
		switch r.kind {
		case "global":
			gs := scan.GlobalSources[r.globalIndex]
			mark := "[ ]"
			if gs.Selected {
				mark = "[x]"
			}
			statusNote := fmt.Sprintf("待导入 %d 条（共 %d 条）", gs.PendingCount, gs.TotalCount)
			if gs.PendingCount == 0 {
				statusNote = fmt.Sprintf("已同步（共 %d 条）", gs.TotalCount)
			}
			if !gs.DefaultSelected && !gs.Selected {
				statusNote += " · 默认跳过"
			}
			if noImport {
				statusNote = "已指定 --no-import 跳过导入"
			}
			_, _ = fmt.Fprintf(out, "  %s %2d. [全局记忆] %-38s | %s\n", mark, num, gs.Label, statusNote)

		case "project":
			p := scan.Projects[r.projectIndex]
			mark := "[ ]"
			if p.Selected {
				mark = "[x]"
			}
			var memSummary string
			switch {
			case noImport:
				memSummary = "仅初始化项目桥接"
			case p.PendingMemories > 0:
				memSummary = fmt.Sprintf("待导入 %2d 条 (%s)", p.PendingMemories, summarizeSourceLabels(p.Sources))
			case p.TotalMemories > 0:
				memSummary = fmt.Sprintf("已同步（原 %d 条）", p.TotalMemories)
			default:
				memSummary = "无旧记忆，初始化接入"
			}
			wtSuffix := ""
			if len(p.Worktrees) > 0 {
				wtSuffix = fmt.Sprintf(" (+%d 个工作树)", len(p.Worktrees))
			}
			_, _ = fmt.Fprintf(out, "  %s %2d. [本地项目] %-26s | %-28s | %s%s\n",
				mark, num, truncateDisplay(p.Name, 26), memSummary, p.MainRepoRoot, wtSuffix)

		case "zero_batch":
			selectedCount := 0
			var sampleNames []string
			for _, pi := range r.batchIndices {
				if scan.Projects[pi].Selected {
					selectedCount++
				}
				if len(sampleNames) < 4 {
					sampleNames = append(sampleNames, scan.Projects[pi].Name)
				}
			}
			mark := "[ ]"
			if selectedCount > 0 {
				mark = "[x]"
			}
			previewNames := strings.Join(sampleNames, ", ")
			if len(r.batchIndices) > len(sampleNames) {
				previewNames += " 等"
			}
			_, _ = fmt.Fprintf(out, "  %s %2d. [项目批次] 其余 %d 个无旧记忆的本地 Git 项目（%s）| 一并初始化目录桥接（输入 v 可展开明细）\n",
				mark, num, len(r.batchIndices), previewNames)
		}
	}
}

func renderScanFootnotes(out io.Writer, scan adapters.MachineScanResult) {
	if scan.IgnoredNoiseCount > 0 || scan.OrphanDirCount > 0 {
		var notes []string
		if scan.IgnoredNoiseCount > 0 {
			notes = append(notes, fmt.Sprintf("自动过滤 %d 个临时沙箱/空缓存目录", scan.IgnoredNoiseCount))
		}
		if scan.OrphanDirCount > 0 {
			notes = append(notes, fmt.Sprintf("跳过 %d 个原项目文件夹已删除的旧残留目录", scan.OrphanDirCount))
		}
		_, _ = fmt.Fprintf(out, "\n注：%s。\n", strings.Join(notes, "；"))
	}
}

func promptInteractiveMachineInit(scan *adapters.MachineScanResult, layout workspace.Layout, binRes adapters.PersistBinResult, noImport bool, in io.Reader, out io.Writer) (bool, error) {
	expanded := false
	reader := bufio.NewReader(in)

	for {
		_, _ = fmt.Fprintln(out, "\n=== SMem 全机一键初始化与历史记忆汇总导入 ===")
		renderMachineScanHeader(out, layout, *scan, binRes)
		rows := buildInitChecklistRows(*scan, expanded)
		renderMachineChecklist(out, *scan, rows, noImport)
		renderScanFootnotes(out, *scan)

		if len(rows) == 0 {
			_, _ = fmt.Fprint(out, "\n操作：直接回车=完成全局工具接入 | q=取消\n> ")
		} else {
			_, _ = fmt.Fprint(out, "\n操作：直接回车=一键执行已勾选项 | 输入编号切换勾选（如 2 或 3-6）| a=重置推荐勾选 | n=全不选项目/记忆 | v=展开全部项目 | q=取消\n> ")
		}

		rawLine, readErr := reader.ReadString('\n')
		line := strings.TrimSpace(rawLine)
		if readErr != nil && line == "" {
			return false, nil
		}
		if line == "" {
			return true, nil
		}

		switch strings.ToLower(line) {
		case "q", "quit", "exit", "cancel":
			return false, nil
		case "v", "expand", "more":
			expanded = !expanded
			continue
		case "a", "all":
			for i := range scan.GlobalSources {
				scan.GlobalSources[i].Selected = scan.GlobalSources[i].DefaultSelected
			}
			for i := range scan.Projects {
				scan.Projects[i].Selected = true
			}
			continue
		case "n", "none":
			for i := range scan.GlobalSources {
				scan.GlobalSources[i].Selected = false
			}
			for i := range scan.Projects {
				scan.Projects[i].Selected = false
			}
			continue
		}

		if len(rows) == 0 {
			continue
		}
		indices, err := parseSelectionIndices(line, len(rows))
		if err != nil {
			_, _ = fmt.Fprintf(out, "输入提示：%v\n", err)
			continue
		}
		for _, rowIdx := range indices {
			r := rows[rowIdx]
			switch r.kind {
			case "global":
				scan.GlobalSources[r.globalIndex].Selected = !scan.GlobalSources[r.globalIndex].Selected
			case "project":
				scan.Projects[r.projectIndex].Selected = !scan.Projects[r.projectIndex].Selected
			case "zero_batch":
				anySelected := false
				for _, pi := range r.batchIndices {
					if scan.Projects[pi].Selected {
						anySelected = true
						break
					}
				}
				for _, pi := range r.batchIndices {
					scan.Projects[pi].Selected = !anySelected
				}
			}
		}
	}
}

func renderMachineInitOutcome(out io.Writer, res adapters.MachineInitResult) {
	_, _ = fmt.Fprintln(out, "\n=== 全机初始化执行完成 ===")
	if res.PersistentBin.Action == "created" || res.PersistentBin.Action == "updated" {
		_, _ = fmt.Fprintf(out, "- 本机引擎已固化：%s（%s）\n", res.PersistentBin.BinPath, res.PersistentBin.Action)
	} else {
		_, _ = fmt.Fprintf(out, "- 本机引擎路径：  %s\n", res.PersistentBin.BinPath)
	}
	_, _ = fmt.Fprintf(out, "- 已接入 AI 工具：%s\n", strings.Join(res.SelectedAgents, ", "))

	changedGlobal := 0
	for _, a := range res.GlobalActions {
		if a.Action != "unchanged" {
			changedGlobal++
		}
	}
	_, _ = fmt.Fprintf(out, "- 全局配置维护：  检查 %d 项（实际新增/更新 %d 项，原配置已自动备份至 ~/.smem/backups/）\n",
		len(res.GlobalActions), changedGlobal)
	_, _ = fmt.Fprintf(out, "- 项目桥接完成：  共初始化 %d 个本地 Git 项目（均不污染 git status）\n", res.TotalProjectsInit)

	secretNote := ""
	if res.TotalSecretsBlocked > 0 {
		secretNote = fmt.Sprintf("（其中自动拦截疑似密钥 %d 条）", res.TotalSecretsBlocked)
	}
	_, _ = fmt.Fprintf(out, "- 历史记忆导入：  共新增导入 %d 条，跳过已存在/重复/空文件 %d 条%s\n",
		res.TotalImported, res.TotalSkipped, secretNote)
	_, _ = fmt.Fprintln(out, "\n提示：重启正在运行的 AI 编程工具会话后，所有项目即可共享同一套全局与项目记忆。")
}

func summarizeSourceLabels(sources []adapters.DiscoveredMemorySource) string {
	seen := make(map[string]bool)
	var labels []string
	for _, s := range sources {
		short := s.Agent
		switch s.Agent {
		case "claude":
			short = "Claude"
		case "cline":
			short = "Cline"
		case "smem-share":
			short = "团队共享"
		}
		if !seen[short] {
			seen[short] = true
			labels = append(labels, short)
		}
	}
	return strings.Join(labels, "+")
}

func truncateDisplay(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes-1]) + "…"
}
