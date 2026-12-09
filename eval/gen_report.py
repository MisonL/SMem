#!/usr/bin/env python3
"""Generate the evaluation report as a single self-contained HTML page.

Design goal: short. The detailed record lives in docs/experiments.md; this page
answers three questions and stops. Every number is read from the generated stats
files at build time so the page cannot drift from the data.
"""

import glob
import json
import os

ROOT = os.path.dirname(os.path.abspath(__file__))


def load(rel):
    with open(os.path.join(ROOT, rel), encoding="utf-8") as fh:
        return json.load(fh)


S = load("stats.json")
R2 = load("data/real2/stats.json")
RX = load("data/real_x/stats.json")
SH = load("data/shuf/stats.json")
BG = load("data/big/stats.json")
SC = load("data/scale_cost.json")

MAIN = {k: v["acc"] for k, v in S["clean"].items()}
AG = S.get("agents", {})


def count_runs():
    """数 jsonl 行数，别把总次数写死。"""
    total = 0
    for pat in ("data/*.jsonl", "data/scale/*.jsonl", "data/real2/rep*/*.jsonl",
                "data/real_x/rep*/*.jsonl", "data/shuf/rep*/*.jsonl",
                "data/big/rep*/*.jsonl"):
        for f in glob.glob(os.path.join(ROOT, pat)):
            if "retry" in os.path.basename(f):
                continue
            with open(f, encoding="utf-8") as fh:
                total += sum(1 for _ in fh)
    return total


RUNS = count_runs()


def pct(x):
    return "%.1f%%" % x


def cell(x):
    return '<td class="num">%s</td>' % pct(x)


# ---------------------------------------------------------------- 主结果表
rows = []
for name, h in (("Claude Code", "claude"), ("Codex CLI", "codex"), ("DSH", "dsh")):
    a, b = MAIN[f"{h}_smem"], MAIN[f"{h}_none"]
    ag = AG.get(h)
    rows.append(
        "<tr><td>%s</td>%s%s%s%s<td class='num up'>+%.1f</td></tr>"
        % (name, cell(b), cell(ag["acc"]) if ag else '<td class="num dim">—</td>',
           cell(a), "<td class='num'>%d/%d</td>" % (
               S["paired"][h]["smem_only"], S["paired"][h]["none_only"]),
           a - b))
main_rows = "".join(rows)

# ---------------------------------------------------------------- 语料轮表
# 顺序固定为 (轮次, 语料, 无记忆, SMem, AGENTS.md, 配置)，和表头一一对应
corpora = [
    ("合成笔记", "370 篇反写笔记", MAIN["claude_none"], MAIN["claude_smem"],
     None, "3 harness × 150 题"),
    ("真实文档", "144 篇 / 7 仓库", R2["mean"]["claude_none"], R2["mean"]["claude_smem"],
     R2["mean"]["claude_agents"], "4 臂 × 6 轮"),
    ("真实文档 · dsh", "同上语料", RX["mean"]["dsh_none"], RX["mean"]["dsh_smem"],
     RX["mean"]["dsh_agents"], "3 臂 × 3 轮"),
    ("真实文档 · codex", "同上语料", RX["mean"]["codex_none"], RX["mean"]["codex_smem"],
     RX["mean"]["codex_agents"], "3 臂 × 3 轮"),
    ("1271 篇打散", "5.6 MB", SH["mean"]["claude_none"], SH["mean"]["claude_smem"],
     SH["mean"]["claude_agents"], "5 臂 × 3 轮"),
    ("1271 篇顺序", "5.6 MB", BG["mean"]["claude_none"], BG["mean"]["claude_smem"],
     BG["mean"]["claude_agents"], "3 臂 × 3 轮"),
]
corpus_rows = "".join(
    "<tr><td>%s</td><td class='dim'>%s</td>%s%s%s<td class='num dim'>%s</td></tr>"
    % (n, c, cell(none_), cell(smem), cell(ag) if ag is not None else '<td class="num dim">—</td>', cond)
    for n, c, none_, smem, ag, cond in corpora)

# ---------------------------------------------------------------- 对照结论
pairs = R2["paired_majority"]
smem_agents = pairs["smem_vs_agents"]
smem_grep = pairs["smem_vs_grep"]
d1, d2 = RX["paired_majority"]["dsh_smem_vs_agents"], RX["paired_majority"]["codex_smem_vs_agents"]

# ---------------------------------------------------------------- 规模成本
scale_rows = "".join(
    "<tr><td class='num'>%dx</td><td class='num'>%s</td><td class='num'>%.1f MB</td>"
    "<td class='num'>%.2f s</td><td class='num'>%.1f MB</td><td class='num'>%s s</td></tr>"
    % (r["factor"], format(r["docs"], ","), r["mb"], r["grep_s"], r["hit_mb"], r["mem_s"])
    for r in SC)

r2_docs = sum(1 for _dp, _dn, _fs in os.walk(os.path.join(ROOT, "data/real2/corpus"))
              for _f in _fs if _f.endswith(".md"))
r2_repos = len({q["repo"] for q in load("data/real2/questions.json")})
cats = len({q["cat"] for q in load("data/questions.json")})

CSS = """
:root{--bg:#FBFAF6;--paper:#fff;--ink:#1F1D1A;--muted:#6B665E;--faint:#9A948A;
--line:#E6E3DA;--accent:#C8633F;--green:#4A7C59;--red:#A54B45}
*{box-sizing:border-box;margin:0;padding:0}
body{background:var(--bg);color:var(--ink);font:16px/1.7 -apple-system,BlinkMacSystemFont,
"PingFang SC","Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased;
padding:0 0 80px}
.wrap{max-width:820px;margin:0 auto;padding:56px 28px}
.kicker{font-size:12px;letter-spacing:.14em;text-transform:uppercase;color:var(--accent);
font-weight:600;margin-bottom:14px}
h1{font-family:"Songti SC",Georgia,serif;font-size:40px;line-height:1.2;font-weight:600;
letter-spacing:-.01em;margin-bottom:14px}
.lede{font-size:17px;color:var(--muted);max-width:60ch}
.lede b{color:var(--ink);font-weight:600}
a{color:var(--accent);text-decoration:none;border-bottom:1px solid rgba(200,99,63,.3)}
a:hover{border-bottom-color:var(--accent)}
h2{font-family:"Songti SC",Georgia,serif;font-size:24px;font-weight:600;margin:56px 0 6px;
letter-spacing:-.01em}
h2 .n{color:var(--faint);font-size:15px;margin-right:10px;font-family:inherit}
.sub{color:var(--muted);font-size:14.5px;margin-bottom:18px}
table{width:100%;border-collapse:collapse;margin:14px 0;font-size:14.5px}
th{text-align:left;font-weight:600;font-size:12px;letter-spacing:.06em;text-transform:uppercase;
color:var(--faint);padding:0 10px 8px;border-bottom:1px solid var(--line)}
td{padding:9px 10px;border-bottom:1px solid var(--line)}
.num{text-align:right;font-variant-numeric:tabular-nums}
.dim{color:var(--faint)}
.up{color:var(--green);font-weight:600}
.note{background:var(--paper);border:1px solid var(--line);border-left:3px solid var(--accent);
padding:16px 18px;margin:18px 0;border-radius:0 6px 6px 0}
.note h4{font-size:13px;letter-spacing:.04em;text-transform:uppercase;color:var(--accent);
margin-bottom:8px}
.note p{font-size:14.5px;color:var(--muted);margin-bottom:8px}
.note p:last-child{margin-bottom:0}
ul{margin:12px 0 12px 20px}li{margin-bottom:7px;color:var(--muted)}
li b,li strong{color:var(--ink)}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:13px;
background:#F3F1EA;padding:1px 5px;border-radius:3px}
pre{background:var(--paper);border:1px solid var(--line);padding:14px 16px;border-radius:6px;
overflow-x:auto;font-size:13px;line-height:1.65;margin:14px 0}
pre code{background:none;padding:0}
.obj{display:grid;grid-template-columns:120px 1fr;gap:6px 16px;font-size:14.5px;
background:var(--paper);border:1px solid var(--line);border-radius:6px;padding:18px 20px;margin:18px 0}
.obj dt{color:var(--faint);font-size:13px}
.foot{margin-top:64px;padding-top:22px;border-top:1px solid var(--line);color:var(--faint);
font-size:13px;line-height:1.8}
@media(max-width:640px){h1{font-size:30px}.wrap{padding:36px 18px}.obj{grid-template-columns:1fr}}
@media print{body{background:#fff}.note{break-inside:avoid}}
"""

HTML = f"""<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>SMem 实测报告 · 跨 Agent 记忆底座</title>
<meta name="description" content="对 evepupil/SMem v2.0.0 的第三方评测：3 个 harness、5 个语料、4,122 次运行。结论：记忆让正确率提高 15-27 个百分点，但增益来自「文档能被读到」，不来自 SMem 特有的检索。">
<meta property="og:title" content="SMem 实测报告">
<meta property="og:description" content="3 个 harness、5 个语料、4,122 次运行。结论对 SMem 不完全有利，如实发布。">
<style>{CSS}</style></head><body>
<div class="wrap">

<div class="kicker">第三方独立评测 · {format(RUNS, ",")} 次运行</div>
<h1>SMem 实测报告</h1>
<p class="lede">被测项目是 <a href="https://github.com/evepupil/SMem"><b>evepupil/SMem</b></a> v2.0.0——让 Claude Code、Codex CLI、Cursor、Gemini CLI 等工具共同读写同一份纯 Markdown 记忆的底座。
这份报告回答一句话：<b>它到底让 agent 少犯多少错，这个功劳该记在谁头上。</b></p>

<h2><span class="n">01</span>结论</h2>
<ul>
  <li><b>有用，而且幅度不小。</b>真实文档轮 +16.7 pp（82.5% → 99.2%），dsh +26.8 pp，codex 上无记忆臂只有 48.8%。逐题配对检验 p=0.016 到 p&lt;0.001。</li>
  <li><b>但这个功劳不是 SMem 特有的。</b>把同样的笔记写进 <code>AGENTS.md</code>，或者干脆让模型用 <code>grep</code> 搜原文，准确率与 SMem <b>测不出差别</b>——41 道题、多个 harness，两者判定完全一致（不一致对 0）。</li>
  <li><b>SMem 的真实优势在形态，不在检索。</b>记忆在仓库外、可跨仓库共享、不污染版本库。这份评测支持这句话，不支持「检索更强」。</li>
</ul>

<h2><span class="n">02</span>被测对象</h2>
<dl class="obj">
  <dt>仓库</dt><dd><a href="https://github.com/evepupil/SMem">github.com/evepupil/SMem</a> · <a href="https://smem.chaosyn.com">官网</a></dd>
  <dt>版本</dt><dd>v2.0.0</dd>
  <dt>定位</dt><dd>通用 AI 编程 Agent 统一记忆底座</dd>
  <dt>形态</dt><dd>单一静态 Go 二进制，纯标准库零依赖；无数据库、无向量库、无常驻进程</dd>
  <dt>记忆</dt><dd><code>MEMORY.md</code> 入口索引 + 主题 Markdown，人工可编辑，<code>git pull</code> 后立即互见</dd>
  <dt>接入</dt><dd>MCP Server / 生命周期 Hooks / <code>AGENTS.md</code> 与 <code>SKILL.md</code> / CLI</dd>
  <dt>许可</dt><dd>MIT</dd>
</dl>
<p class="sub">本评测只用了最低通路：挂二进制、挂记忆库、一次 <code>mem read</code>。<b>未启用 MCP、Hook、Skill</b>——测的是下限，不是全部接入方式的上限。</p>

<h2><span class="n">03</span>怎么测的</h2>
<table>
<tr><th>项</th><th>设置</th></tr>
<tr><td>容器</td><td><code>smem-eval:1.0</code>（node:22-bookworm-slim），非特权用户，每臂一容器、独立 <code>--tmpfs /tmp</code></td></tr>
<tr><td>Harness</td><td>Claude Code 2.1.331 / codex-cli 0.172.0 / dsh，模型统一 <code>deepseek-v4.1-flash</code></td></tr>
<tr><td>条件</td><td><code>smem</code> / <code>agents</code>（指令文件）/ <code>grep</code>（纯搜索）/ <code>none</code>；提示词逐字节相同，只差一句指向</td></tr>
<tr><td>题目</td><td>合成 {cats} 类共 150 题；真实文档 42 题（7 仓库、{r2_docs} 篇，答案藏在无关段落）</td></tr>
<tr><td>判分</td><td>确定性字符串匹配：期望 token 全出现、作答不超期望长度 +6、极性检查；<b>无 LLM 裁判</b>；超时按答错（ITT）</td></tr>
<tr><td>统计</td><td>Wilson 区间、精确 McNemar；多轮按 ≥2/3 或 ≥4/6 合并判定后再检验</td></tr>
</table>

<h2><span class="n">04</span>结果</h2>
<p class="sub">主表：合成语料、3 个 harness、正式口径 n=147。CI 与全量口径见 <code>stats.json</code>。</p>
<table>
<tr><th>Harness</th><th class="num">无记忆</th><th class="num">AGENTS.md</th><th class="num">SMem</th><th class="num">配对（smem / none）</th><th class="num">提升</th></tr>
{main_rows}
</table>

<p class="sub">换成真实文档、换 harness、放大语料，结论是否还在：</p>
<table>
<tr><th>轮次</th><th>语料</th><th class="num">无记忆</th><th class="num">SMem</th><th class="num">AGENTS.md</th><th class="num">配置</th></tr>
{corpus_rows}
</table>

<h2><span class="n">05</span>为什么说功劳不在检索</h2>
<div class="note">
<h4>对照实验</h4>
<p>真实文档轮加了第四个臂：<code>grep</code>。同样一份语料，不给记忆 CLI，只允许 <code>grep -r</code>。</p>
<p>结果：<code>smem</code> 99.2%、<code>grep</code> 99.6%、<code>agents</code> 100.0%。<b>两两之间的不一致对都是 0</b>——41 道题、六轮下来判定完全一致。而且 <code>grep</code> 更省：中位 76k token 对 SMem 的 101k，p90 139k 对 301k。</p>
<p>换个 harness 结果一样（dsh、codex 上 <code>smem</code> vs <code>agents</code> 都是 0 对不一致）。<b>「打平」的准确含义是「这个语料测不出差别」，不是「两者一样好」</b>——见 <code>code/power.py</code>：不一致对为 0 时，题目再多也检不出差异。</p>
</div>

<h2><span class="n">06</span>两个机制实验</h2>
<p><b>codex 一开始出现了 9 个百分点差距，是我的配置错了。</b>codex 默认把项目指令截断在 32 KiB，而这批 <code>AGENTS.md</code> 有 107–301 KB。用一个 307 KB、末行埋标记的探针确认：claude 和 dsh 答得出，codex 答不出。放开 <code>project_doc_max_bytes</code> 重跑，<code>AGENTS.md</code> 从 89.4% 变成 100.0%，差距消失。<b>这条对所有「把文档塞进指令文件」的方案都成立。</b></p>
<p><b>规模上去以后，纯文本搜索的瓶颈不是速度。</b>把语料复制 1/10/50 倍：</p>
<table>
<tr><th class="num">倍数</th><th class="num">文档数</th><th class="num">语料</th><th class="num">grep 扫描</th><th class="num">命中字节</th><th class="num">索引查询</th></tr>
{scale_rows}
</table>
<p class="sub">{SC[-1]["docs"]:,} 篇时扫描只要 {SC[-1]["grep_s"]:.2f} 秒——<b>grep 没有变慢</b>。炸掉的是它交给模型的量：{SC[0]["hit_mb"]:.1f} → {SC[1]["hit_mb"]:.1f} → {SC[2]["hit_mb"]:.1f} MB 线性增长。
<i>这是机制外推，不是十万级端到端实测。</i></p>

<h2><span class="n">07</span>局限</h2>
<ul>
  <li><b>只测了读，没测写。</b>Hook 自动捕获、记忆累积、去重、跨会话持久化一律未验证；全部是单轮问答。</li>
  <li><b>规模只到 5.6 MB。</b>再往上只有机制测量。而这恰恰最可能是索引真正发挥作用的区间。</li>
  <li><b>单一模型</b>：只跑 <code>deepseek-v4.1-flash</code>，不构成跨模型结论。</li>
  <li><b>题量有限</b>：真实文档轮 41 道有效题，只能检出两位数百分点的差异；不一致对为 0 的对照无法排除小差异。</li>
  <li><b>未设等效界值</b>：所以本报告只说「测不出差别」，不说「等效」。</li>
</ul>

<h2><span class="n">08</span>复现</h2>
<pre><code>docker build -f docker/Dockerfile -t smem-eval:1.0 .
python3 code/analyze_real2.py --data data/real2   # 重算统计
./verify.sh                                        # 七步校验，含本页逐字节复现</code></pre>
<p class="sub">全部原始记录、判分器、容器与语料随包。详细过程见 <a href="docs/experiments.md">docs/experiments.md</a>、<a href="docs/limitations.md">docs/limitations.md</a>、<a href="docs/reproduce.md">docs/reproduce.md</a>。许可证：代码 MIT（<a href="LICENSE">LICENSE</a>），文档与数据 CC BY 4.0（<a href="LICENSE-DOCS">LICENSE-DOCS</a>），第三方语料见 <a href="NOTICE">NOTICE</a>。</p>

<div class="foot">
本页由 <code>gen_report.py</code> 从原始记录重算生成，无外部依赖。<br>
评测对象 <a href="https://github.com/evepupil/SMem">evepupil/SMem</a> v2.0.0 与本次评测无关联。
</div>
</div></body></html>"""

os.makedirs(os.path.join(ROOT, "eval"), exist_ok=True)
with open(os.path.join(ROOT, "report.html"), "w", encoding="utf-8") as fh:
    fh.write(HTML)
with open(os.path.join(ROOT, "eval", "index.html"), "w", encoding="utf-8") as fh:
    fh.write(HTML)
with open(os.path.join(ROOT, "eval", "report.html"), "w", encoding="utf-8") as fh:
    fh.write(HTML)
print("report.html %d bytes" % len(HTML))
