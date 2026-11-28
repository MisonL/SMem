#!/usr/bin/env node
"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

const PLATFORM_PACKAGES = {
  "win32-x64":    { pkg: "@evepupil/smem-win32-x64",    bin: "smem.exe" },
  "win32-arm64":  { pkg: "@evepupil/smem-win32-arm64",  bin: "smem.exe" },
  "darwin-arm64": { pkg: "@evepupil/smem-darwin-arm64", bin: "smem" },
  "darwin-x64":   { pkg: "@evepupil/smem-darwin-x64",   bin: "smem" },
  "linux-x64":    { pkg: "@evepupil/smem-linux-x64",    bin: "smem" },
  "linux-arm64":  { pkg: "@evepupil/smem-linux-arm64",  bin: "smem" }
};

function resolveNativeBinary() {
  const key = `${process.platform}-${process.arch}`;
  const target = PLATFORM_PACKAGES[key];
  if (!target) {
    console.error(
      `[smem-cli] 当前系统架构暂未提供预编译包 (${key})；请使用 Go 1.25+ 执行: go install github.com/evepupil/SMem/cmd/smem@latest`
    );
    process.exit(1);
  }

  // 1. Standard npm / pnpm / yarn / bun optionalDependencies resolution
  try {
    const pkgJsonPath = require.resolve(`${target.pkg}/package.json`);
    const binPath = path.join(path.dirname(pkgJsonPath), "bin", target.bin);
    if (fs.existsSync(binPath)) {
      return binPath;
    }
  } catch (_) {
    // Fall through to sibling / persisted lookup
  }

  // 2. Sibling directory lookup (monorepo / dist/npm local testing / hoisted node_modules)
  const siblingCandidates = [
    path.resolve(__dirname, "..", "..", target.pkg, "bin", target.bin),
    path.resolve(__dirname, "..", "..", "..", target.pkg, "bin", target.bin),
    path.resolve(__dirname, "..", "node_modules", target.pkg, "bin", target.bin)
  ];
  for (const cand of siblingCandidates) {
    if (fs.existsSync(cand)) {
      return cand;
    }
  }

  // 3. Previously persisted binary in ~/.smem/bin (e.g. if installed with --no-optional)
  const smemHome = process.env.SMEM_HOME || path.join(os.homedir(), ".smem");
  const persisted = path.join(smemHome, "bin", target.bin);
  if (fs.existsSync(persisted)) {
    return persisted;
  }

  console.error(
    `[smem-cli] 未找到当前平台的原生二进制包 (${target.pkg})。\n` +
      `请确认安装时未开启 --no-optional，或重新执行: npx smem-cli@latest init`
  );
  process.exit(1);
}

function isOneShotLauncherInvocation() {
  const invokedAs = path.basename(process.argv[1] || "").toLowerCase();
  if (invokedAs.startsWith("smem-cli")) {
    return true;
  }
  const dir = __dirname.toLowerCase();
  if (dir.includes("_npx") || dir.includes("npm-cache") || dir.includes("dlx") || dir.includes("bunx")) {
    return true;
  }
  if (process.env.npm_command === "exec" || process.env.npm_lifecycle_event === "npx") {
    return true;
  }
  return false;
}

function main() {
  const binPath = resolveNativeBinary();
  let args = process.argv.slice(2);
  const env = { ...process.env };

  if (isOneShotLauncherInvocation()) {
    env.SMEM_NPX = "1";
    // Allow `npx smem-cli --dry-run` or `npx smem-cli -y` to map directly to `smem init ...`
    if (args.length > 0 && args[0].startsWith("-")) {
      const first = args[0];
      if (first !== "-h" && first !== "--help" && first !== "-v" && first !== "--version") {
        args = ["init", ...args];
      }
    }
  }

  // Ensure executable bit on Unix in case archive extraction stripped permissions
  if (process.platform !== "win32") {
    try {
      fs.chmodSync(binPath, 0o755);
    } catch (_) {
      // Ignore read-only store errors (e.g. Nix / immutable pnpm store)
    }
  }

  const result = spawnSync(binPath, args, {
    stdio: "inherit",
    env
  });

  if (result.error) {
    console.error(`[smem-cli] 启动原生进程失败: ${result.error.message}`);
    process.exit(1);
  }
  if (result.signal) {
    process.kill(process.pid, result.signal);
    return;
  }
  process.exit(result.status ?? 0);
}

main();
