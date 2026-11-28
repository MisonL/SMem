#!/usr/bin/env node
/**
 * Cross-platform npm package builder & publisher for SMem (`smem-cli` + 6 platform binary packages).
 *
 * Usage:
 *   node scripts/build-npm.mjs --compile --dry-run            # Cross-compile all 6 Go binaries, stage dist/npm/, and verify `npm pack`
 *   node scripts/build-npm.mjs --compile --publish            # Cross-compile and publish all 7 packages to npm
 *   node scripts/build-npm.mjs --version 2.1.0 --stage-dir stage --publish   # Reuse CI release stage binaries and publish
 */

import fs from "node:fs";
import path from "node:path";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(__dirname, "..");

const TARGETS = [
  { goos: "windows", goarch: "amd64", npmOS: "win32",  npmCPU: "x64",   pkg: "@evepupil/smem-win32-x64",    bin: "smem.exe" },
  { goos: "windows", goarch: "arm64", npmOS: "win32",  npmCPU: "arm64", pkg: "@evepupil/smem-win32-arm64",  bin: "smem.exe" },
  { goos: "darwin",  goarch: "arm64", npmOS: "darwin", npmCPU: "arm64", pkg: "@evepupil/smem-darwin-arm64", bin: "smem" },
  { goos: "darwin",  goarch: "amd64", npmOS: "darwin", npmCPU: "x64",   pkg: "@evepupil/smem-darwin-x64",   bin: "smem" },
  { goos: "linux",   goarch: "amd64", npmOS: "linux",  npmCPU: "x64",   pkg: "@evepupil/smem-linux-x64",    bin: "smem" },
  { goos: "linux",   goarch: "arm64", npmOS: "linux",  npmCPU: "arm64", pkg: "@evepupil/smem-linux-arm64",  bin: "smem" }
];

const NPM_REGISTRY = "https://registry.npmjs.org/";

function parseArgs(argv) {
  const opts = {
    version: "",
    stageDir: path.join(REPO_ROOT, "stage"),
    outDir: path.join(REPO_ROOT, "dist", "npm"),
    compile: false,
    dryRun: false,
    publish: false,
    tag: "latest",
    otp: ""
  };

  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--compile") opts.compile = true;
    else if (a === "--dry-run") opts.dryRun = true;
    else if (a === "--publish") opts.publish = true;
    else if (a === "--version" && argv[i + 1]) opts.version = argv[++i];
    else if (a === "--stage-dir" && argv[i + 1]) opts.stageDir = path.resolve(REPO_ROOT, argv[++i]);
    else if (a === "--out-dir" && argv[i + 1]) opts.outDir = path.resolve(REPO_ROOT, argv[++i]);
    else if (a === "--tag" && argv[i + 1]) opts.tag = argv[++i];
    else if (a === "--otp" && argv[i + 1]) opts.otp = argv[++i];
    else throw new Error(`Unknown argument: ${a}`);
  }
  return opts;
}

function resolveVersion(explicitVersion) {
  const basePkg = JSON.parse(fs.readFileSync(path.join(REPO_ROOT, "npm", "smem-cli", "package.json"), "utf8"));
  const raw = (explicitVersion || basePkg.version || "").trim().replace(/^v/i, "");
  if (!raw) {
    throw new Error("Could not determine package version");
  }
  if (raw.includes("-") && !explicitVersion) {
    return raw;
  }
  return raw;
}

function crossCompileAll(version, stageDir) {
  const ldflags = `-s -w -X smem/internal/cli.Version=${version} -X smem/internal/mcp.ServerVersion=${version}`;
  for (const t of TARGETS) {
    const targetStage = path.join(stageDir, `smem_${version}_${t.goos}_${t.goarch}`);
    fs.mkdirSync(targetStage, { recursive: true });
    const outBin = path.join(targetStage, t.bin);
    console.log(`==> Cross-compiling ${t.goos}/${t.goarch} -> ${path.relative(REPO_ROOT, outBin)}`);
    execFileSync(
      "go",
      ["build", "-trimpath", `-ldflags=${ldflags}`, "-o", outBin, "./cmd/smem"],
      {
        cwd: REPO_ROOT,
        stdio: "inherit",
        env: {
          ...process.env,
          CGO_ENABLED: "0",
          GOOS: t.goos,
          GOARCH: t.goarch
        }
      }
    );
  }
}

function stageNpmPackages(version, stageDir, outDir) {
  fs.rmSync(outDir, { recursive: true, force: true });
  fs.mkdirSync(outDir, { recursive: true });

  const readmePath = path.join(REPO_ROOT, "README.md");
  const licensePath = path.join(REPO_ROOT, "LICENSE");

  // 1. Build 6 platform packages
  for (const t of TARGETS) {
    const srcBin = path.join(stageDir, `smem_${version}_${t.goos}_${t.goarch}`, t.bin);
    if (!fs.existsSync(srcBin)) {
      throw new Error(
        `Missing compiled binary: ${srcBin}\nPass --compile to cross-compile locally or run after Go build stage.`
      );
    }

    const pkgDir = path.join(outDir, t.pkg);
    const binDir = path.join(pkgDir, "bin");
    fs.mkdirSync(binDir, { recursive: true });

    const dstBin = path.join(binDir, t.bin);
    fs.copyFileSync(srcBin, dstBin);
    if (process.platform !== "win32" && t.npmOS !== "win32") {
      fs.chmodSync(dstBin, 0o755);
    }

    const platPkgJson = {
      name: t.pkg,
      version,
      description: `Native ${t.npmOS}-${t.npmCPU} binary for smem-cli (SMem universal AI agent memory layer)`,
      license: "MIT",
      repository: {
        type: "git",
        url: "git+https://github.com/evepupil/SMem.git"
      },
      homepage: "https://smem.chaosyn.com",
      os: [t.npmOS],
      cpu: [t.npmCPU],
      files: ["bin/", "LICENSE", "README.md"],
      preferUnplugged: true
    };

    fs.writeFileSync(path.join(pkgDir, "package.json"), JSON.stringify(platPkgJson, null, 2) + "\n");
    fs.copyFileSync(licensePath, path.join(pkgDir, "LICENSE"));
    fs.writeFileSync(
      path.join(pkgDir, "README.md"),
      `# ${t.pkg}\n\nPrebuilt \`${t.npmOS}-${t.npmCPU}\` native Go binary for [\`smem-cli\`](https://www.npmjs.com/package/smem-cli).\n\nRun across your whole machine with:\n\n\`\`\`bash\nnpx smem-cli\n\`\`\`\n`
    );
  }

  // 2. Build main `smem-cli` wrapper package
  const mainSrcDir = path.join(REPO_ROOT, "npm", "smem-cli");
  const mainOutDir = path.join(outDir, "smem-cli");
  fs.mkdirSync(path.join(mainOutDir, "bin"), { recursive: true });

  const mainPkg = JSON.parse(fs.readFileSync(path.join(mainSrcDir, "package.json"), "utf8"));
  mainPkg.version = version;
  mainPkg.optionalDependencies = {};
  for (const t of TARGETS) {
    mainPkg.optionalDependencies[t.pkg] = version;
  }
  // Keep deterministic alphabetical order for optionalDependencies
  mainPkg.optionalDependencies = Object.fromEntries(
    Object.entries(mainPkg.optionalDependencies).sort(([a], [b]) => a.localeCompare(b))
  );

  fs.writeFileSync(path.join(mainOutDir, "package.json"), JSON.stringify(mainPkg, null, 2) + "\n");
  const launcherDst = path.join(mainOutDir, "bin", "smem.js");
  fs.copyFileSync(path.join(mainSrcDir, "bin", "smem.js"), launcherDst);
  if (process.platform !== "win32") {
    fs.chmodSync(launcherDst, 0o755);
  }
  fs.copyFileSync(readmePath, path.join(mainOutDir, "README.md"));
  fs.copyFileSync(licensePath, path.join(mainOutDir, "LICENSE"));

  console.log(`==> Staged 7 npm packages (v${version}) in ${path.relative(REPO_ROOT, outDir)}`);
}

function spawnNpmSync(args, options) {
  if (process.platform === "win32") {
    return execFileSync("cmd.exe", ["/d", "/s", "/c", "npm", ...args], options);
  }
  return execFileSync("npm", args, options);
}

function runNpm(args, cwd) {
  spawnNpmSync(args, {
    cwd,
    stdio: "inherit"
  });
}

function ensureNpmAuthenticated() {
  try {
    const user = spawnNpmSync(["whoami", "--registry", NPM_REGISTRY], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"]
    }).trim();
    if (user) {
      console.log(`==> Authenticated with npm as: ${user}`);
      return;
    }
  } catch (_) {
    // Handled below with clear instructions
  }

  console.error("\n[发布中断] 当前本机尚未登录 npm 官方源（或登录凭证已过期）。");
  console.error("说明：未登录状态下向 npm 推送新包时，npm 官方接口会直接返回 404 Not Found。\n");
  console.error("请按以下两步操作（二进制包刚才已编译就绪，无需再加 --compile 重复编译）：");
  console.error("  1. npm login --registry https://registry.npmjs.org/");
  console.error("  2. node scripts/build-npm.mjs --publish\n");
  process.exit(1);
}

function isAlreadyPublished(pkgName, version) {
  try {
    const out = spawnNpmSync(["view", `${pkgName}@${version}`, "version", "--registry", NPM_REGISTRY], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"]
    }).trim();
    return out === version;
  } catch (_) {
    return false;
  }
}

function verifyOrPublish(version, outDir, opts) {
  if (opts.publish && !opts.dryRun) {
    ensureNpmAuthenticated();
  }

  const orderedDirs = [
    ...TARGETS.map(t => ({ name: t.pkg, dir: path.join(outDir, t.pkg) })),
    { name: "smem-cli", dir: path.join(outDir, "smem-cli") }
  ];

  const distTag = version.includes("-") ? "next" : opts.tag;
  const useProvenance = process.env.GITHUB_ACTIONS === "true" && Boolean(process.env.ACTIONS_ID_TOKEN_REQUEST_URL);

  for (const item of orderedDirs) {
    if (opts.dryRun && !opts.publish) {
      console.log(`==> Validating tarball: ${item.name}@${version}`);
      runNpm(["pack", "--dry-run"], item.dir);
      continue;
    }

    if (opts.publish) {
      if (!opts.dryRun && isAlreadyPublished(item.name, version)) {
        console.log(`==> Skipping ${item.name}@${version} (already published on npm)`);
        continue;
      }
      const pubArgs = ["publish", "--access", "public", "--tag", distTag, "--registry", NPM_REGISTRY];
      if (opts.otp) {
        pubArgs.push("--otp", opts.otp);
      }
      if (useProvenance) {
        pubArgs.push("--provenance");
      }
      if (opts.dryRun) {
        pubArgs.push("--dry-run");
      }
      console.log(`==> Publishing ${item.name}@${version} (${pubArgs.join(" ")})`);
      runNpm(pubArgs, item.dir);
    }
  }
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const version = resolveVersion(opts.version);

  if (opts.compile) {
    crossCompileAll(version, opts.stageDir);
  }

  stageNpmPackages(version, opts.stageDir, opts.outDir);

  if (opts.dryRun || opts.publish) {
    verifyOrPublish(version, opts.outDir, opts);
  }
}

main();
