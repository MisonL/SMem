#!/usr/bin/env python3
"""Fail when the numbers quoted in prose drift from the numbers in stats.json.

Every published figure is regenerated from raw records, but the prose that
quotes them (README, docs/experiments.md, docs/reproduce.md) is written by hand.
Nothing currently connects the two: changing a key, a grader rule, or a subset
definition moves stats.json and leaves the prose quietly wrong. That is worse
than a crash -- a stale number still looks authoritative.

This script pins the figures that carry the argument and checks each one is
still somewhere in the file that quotes it. It is deliberately a small, curated
list rather than a parser: a figure only needs pinning if it is load-bearing.

    python3 code/check_docs_numbers.py
"""

import json
import os
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
S = json.load(open(os.path.join(ROOT, "stats.json")))
R2 = json.load(open(os.path.join(ROOT, "data", "real2", "stats.json")))

# (file, what it is, the exact string that must appear)
CHECKS = []


def pin(path, label, text):
    CHECKS.append((path, label, text))


c = S["clean"]
pin("docs/experiments.md", "主表 claude_smem", "%.1f%%" % c["claude_smem"]["acc"])
pin("docs/experiments.md", "主表 claude_none", "%.1f%%" % c["claude_none"]["acc"])
pin("docs/experiments.md", "主表 dsh_smem", "%.1f%%" % c["dsh_smem"]["acc"])
pin("docs/experiments.md", "主表 dsh_none", "%.1f%%" % c["dsh_none"]["acc"])
pin("docs/experiments.md", "主表样本量", "n=%d" % c["claude_smem"]["n"])

pin("README.md", "主表 claude_smem", "%.1f%%" % c["claude_smem"]["acc"])
pin("README.md", "主表 claude_none", "%.1f%%" % c["claude_none"]["acc"])

m = R2["mean"]
pin("docs/experiments.md", "真实文档轮 smem", "%.1f%%" % m["claude_smem"])
pin("docs/experiments.md", "真实文档轮 agents", "%.1f%%" % m["claude_agents"])
pin("docs/experiments.md", "真实文档轮 none", "%.1f%%" % m["claude_none"])
pin("README.md", "真实文档轮 none", "%.1f%%" % m["claude_none"])
pin("README.md", "真实文档轮 smem", "%.1f%%" % m["claude_smem"])
pin("docs/limitations.md", "真实文档轮 smem", "%.1f%%" % m["claude_smem"])
pin("docs/reproduce.md", "真实文档轮 smem", "%.1f" % m["claude_smem"])
# 后加的轮次也要钉住，否则文档里的数字可以悄悄漂走。这些数出现在 README 和
# experiments 的对照表里，是最容易被引用、也最容易被改错的。
R2 = R2  # 144 篇 claude 六轮（四臂）
pin("docs/experiments.md", "144 篇 grep", "%.1f%%" % R2["mean"]["claude_grep"])
pin("README.md", "144 篇 grep", "%.1f%%" % R2["mean"]["claude_grep"])

for name, path in (("2 MB 大语料", "data/big/stats.json"),
                   ("2 MB 打散", "data/shuf/stats.json"),
                   ("144 篇 dsh+codex", "data/real_x/stats.json")):
    st = json.load(open(os.path.join(ROOT, path)))
    for arm, val in st["mean"].items():
        if arm.startswith("claude_") or arm.startswith("dsh_") or arm.startswith("codex_"):
            pin("docs/experiments.md", "%s %s" % (name, arm), "%.1f" % val)


# 有两类散文数字既不由 stats.json 推出，也没人盯着：总运行次数（来自 jsonl
# 行数）和清单条数（来自清单行数）。数据一变它们就静默过期，所以这里各算一遍
# 再钉住。运行次数的口径必须跟 gen_report.py 完全一致（排除 retry*）。
def _count_runs():
    import glob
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


# 仓库布局的入口文档在 eval/README.md，评测包里就是根目录 README.md。
entry = "eval/README.md" if os.path.exists(os.path.join(ROOT, "eval", "README.md")) else "README.md"
pin(entry, "总运行次数", "%s 次模型运行" % "{:,}".format(_count_runs()))

_mani = os.path.join(ROOT, "data", "MANIFEST.sha256")
if os.path.exists(_mani):
    _n = sum(1 for line in open(_mani, encoding="utf-8") if line.strip())
    pin("docs/reproduce.md", "清单条数", "期望 %d 项全部 OK" % _n)


def main():
    bad = []
    for path, label, text in CHECKS:
        full = os.path.join(ROOT, path)
        if not os.path.exists(full):
            bad.append((path, label, text, "文件不存在"))
            continue
        body = open(full, encoding="utf-8").read()
        if text not in body:
            bad.append((path, label, text, "文中没有这个数字"))
    print("核对 %d 处文档数字，%d 处不一致" % (len(CHECKS), len(bad)))
    for path, label, text, why in bad:
        print("  %-24s %-22s 期望出现 %r  (%s)" % (path, label, text, why))
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
