#!/usr/bin/env bun
// Phase 1 parity harness: compares the frozen TypeScript CLI against the Go
// binary over the pure commands and fixture corpus. Builds the Go binary into
// a temporary directory, runs every case through both, and compares exit
// status, stdout, stderr, and written files. Known wording-only differences
// are listed explicitly; they must still match on exit status and stdout, and
// their stderr must still differ (the wording is the exception).

import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { runArtifactParity } from "./parity-artifact.ts";

const root = path.resolve(import.meta.dir, "../..");
const oldArgs = [path.join(root, "packaging/bin/fbr.ts")];

type RunResult = { status: number | null; stdout: string; stderr: string };

function run(command: string, args: string[], cwd: string): RunResult {
  const result = spawnSync(command, args, { cwd, encoding: "utf8" });
  if (result.error) throw result.error;
  return {
    status: result.status,
    stdout: result.stdout ?? "",
    stderr: result.stderr ?? "",
  };
}

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-parity-"));
const newBin = path.join(tmp, "fbr");
const build = spawnSync("go", ["build", "-o", newBin, "./cmd/fbr"], {
  cwd: path.join(root, "packaging"),
  encoding: "utf8",
});
if (build.error || build.status !== 0) {
  const detail = build.error ? build.error.message : (build.stderr ?? "go build failed");
  process.stderr.write(detail + "\n");
  process.exit(1);
}

let total = 0;
let acceptedWording = 0;
const failures: string[] = [];

function normalize(text: string): string {
  return text.replace(/"finished_at": "[^"]+"/g, '"finished_at": "<ts>"');
}

function reportFailure(label: string, oldResult: RunResult, newResult: RunResult): void {
  const lines = [label];
  if (oldResult.status !== newResult.status) {
    lines.push("  status old=" + String(oldResult.status) + " new=" + String(newResult.status));
  }
  if (normalize(oldResult.stdout) !== normalize(newResult.stdout)) {
    lines.push("  stdout old=" + JSON.stringify(oldResult.stdout) + " new=" + JSON.stringify(newResult.stdout));
  }
  if (normalize(oldResult.stderr) !== normalize(newResult.stderr)) {
    lines.push("  stderr old=" + JSON.stringify(oldResult.stderr) + " new=" + JSON.stringify(newResult.stderr));
  }
  failures.push(lines.join("\n"));
}

function check(name: string, args: string[], options: { knownWording?: boolean } = {}): void {
  total++;
  const oldResult = run("bun", [...oldArgs, ...args], root);
  const newResult = run(newBin, args, root);
  if (options.knownWording === true) {
    const statusMatches = oldResult.status === newResult.status;
    const stdoutMatches = normalize(oldResult.stdout) === normalize(newResult.stdout);
    const wordingDiffers = oldResult.stderr !== newResult.stderr;
    if (!statusMatches || !stdoutMatches || !wordingDiffers) {
      failures.push(
        "known wording case " + name + " " + JSON.stringify(args) +
        " no longer fits its exception (statusMatches=" + String(statusMatches) +
        " stdoutMatches=" + String(stdoutMatches) +
        " wordingDiffers=" + String(wordingDiffers) + ")",
      );
      return;
    }
    acceptedWording++;
    return;
  }
  if (
    oldResult.status !== newResult.status ||
    normalize(oldResult.stdout) !== normalize(newResult.stdout) ||
    normalize(oldResult.stderr) !== normalize(newResult.stderr)
  ) {
    reportFailure("MISMATCH " + name + " " + JSON.stringify(args), oldResult, newResult);
  }
}

const metadataFile = path.join(tmp, "metadata.json");
fs.writeFileSync(metadataFile, JSON.stringify({
  package: "code",
  version: "1.137.0",
  architecture: "amd64",
  repositoryPath: "pool/main/c/code/code_1.137.0_amd64.deb",
  sha256: "a".repeat(64),
  size: 1234,
  repository: "https://packages.microsoft.com/repos/code",
  path: null,
}));

// list-apps
for (const args of [
  ["list-apps"],
  ["list-apps", "--json"],
  ["list-apps", "--kind", "appimage"],
  ["list-apps", "--kind", "font"],
  ["list-apps", "--kind", "bogus"],
]) {
  check("list-apps", args);
}
check("list-apps", ["list-apps", "--bogus"], { knownWording: true });

// resolve-app
for (const args of [
  ["resolve-app", "--name", "zed"],
  ["resolve-app", "--name", "font-maple-mono-normal-nl-nf-mono"],
  ["resolve-app", "--name", "nope"],
  ["resolve-app"],
]) {
  check("resolve-app", args);
}

// descriptor
for (const args of [
  ["descriptor", "--app", "zed"],
  ["descriptor", "--app", "firefox"],
  ["descriptor", "--app", "font-maple-mono-normal-nl-nf-mono"],
  ["descriptor", "--app", "nope"],
  ["descriptor", "--app", "zed", "--field", "id"],
  ["descriptor", "--app", "zed", "--field", "icon.source"],
  ["descriptor", "--app", "zed", "--field", "artifact"],
  ["descriptor", "--app", "zed", "--field", "binaryTargets"],
  ["descriptor", "--app", "zed", "--field", "nope"],
  ["descriptor", "--app", "zed", "--field", "binaryTargets.0"],
  ["descriptor", "--app", "zed", "--field", "quickSharun.env"],
]) {
  check("descriptor", args);
}

// descriptor --failure-out
{
  const oldFrag = path.join(tmp, "old-frag.json");
  const newFrag = path.join(tmp, "new-frag.json");
  const oldResult = run("bun", [...oldArgs, "descriptor", "--app", "no-such-app", "--failure-out", oldFrag], root);
  const newResult = run(newBin, ["descriptor", "--app", "no-such-app", "--failure-out", newFrag], root);
  total++;
  const oldText = fs.readFileSync(oldFrag, "utf8");
  const newText = fs.readFileSync(newFrag, "utf8");
  if (oldResult.status !== newResult.status || oldResult.stderr !== newResult.stderr || oldText !== newText) {
    failures.push(
      "MISMATCH failure-out\n  old=" + JSON.stringify({ ...oldResult, fragment: oldText }) +
      "\n  new=" + JSON.stringify({ ...newResult, fragment: newText }),
    );
  }
}

// descriptor-schema
check("descriptor-schema", ["descriptor-schema"]);

// descriptor-env
for (const args of [
  ["descriptor-env", "--app", "zed"],
  ["descriptor-env", "--app", "zed", "--format", "output"],
  ["descriptor-env", "--app", "font-maple-mono-normal-nl-nf-mono"],
  ["descriptor-env", "--app", "zed", "--format", "bad"],
]) {
  check("descriptor-env", args);
}

// metadata
for (const args of [
  ["metadata", "--file", metadataFile, "--field", "version"],
  ["metadata", "--file", metadataFile, "--field", "url"],
  ["metadata", "--file", metadataFile, "--field", "path"],
  ["metadata", "--file", metadataFile, "--field", "sha256"],
  ["metadata", "--file", metadataFile, "--field", "size"],
  ["metadata", "--file", metadataFile, "--field", "architecture"],
  ["metadata", "--file", metadataFile, "--field", "nope"],
]) {
  check("metadata", args);
}
check(
  "metadata",
  ["metadata", "--file", path.join(tmp, "absent.json"), "--field", "version"],
  { knownWording: true },
);

// gate
for (const args of [
  ["gate", "--app", "zed", "--requested-version", "1.33.1"],
  ["gate", "--app", "zed", "--requested-version", "1.33.1", "--artifact-version", "1.33.1", "--release-exists"],
  ["gate", "--app", "zed", "--requested-version", "1.33.1", "--artifact-version", "1.33.1"],
  ["gate", "--app", "opencode-desktop", "--requested-version", "2.4.3", "--artifact-version", "2.4.3", "--release-exists"],
  ["gate", "--app", "zed", "--requested-version", "1.33.1", "--artifact-version", "1.33.0"],
  ["gate", "--app", "zed", "--requested-version", "1.33.1", "--artifact-version", "1.33.1", "--force"],
  ["gate", "--app", "font-maple-mono-normal-nl-nf-mono", "--requested-version", "8.0"],
  ["gate", "--app", "nope", "--requested-version", "1"],
]) {
  check("gate", args);
}

// report
function failedReportArgs(output: string): string[] {
  return [
    "report",
    "--app", "zed",
    "--phase", "failed",
    "--stage", "build",
    "--code", "BUILD_FAILED",
    "--message", "build failed",
    "--run-id", "42",
    "--run-attempt", "2",
    "--event-id", "3f2504e0-4f89-41d3-9a0c-0305e82c3301",
    "--request-id", "req-123",
    "--resolved-version", "1.33.0",
    "--cask-version", "1.32.0",
    "--evidence", "reason=test",
    "--output", output,
  ];
}

function skippedReportArgs(output: string): string[] {
  return [
    "report",
    "--app", "vscode",
    "--phase", "skipped",
    "--stage", "detect",
    "--reason", "not-ready",
    "--message", "not-ready",
    "--run-id", "1",
    "--run-attempt", "1",
    "--event-id", "3f2504e0-4f89-41d3-9a0c-0305e82c3301",
    "--output", output,
  ];
}

check("report", failedReportArgs(path.join(tmp, "r1.json")));
check("report", skippedReportArgs(path.join(tmp, "r2.json")));
for (const args of [
  ["report", "--app", "vscode", "--phase", "failed", "--stage", "detect", "--message", "boom", "--run-id", "1", "--run-attempt", "1", "--output", path.join(tmp, "r3.json")],
  ["report", "--app", "vscode", "--phase", "failed", "--stage", "detect", "--code", "FLAKE", "--message", "boom", "--run-id", "1", "--run-attempt", "1", "--output", path.join(tmp, "r4.json")],
  ["report", "--app", "vscode", "--phase", "succeeded", "--stage", "detect", "--code", "BUILD_FAILED", "--message", "boom", "--run-id", "1", "--run-attempt", "1", "--output", path.join(tmp, "r5.json")],
  ["report", "--app", "vscode", "--phase", "skipped", "--stage", "detect", "--message", "boom", "--run-id", "latest", "--run-attempt", "1", "--output", path.join(tmp, "r6.json")],
  ["report", "--app", "vscode", "--phase", "skipped", "--stage", "detect", "--message", "boom", "--run-id", "1", "--run-attempt", "0", "--output", path.join(tmp, "r7.json")],
  ["report", "--app", "vscode", "--phase", "skipped", "--stage", "detect", "--message", "boom", "--run-id", "1", "--run-attempt", "1", "--evidence", "attempts=1", "--evidence", "attempts=2", "--output", path.join(tmp, "r8.json")],
  ["report", "--app", "vscode", "--phase", "skipped", "--stage", "detect", "--message", "boom", "--run-id", "1", "--run-attempt", "1", "--request-id", "req id", "--output", path.join(tmp, "r9.json")],
  ["report", "--app", "vscode", "--phase", "skipped", "--stage", "detect", "--message", "boom", "--run-id", "1", "--run-attempt", "1", "--output", path.join(tmp, "r10.json"), "--public-output", path.join(tmp, "r10.json")],
  ["report", "--app", "VSCode", "--phase", "skipped", "--stage", "detect", "--message", "x", "--run-id", "1", "--run-attempt", "1", "--output", path.join(tmp, "r11.json")],
]) {
  check("report", args);
}

for (const pair of [
  { name: "failed", makeArgs: failedReportArgs },
  { name: "skipped", makeArgs: skippedReportArgs },
]) {
  const oldFile = path.join(tmp, "old-" + pair.name + ".json");
  const newFile = path.join(tmp, "new-" + pair.name + ".json");
  run("bun", [...oldArgs, ...pair.makeArgs(oldFile)], root);
  run(newBin, pair.makeArgs(newFile), root);
  total++;
  const oldText = normalize(fs.readFileSync(oldFile, "utf8"));
  const newText = normalize(fs.readFileSync(newFile, "utf8"));
  if (oldText !== newText) {
    failures.push("MISMATCH report file " + pair.name + "\n  old=" + oldText + "\n  new=" + newText);
  }
}

// retry-plan
const retryDir = path.join(tmp, "reports");
const recordDir = path.join(retryDir, "run-report-vscode");
fs.mkdirSync(recordDir, { recursive: true });
fs.writeFileSync(
  path.join(recordDir, "run-report-public.json"),
  JSON.stringify({
    event_id: "3f2504e0-4f89-41d3-9a0c-0305e82c3301",
    request_id: null,
    app: "vscode",
    phase: "failed",
    run_id: 42,
    run_attempt: 1,
    stage: "detect",
    message: "boom",
    resolved_version: "1.0.0",
    cask_version: "1.0.0",
    finished_at: "2026-10-07T00:00:00.000Z",
    code: "UPSTREAM_UNAVAILABLE",
    class: "transient",
    retryable: true,
    retry_after_seconds: 60,
  }),
);
for (const args of [
  ["retry-plan", "--reports-dir", retryDir, "--attempt", "1", "--conclusion", "failure"],
  ["retry-plan", "--reports-dir", retryDir, "--attempt", "1", "--conclusion", "timed_out"],
  ["retry-plan", "--reports-dir", retryDir, "--attempt", "2", "--conclusion", "failure"],
  ["retry-plan", "--reports-dir", retryDir, "--attempt", "1", "--conclusion", "cancelled"],
  ["retry-plan", "--reports-dir", retryDir, "--attempt", "0", "--conclusion", "failure"],
  ["retry-plan", "--reports-dir", path.join(tmp, "empty-reports"), "--attempt", "1", "--conclusion", "failure"],
]) {
  check("retry-plan", args);
}

// release-prune / release-cleanup
for (const args of [
  ["release-prune", "--prefix", "vscode-v", "--keep", "2", "vscode-v1.9.0", "vscode-v1.137.0", "vscode-v1.10.0"],
  ["release-prune", "--prefix", "vscode-v", "--keep", "0", "vscode-v1.0.0"],
  ["release-prune", "--prefix", "vscode-v", "--keep", "1", "vscode-v"],
  ["release-cleanup", "--prefix", "vscode-v", "--prefix", "opencode-desktop-v", "vscode-v1.0.0", "other-v9.9.9"],
  ["release-cleanup", "--prefix", "vscode-v", "vscode-v1.0.0"],
  ["release-cleanup", "vscode-v1.0.0"],
]) {
  check("release", args);
}
check(
  "release",
  ["release-prune", "--prefix", "vscode-v", "--keep", "-1", "vscode-v1.0.0"],
  { knownWording: true },
);

// release-notes
const assets = path.join(tmp, "assets");
fs.mkdirSync(assets, { recursive: true });
fs.writeFileSync(path.join(assets, "zed-1.33.0-x86_64.AppImage"), "amd64-bytes");
for (const args of [
  ["release-notes", "--app", "zed", "--asset-dir", assets],
  ["release-notes", "--app", "zed", "--asset-dir", assets, "--upstream", "amd64=" + "a".repeat(64) + "=https://example.test/amd64"],
  ["release-notes", "--app", "zed", "--asset-dir", assets, "--upstream", "amd64=" + "A".repeat(64) + "=https://example.test/amd64", "--upstream", "arm64=" + "b".repeat(64) + "=https://example.test/arm64"],
  ["release-notes", "--app", "zed", "--asset-dir", assets, "--upstream", "arm64=short=https://x.test"],
  ["release-notes", "--app", "zed", "--asset-dir", assets, "--upstream", "arm64=" + "a".repeat(64) + "=http://x.test"],
  ["release-notes", "--app", "zed", "--asset-dir", assets, "--upstream", "amd64=" + "a".repeat(64) + "=https://x.test", "--upstream", "amd64=" + "b".repeat(64) + "=https://y.test"],
  ["release-notes", "--app", "font-maple-mono-normal-nl-nf-mono", "--asset-dir", assets],
]) {
  check("release-notes", args);
}

// cask
for (const args of [
  ["cask", "--app", "zed"],
  ["cask", "--app", "font-maple-mono-normal-nl-nf-mono"],
  ["cask", "--action", "check", "--app", "zed"],
  ["cask", "--action", "check"],
  ["cask", "--action", "bogus", "--app", "zed"],
  ["cask"],
]) {
  check("cask", args);
}

// cask set-version on temp tap copies
{
  const tapOld = path.join(tmp, "tap-old");
  const tapNew = path.join(tmp, "tap-new");
  for (const tap of [tapOld, tapNew]) {
    fs.mkdirSync(path.join(tap, "Casks"), { recursive: true });
    fs.copyFileSync(path.join(root, "Casks/zed.rb"), path.join(tap, "Casks/zed.rb"));
  }
  const oldResult = run("bun", [
    ...oldArgs,
    "cask", "--action", "set-version", "--tap", tapOld, "--app", "zed",
    "--version", "1.33.1", "--sha256-x86-64", "a".repeat(64),
  ], root);
  const newResult = run(newBin, [
    "cask", "--action", "set-version", "--tap", tapNew, "--app", "zed",
    "--version", "1.33.1", "--sha256-x86-64", "a".repeat(64),
  ], root);
  total++;
  const oldOut = oldResult.stdout.replace(tapOld, "<tap>");
  const newOut = newResult.stdout.replace(tapNew, "<tap>");
  const oldFile = fs.readFileSync(path.join(tapOld, "Casks/zed.rb"), "utf8");
  const newFile = fs.readFileSync(path.join(tapNew, "Casks/zed.rb"), "utf8");
  if (
    oldResult.status !== newResult.status ||
    oldOut !== newOut ||
    oldResult.stderr !== newResult.stderr ||
    oldFile !== newFile
  ) {
    failures.push(
      "MISMATCH cask set-version\n  old=" + JSON.stringify({ ...oldResult, stdout: oldOut, file: oldFile }) +
      "\n  new=" + JSON.stringify({ ...newResult, stdout: newOut, file: newFile }),
    );
  }
}

// arch / version-compare
for (const args of [
  ["arch", "--arch", "amd64"],
  ["arch", "--arch", "x86_64"],
  ["arch", "--arch", "arm64"],
  ["arch", "--arch", "aarch64"],
  ["arch", "--arch", "riscv64"],
  ["version-compare", "1.0.0", "1.0.1"],
  ["version-compare", "1.0.0", "1.0.0"],
  ["version-compare", "1.0.1", "1.0.0"],
  ["version-compare", "--sort", "1.0.109a", "1.0.109-1", "1.0.109", "1.0.10"],
  ["version-compare", "--sort"],
  ["version-compare", "1.0.0"],
  ["version-compare", "v1.0.0", "1.0.0"],
]) {
  check("misc", args);
}


runArtifactParity({
  root,
  tmp,
  oldArgs,
  newBin,
  run,
  check,
  addTotal: () => {
    total++;
  },
  failMessage: (message) => {
    failures.push(message);
  },
});

fs.rmSync(tmp, { recursive: true, force: true });
if (failures.length > 0) {
  for (const failure of failures) {
    console.log(failure);
  }
  console.log(String(failures.length) + " of " + String(total) + " parity cases failed");
  process.exit(1);
}
console.log("ALL " + String(total) + " PARITY CASES MATCH (" + String(acceptedWording) + " known wording-only differences)");
