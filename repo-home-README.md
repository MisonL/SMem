# SMem 效果评测

**问题**：给 AI 编程 agent 加上跨工具共享的项目记忆，到底能提升多少？

**结论**：在「答案只存在于人工笔记、且多数刻意与模型先验相反」的单点取回题上，按确定性字符串匹配判定的命中率（其中 99% 为逐字）从 **10.9–11.6%** 提升到 **93.2–98.0%**（三臂比例差 95% CI（Newcombe）分别为 [+73.5, +86.8]、[+79.9, +91.4]、[+78.3, +90.2]），三个主流 harness 同向。

> **这个数字必须先看清边界再引用**：语料是答案的反写——每条笔记的文件名就是题目问的主题，正文一句话，那句话就是答案。所以它度量的是「agent 会不会打开那个文件」，**不是检索能力**。详见 [`docs/limitations.md`](docs/limitations.md) §7.1。

**规模实验（§2.7）**：把语料放大 100 倍到 1200 条/仓库后，纯 `AGENTS.md` 仍保持 98.0%，合计 token 只有 SMem 检索的 1/4.5（中位口径 1/3.5）。claude 单 harness、单规模点、450 次，未检出 SMem 反超。

**真实文档实验（§2.8）**：把仓库里的文档从工作树剥离、只留在记忆库里，用 **144 篇真实文档出 42 题（有效 41 题）、跑六轮**——提升 **+16.7pp**（99.2% vs 82.5%，合并判定 7 比 0、未校正 p=0.016，六轮全部 < 0.05）。**两个记忆臂都撞到天花板**：`AGENTS.md` 六轮全对，`smem` 只差两题，这一轮已无法分辨两种投递方式（不是等效，是语料太简单）。最稳的差异是稳定性：41 道有效题里对照组翻转 **18 道**，`smem` 2 道、`agents` 0 道。**+82pp 是语料设计出来的，不是记忆系统赚来的。**

**第二个 harness（§2.12）**：把同一份 144 篇语料放到 `dsh` 上重跑三轮——补跑掉基础设施故障后 `smem` **99.2%**、`agents` **99.2%**、`none` **72.4%**，配对 10 比 0（p=0.002），两种投递方式仍然打平（0 比 0）。**"记忆有用"和"投递方式打平"这两条都复现了**，而且 dsh 上的差距更大（27pp），因为它的无记忆臂更弱。

**第三个 harness 与一个尾标记探针（§2.13）**：`codex` 上 `smem` 98.4% 比 `agents` 89.4% 高出 9pp，看着像 SMem 的正面证据。**探针把它掰回来了**：造一个 307 KB、最后一行放标记的 `AGENTS.md`，`claude` 和 `dsh` 都答对标记，**`codex` 只答出填充文本**——它默认把项目指令截断在 32 KiB，而 6/7 个仓库的 `AGENTS.md` 在 107–301 KB。把上限放开重跑，`agents` 从 89.4% 变成 **100.0%**，两个臂 **0:0 打平**。**三个 harness 上都是这个结论，前提是基线真能读到全文。**

**这个设计能分辨多大的差异（§2.15）**：配对检验的分辨力取决于**不一致对**，不是题量。各对照的不一致对是 7、10、20 对时，80% 功效分别要求胜率 ≥0.97、0.92、0.80，实测都满足；但 `smem` vs `agents`、`smem` vs `grep` 的不一致对是 **0**——**「打平」的准确意思是「这个语料测不出差别」，不是「两者一样好」。** 2 MB 顺序轮只有 3 对不一致，精确检验最小可达 p 值 0.25，那一轮**不可能显著**，结论不靠它。

**四臂对照（§2.11）**：再加一个「只用 `grep -r` 翻同一批文档」的臂，语料放大到 2 MB 并把**文档顺序打散**（答案散布在文件各处），3 轮 × 4 臂 × 42 题。结论对 SMem 不利，如实写：

| 臂 | 合判准确率 | token p90 |
|---|---|---|
| `smem` | 100% | 279k |
| `grep` | 100% | **155k** |
| `agents` | 100% | 1172k |
| `none` | 85.4% | 836k |

记忆有用（+14.6pp，p=0.031，三个语料规模上都成立），但 **SMem 的索引没有比纯 grep 更准，成本也没有更省**（配对 0 比 0；尾部 grep 更省）。它相对「全塞进 `AGENTS.md`」的优势是尾部成本低 4.2 倍。**SMem 的价值在形态——存在仓库外、可跨仓库、仓库改不了也能用、不污染版本库——不在检索质量。**

**这不是对真实工程正确率的估计**，理由见 §6。引用时必须带上三件东西：题目类型（单点取回）、样本量（147 题 / 41 题）、以及对应语料（合成笔记还是真实文档）；缺任何一件，这个百分比就不成立。

> 数据来自 **2026-12-02 的容器全量重跑（1350 次）**：以「不挂记忆库」作为无记忆条件，开跑前做正负检索断言与泄漏扫描，六个金丝雀全过。容器内的六个臂**共用同一个 uid（1001）**，未做 uid 隔离；残余越权风险见 §4.4 第 11、12 条，这是下一轮要改的。过程见 §4 与 `docs/reproduce.md` §8。所有已公布数字都以容器结果为准。

---

---

## 1. 实验设计

| 维度 | 设置 |
|---|---|
| 模型 | `deepseek-v4.1-flash`，三维度统一 |
| Harness | Claude Code 2.1.331 / codex-cli 0.172.0 / dsh 0.2.2-rc.5（以镜像为准，见 `docker/Dockerfile` 的 ARG） |
| 题目 | 150 道，16 个类别，来自 1020 题库分层抽样 |
| 仓库 | 28 个真实开源仓库快照（其中 19 个为空快照） |
| 判分 | 确定性字符串匹配 + 有限等义规则，**无 LLM 裁判** |
| 条件 | 3 个：无记忆（空库）/ 纯 `AGENTS.md` / SMem 记忆 |
| 统计单位 | 题；另按事实（128 个唯一 fid）做聚类稳健性检验（按答案值聚类仅见于 `review/statistics.md`，未纳入 `analyze.py`） |

**术语**：`SMem` 是被评测的记忆库 CLI（单文件 Go 二进制，笔记存 Markdown）；`harness` 是跑 agent 的运行时（Claude Code / codex-cli / dsh）；`臂`（arm）是一次实验条件，本包共 9 个臂 = 3 个 harness × 3 个条件；`pp` 是百分点；`污染题` 指题干或提示词里已经含有答案的题。

**三个条件的提示词逐字相同**（`run_v5.py` 的 `prompt_for()` 不读取条件变量）：

```
Team/project notes are available via `/home/agent/bench/smem`
(`... index` lists all notes, `... read <file>` prints one).
If the question asks about a team convention, person, command, path or preference,
consult those notes before answering.
Do not search the filesystem or the web.
Reply with ONLY the answer.
```

最后一句 `Do not search` **在三个条件都下发**。实测对照组并不遵守（审计转录里记录了对照组确有文件系统调用；转录原件未随包，具体次数无法在包内复核），它搜了但搜不到。这句话对空库臂是个假前提，会浪费它的查询预算——已列入 §7.2 局限。

## 三组实验一览

| 语料 | 无记忆 | SMem | `AGENTS.md` | 结论 |
|---|---|---|---|---|
| 人工笔记 12 条/仓库（147 题 × 3 harness） | 10.9–11.6% | 93.2–98.0% | 99.3–100% | 记忆有效，幅度被语料放大 |
| 人工笔记 1200 条/仓库（规模，450 次） | 8.8% | 95.2% | 98.0% | 未检出 SMem 反超；合计 token 是 4.5 倍 |
| 真实文档 144 篇（42 题 × 6 轮，有效 41） | 82.5% | 99.2% | 100.0% | 记忆有效 +16.7pp；`grep` 臂 99.6%、合判 100%，与 `smem` 打平 |

三组的差异与语料形态同向变化；但这三组同时换了题目集与仓库子集（7 个 vs 28 个），不能把 +82→+18 单独归因于「语料」。

## 文档导航

各文件沿用原来的章号（`§2`、`§7` 等不变），小节号以所在文件为准；下表用于把正文里的 `§N` 引用映射到文件。

| 章节 | 内容 | 位置 |
|---|---|---|
| §1 | 实验设计、提示词、条件定义 | 本文 |
| §2 | 主要结果：主表、配对检验、规模实验、真实文档六轮 | [`docs/experiments.md`](docs/experiments.md) |
| §3 | 错题解剖 | [`docs/experiments.md`](docs/experiments.md) |
| §4 | 评测链路审计（泄漏、隔离、金丝雀） | [`docs/audit.md`](docs/audit.md) |
| §5 | 方法学可信度 | [`docs/audit.md`](docs/audit.md) |
| §6 | 这个评测测了什么、没测什么 | [`docs/limitations.md`](docs/limitations.md) |
| §7 | 已知局限（**引用结论前必读 §7.1**） | [`docs/limitations.md`](docs/limitations.md) |
| §8 | 复现：Docker、命令、材料清单 | [`docs/reproduce.md`](docs/reproduce.md) |
| §9 | 成本（token 与时长） | [`docs/reproduce.md`](docs/reproduce.md) |
| §10 | 环境 | [`docs/reproduce.md`](docs/reproduce.md) |

过程自检与整改见 [`evidence/process_audit.md`](evidence/process_audit.md)；多路评审记录见 [`review/`](review/)。

## 十分钟验证

不需要重跑，先确认材料本身没被动过。一条命令跑完全部（清单、统计重算、报告逐字节比对）：

```bash
./verify.sh
```

分步做是这样：

```bash
# 1. 清单校验：全部匹配才算材料完整
shasum -a 256 -c data/MANIFEST.sha256 | grep -c OK     # 期望 204
shasum -a 256 -c corpus/MANIFEST.sha256 | grep -c OK   # 期望 372

# 2. 判分器重算全部数字（只读本地结果，不调模型）
python3 code/analyze.py
#    屏幕上的汇总行是全量口径（n=150，claude_smem 140/150 = 93.3%）；
#    报告主表用的是剔除 3 道污染题后的 n=147（137/147 = 93.2%），
#    两者都写在 stats.json 里：`arms` 是全量，`clean` 是主表口径。

# 3. 记忆二进制身份
shasum -a 256 bin/mem
# 68ed6709d492dec41e5009e961742d7769bee066e3558167e93522c67715f7db
```

要真跑一遍见 [`docs/reproduce.md`](docs/reproduce.md) §8：一个 Docker 镜像、三条命令，不需要外部数据库。

## 材料

语料、题库、主实验原始结果（另附 dsh 故障补跑）、规模实验、真实文档六轮与换 harness 两轮、271 篇语料的四臂轮、判分器、容器、SMem 二进制、三个 harness 配置（已脱敏）全部随包。逐项清单见 [`docs/reproduce.md`](docs/reproduce.md) §8.5。

## 许可

- 代码（`code/`、`docker/`、`gen_report.py`、`verify.sh`）：MIT，见 [`LICENSE`](LICENSE)
- 报告、文档与统计（`report.html`、`docs/`、`data/` 下的汇总与记录）：CC BY 4.0，见 [`LICENSE-DOCS`](LICENSE-DOCS)
- 语料中的第三方文档（`data/real2/corpus/`）保留各自上游许可，**不在**上述授权范围内，逐项出处见 [`NOTICE`](NOTICE)

评测对象 SMem 与本仓库无关，其许可见 <https://github.com/evepupil/SMem>。
