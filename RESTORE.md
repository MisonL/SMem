# smem-eval 必要增量备份

这个分支只保存 **fork PR 分支里没有的本地更新文件**，不重复保存已在 `MisonL/SMem` `eval/independent-benchmark` 分支 `eval/` 子树中的完整评测包。

- 来源：`/Users/mison/Documents/New project/smem-eval`，本地 `master` `f4254662811fe9d6da54bb6a59a862cefc09d2ce`
- 基线：`MisonL/SMem` 分支 `eval/independent-benchmark`，head `e309b20`
- 日期：2026-12-15

## 文件

- `repo-home-README.md` — `989db87eb627f7cda3752998d3629953ab4e98668c08ae061d5b518864009a71`（仓库首页 README，仅存档，恢复时不要覆盖 `eval/README.md`）
- `delta/gen_report.py` — `23867fe3a5074df0bd56f36b5ac2abed0c6f66fc853fbd70f3f6b02dc3fe0aac`
- `delta/bin/mem` — `68ed6709d492dec41e5009e961742d7769bee066e3558167e93522c67715f7db`
- `delta/data/MANIFEST.sha256` — `d5778f0bf71f8044445bbf173bd2f7ef3e438349010fb0659de89df156c2e6fd`
- `delta/data/PROVENANCE.md` — `3c458a1fd9450af33ee3b456f05bc67b1dfcc3cd8f808241d67eb1e747870481`

## 恢复

1. 克隆 fork，检出基线分支：
   `git clone https://github.com/MisonL/SMem.git`
   `cd SMem && git checkout eval/independent-benchmark`
2. 把本分支的 `delta/` 内容覆盖到 `eval/`：
   `cp -a delta/. eval/`
3. 在 `eval/` 下运行：
   `./verify.sh`
   应七步全部通过。

`delta/bin/mem` 对应 `eval/bin/mem`，其余同理。仓库首页 `README.md` 不覆盖包内 `eval/README.md`。
