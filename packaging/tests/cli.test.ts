import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { describe, it } from "node:test";
import { listApps } from "../lib/descriptor/index.ts";
import { REPO_ROOT } from "../lib/core/paths.ts";
import { errorExitCode } from "../lib/cli.ts";
import {
  ChecksumMismatchError,
  DescriptorError,
  GuardViolationError,
  NotReadyError,
  UpdaterResidualError,
  UpstreamConflictError,
  UpstreamUnavailableError,
} from "../lib/core/errors.ts";

const FONT_APP = "font-maple-mono-normal-nl-nf-mono";

// The workflows call fbr with exact flag shapes; these tests run the real
// entry point so a flag contract change cannot ship without CI noticing. The
// wrapper registers typia's transform before the CLI's module graph loads.
const FBR = path.join(REPO_ROOT, "packaging", "bin", "fbr.ts");

function fbr(args: string[]): { status: number | null; stdout: string; stderr: string } {
  const result = spawnSync(process.execPath, [FBR, ...args], {
    cwd: REPO_ROOT,
    encoding: "utf8",
  });
  return { status: result.status, stdout: result.stdout, stderr: result.stderr };
}

function vscodeCaskVersion(): string {
  const result = fbr(["cask", "--action", "read", "--app", "vscode"]);
  assert.equal(result.status, 0, result.stderr);
  const parsed = JSON.parse(result.stdout) as { version?: unknown };
  assert.equal(typeof parsed.version, "string");
  return parsed.version as string;
}

describe("fbr CLI contract", () => {
  it("lists apps as newline-separated ids and as a JSON array", () => {
    const expected = listApps();

    const plain = fbr(["list-apps"]);
    assert.equal(plain.status, 0);
    assert.deepEqual(plain.stdout.trim().split("\n"), expected);

    const json = fbr(["list-apps", "--json"]);
    assert.equal(json.status, 0);
    assert.deepEqual(JSON.parse(json.stdout), expected);
  });

  it("filters the app list by kind, so the build matrix never names a font", () => {
    const appimage = fbr(["list-apps", "--kind", "appimage", "--json"]);
    assert.equal(appimage.status, 0, appimage.stderr);
    const buildable = JSON.parse(appimage.stdout) as string[];
    assert.deepEqual(buildable, listApps("appimage"));
    assert.ok(!buildable.includes(FONT_APP));

    const fonts = fbr(["list-apps", "--kind", "font", "--json"]);
    assert.equal(fonts.status, 0, fonts.stderr);
    assert.deepEqual(JSON.parse(fonts.stdout), listApps("font"));
    assert.ok((JSON.parse(fonts.stdout) as string[]).includes(FONT_APP));

    const bad = fbr(["list-apps", "--kind", "deb"]);
    assert.equal(bad.status, 2);
    assert.match(bad.stderr, /--kind must be appimage or font/);
  });

  it("refuses the build-scoped commands for a font app", () => {
    const env = fbr(["descriptor-env", "--app", FONT_APP]);
    assert.equal(env.status, 1);
    assert.match(env.stderr, /is a font app: it has no AppImage build/);

    const resolved = fbr([
      "resolve", "--app", FONT_APP, "--arch", "amd64",
      "--requested-version", "8.0-beta.4", "--output-dir", os.tmpdir(),
      "--metadata", path.join(os.tmpdir(), "m.json"),
    ]);
    assert.equal(resolved.status, 2);
    assert.match(resolved.stderr, /--arch is unexpected for the arch-independent/);
  });

  it("pins a font cask with one checksum and rejects the per-arch flags", () => {
    const tap = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-font-tap-"));
    try {
      fs.mkdirSync(path.join(tap, "Casks"));
      const cask = path.join(tap, "Casks", `${FONT_APP}.rb`);
      fs.copyFileSync(path.join(REPO_ROOT, "Casks", `${FONT_APP}.rb`), cask);

      const pinned = fbr([
        "cask", "--action", "set-version", "--app", FONT_APP, "--tap", tap,
        "--version", "8.0", "--sha256", "d".repeat(64),
      ]);
      assert.equal(pinned.status, 0, pinned.stderr);
      const written = fs.readFileSync(cask, "utf8");
      assert.match(written, /^ {2}version "8\.0"$/m);
      assert.match(written, new RegExp(`^ {2}sha256 "d{64}"$`, "m"));

      const arch = fbr([
        "cask", "--action", "set-version", "--app", FONT_APP, "--tap", tap,
        "--version", "8.1", "--sha256-x86-64", "e".repeat(64),
      ]);
      assert.equal(arch.status, 2);
      assert.match(arch.stderr, /--sha256-x86-64 is unexpected for the arch-independent/);
    } finally {
      fs.rmSync(tap, { recursive: true, force: true });
    }
  });

  it("prints the descriptor JSON Schema for editors", () => {
    const result = fbr(["descriptor-schema"]);
    assert.equal(result.status, 0, result.stderr);
    const schema = JSON.parse(result.stdout) as {
      oneOf?: Array<{ properties?: Record<string, unknown> }>;
    };
    // One branch per kind: an editor completes an AppImage descriptor and a
    // font descriptor from the same generated schema.
    assert.equal(schema.oneOf?.length, 2);
    assert.ok(schema.oneOf.some((branch) => branch.properties?.["artifact"] !== undefined));
  });

  it("resolves an app name the way the build plan calls it", () => {
    const hyphenated = fbr(["resolve-app", "--name", "opencode-desktop"]);
    assert.equal(hyphenated.status, 0, hyphenated.stderr);
    assert.equal(hyphenated.stdout.trim(), "opencode-desktop");

    const plain = fbr(["resolve-app", "--name", "vscode"]);
    assert.equal(plain.status, 0, plain.stderr);
    assert.equal(plain.stdout.trim(), "vscode");

    const unknown = fbr(["resolve-app", "--name", "nope"]);
    assert.equal(unknown.status, 1);
    assert.match(unknown.stderr, /unknown app 'nope'/);

    const missingFlag = fbr(["resolve-app"]);
    assert.equal(missingFlag.status, 2);
    assert.match(missingFlag.stderr, /--name/);
  });

  it("accepts the gate flags exactly as the workflow passes them", () => {
    const version = vscodeCaskVersion();
    const base = [
      "gate",
      "--app",
      "vscode",
      "--requested-version",
      version,
      "--artifact-version",
      version,
      "--release-exists",
    ];

    const matching = fbr(base);
    assert.equal(matching.status, 0, matching.stderr);
    assert.match(matching.stdout, /^skipped=true$/m);
    assert.match(matching.stdout, /^not_ready=false$/m);
    assert.match(matching.stdout, /already at requested/);

    // A smoke run forces the same pinned version to build without publishing.
    const forced = fbr([...base, "--force"]);
    assert.equal(forced.status, 0, forced.stderr);
    assert.match(forced.stdout, /^action=build$/m);
    assert.match(forced.stdout, /Forced smoke build/);

    // The cask is behind, the release for the requested version exists: the
    // expensive build is unnecessary, only the pin is repaired.
    const repair = fbr([
      "gate",
      "--app",
      "vscode",
      "--requested-version",
      "9.9.9",
      "--artifact-version",
      "9.9.9",
      "--release-exists",
    ]);
    assert.equal(repair.status, 0, repair.stderr);
    assert.match(repair.stdout, /^repair_cask=true$/m);

    // No artifact for the requested version: a typed not-ready skip, whatever
    // the cask says.
    const notReady = fbr(["gate", "--app", "vscode", "--requested-version", "9.9.9"]);
    assert.equal(notReady.status, 0, notReady.stderr);
    assert.match(notReady.stdout, /^skipped=true$/m);
    assert.match(notReady.stdout, /^not_ready=true$/m);
    assert.match(notReady.stdout, /^reason=not-ready: no published artifact for 9\.9\.9$/m);
  });

  it("requires the requested version instead of guessing one", () => {
    const result = fbr(["gate", "--app", "vscode", "--artifact-version", "1.0.0"]);
    assert.equal(result.status, 2);
    assert.match(result.stderr, /--requested-version/);
  });

  it("rejects unknown flags and stray positionals", () => {
    const unknownFlag = fbr(["gate", "--app", "vscode", "--nope", "1"]);
    assert.equal(unknownFlag.status, 2);
    assert.match(unknownFlag.stderr, /Unknown option '--nope'/);

    const positional = fbr(["descriptor", "--app", "vscode", "extra"]);
    assert.equal(positional.status, 2);
    assert.match(positional.stderr, /positional/);
  });

  it("rejects a duplicated flag instead of letting the last value win", () => {
    const duplicated = fbr(["descriptor", "--app", "vscode", "--app", "opencode-desktop"]);
    assert.equal(duplicated.status, 2);
    assert.match(duplicated.stderr, /--app was given more than once/);
  });

  it("rejects malformed or duplicate --upstream specs", () => {
    const base = ["release-notes", "--app", "vscode", "--asset-dir", "unused"];

    const badSha = fbr([...base, "--upstream", "amd64=zzz=https://example.com/a.deb"]);
    assert.equal(badSha.status, 2);
    assert.match(badSha.stderr, /64 hex/);

    const insecure = fbr([
      ...base,
      "--upstream",
      `amd64=${"a".repeat(64)}=http://example.com/a.deb`,
    ]);
    assert.equal(insecure.status, 2);
    assert.match(insecure.stderr, /must be https/);

    const duplicate = fbr([
      ...base,
      "--upstream",
      `amd64=${"a".repeat(64)}=https://example.com/a.deb`,
      "--upstream",
      `amd64=${"b".repeat(64)}=https://example.com/b.deb`,
    ]);
    assert.equal(duplicate.status, 2);
    assert.match(duplicate.stderr, /more than once/);
  });

  it("selects orphaned release tags for the cleanup workflow", () => {
    // The workflow repeats --prefix once per current AppImage descriptor.
    const cleaned = fbr([
      "release-cleanup",
      "--prefix",
      "vscode-v",
      "--prefix",
      "opencode-desktop-v",
      "vscode-v1.0.0",
      "opencode-rune-v0.0.0-dev-524",
      "opencode-desktop-v2.4.3",
    ]);
    assert.equal(cleaned.status, 0, cleaned.stderr);
    assert.equal(cleaned.stdout, "opencode-rune-v0.0.0-dev-524\n");
    assert.match(cleaned.stderr, /1 release\(s\) outside 2 current tag prefix\(es\)/);

    const noPrefix = fbr(["release-cleanup", "opencode-rune-v0.0.0-dev-524"]);
    assert.equal(noPrefix.status, 1);
    assert.match(noPrefix.stderr, /at least one current tag prefix/);
  });

  it("sorts a release-tag version list the way the retention step calls it", () => {
    // The workflow runs exactly this shape: --sort then the stripped versions.
    const sorted = fbr([
      "version-compare",
      "--sort",
      "1.137.0",
      "1.0.109a",
      "1.0.109-1",
      "1.9.0",
    ]);
    assert.equal(sorted.status, 0, sorted.stderr);
    assert.deepEqual(sorted.stdout.trim().split("\n"), [
      "1.0.109-1",
      "1.0.109a",
      "1.9.0",
      "1.137.0",
    ]);

    const empty = fbr(["version-compare", "--sort"]);
    assert.equal(empty.status, 2);
    assert.match(empty.stderr, /needs at least one version/);
  });

  it("compares versions and validates app names", () => {
    const older = fbr(["version-compare", "1.0+", "1.0a"]);
    assert.equal(older.status, 0);
    assert.equal(older.stdout.trim(), "1");

    const unknownApp = fbr(["descriptor", "--app", "nope"]);
    assert.equal(unknownApp.status, 1);
    assert.match(unknownApp.stderr, /Unknown app/);
  });

  it("requires a requested version for resolve", () => {
    const missing = fbr([
      "resolve",
      "--app",
      "vscode",
      "--arch",
      "amd64",
      "--output-dir",
      "unused",
      "--metadata",
      "unused.json",
    ]);
    assert.equal(missing.status, 2);
    assert.match(missing.stderr, /--requested-version/);
  });

  it("classifies an invalid descriptor as a config failure", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-descriptor-"));
    try {
      const fragment = path.join(dir, "report-code.json");
      const result = fbr([
        "descriptor",
        "--app",
        "nope",
        "--failure-out",
        fragment,
      ]);
      assert.equal(result.status, 1, result.stderr);
      const parsed = JSON.parse(fs.readFileSync(fragment, "utf8")) as Record<string, unknown>;
      assert.equal(parsed["code"], "DESCRIPTOR_INVALID");
      assert.match(String(parsed["message"]), /Unknown app/);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("classifies a missing required update feed as a guard violation", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-feed-"));
    try {
      const fragment = path.join(dir, "report-code.json");
      const result = fbr([
        "neutralize",
        "--app",
        "wfhelper",
        "--appdir",
        dir,
        "--failure-out",
        fragment,
      ]);
      assert.equal(result.status, 4, result.stderr);
      const parsed = JSON.parse(fs.readFileSync(fragment, "utf8")) as Record<string, unknown>;
      assert.equal(parsed["code"], "GUARD_VIOLATION");
      assert.match(String(parsed["message"]), /expected upstream update feed is missing/);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("classifies a permanent failure and writes the fragment the workflow uploads", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-cli-"));
    try {
      // vscode's descriptor scans for its patched endpoint and fails when one
      // survives; node_modules is never patched, so a copy there survives.
      fs.mkdirSync(path.join(dir, "node_modules", "pkg"), { recursive: true });
      fs.writeFileSync(
        path.join(dir, "node_modules", "pkg", "index.js"),
        'const url = "update.code.visualstudio.com";\n',
      );
      const fragment = path.join(dir, "report-code.json");

      const classified = fbr([
        "neutralize",
        "--app",
        "vscode",
        "--appdir",
        dir,
        "--failure-out",
        fragment,
      ]);
      assert.equal(classified.status, 6, classified.stderr);
      const parsed = JSON.parse(fs.readFileSync(fragment, "utf8")) as Record<string, unknown>;
      assert.equal(parsed["code"], "UPDATER_RESIDUAL");
      assert.match(String(parsed["message"]), /neutralization incomplete/);
      assert.equal(String(parsed["message"]).includes("\n"), false);

      // An unclassified failure keeps exit 1 and writes nothing: UNCLASSIFIED
      // is the record job's verdict, not something a failure site may invent.
      const unclassified = fbr([
        "neutralize",
        "--app",
        "vscode",
        "--appdir",
        path.join(dir, "absent"),
        "--failure-out",
        path.join(dir, "never.json"),
      ]);
      assert.equal(unclassified.status, 1, unclassified.stderr);
      assert.equal(fs.existsSync(path.join(dir, "never.json")), false);

      // Nor may a usage error write one.
      const usage = fbr(["neutralize", "--app", "vscode"]);
      assert.equal(usage.status, 2);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});

// The entry at the AppDir root is the one Homebrew's app_image artifact
// installs into ~/.local/share/applications. With no descriptor renaming the
// launcher it carries the cask token, which is what every app in the tap does.
describe("render-desktop destination", () => {
  it("keeps the cask token when the descriptor sets no desktopId", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-desktop-"));
    try {
      const result = fbr(["render-desktop", "--app", "gitcomet", "--version", "1.2.3", "--appdir", dir]);
      assert.equal(result.status, 0, result.stderr);
      assert.equal(result.stdout.trim(), path.join(dir, "gitcomet.desktop"));
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});

describe("build workflow contract", () => {
  const workflow = fs.readFileSync(
    path.join(REPO_ROOT, ".github", "workflows", "build-appimage.yml"),
    "utf8",
  );
  const entry = fs.readFileSync(
    path.join(REPO_ROOT, ".github", "workflows", "build.yml"),
    "utf8",
  );
  const setup = fs.readFileSync(
    path.join(REPO_ROOT, ".github", "actions", "setup-packaging", "action.yml"),
    "utf8",
  );

  // A workflow step's body: from `- name:` to the next less-indented line.
  function stepBody(name: string): string {
    const lines = workflow.split("\n");
    const start = lines.findIndex((line) => line.includes(`- name: ${name}`));
    assert.ok(start >= 0, `build-appimage.yml has no "${name}" step`);
    const body: string[] = [];
    for (const [index, line] of lines.entries()) {
      if (index < start) continue;
      if (index > start && /^ {0,6}\S/.test(line)) break;
      body.push(line);
    }
    return body.join("\n");
  }

  it("builds the Go fbr binary once in the tap checkout", () => {
    assert.match(setup, /bash packaging\/scripts\/setup-fbr\.sh \./);
    assert.ok(setup.includes("FBR_REPO_ROOT=${PWD}"));
    assert.ok(setup.includes('echo "${PWD}/packaging/bin" >> "${GITHUB_PATH}"'));
    assert.ok(workflow.includes("uses: ./tap/.github/actions/setup-packaging"));
    assert.doesNotMatch(workflow, /bun /);
    assert.doesNotMatch(entry, /bun /);
  });

  it("keeps tap and source paths workspace-absolute in the resolve step", () => {
    // The resolve step runs from the workspace root while the tap and source
    // clones live in sibling directories; a relative tap/... would not resolve.
    const resolve = stepBody("Resolve the requested version and gate");
    assert.ok(resolve.includes('--tap "${GITHUB_WORKSPACE}/tap"'));
    assert.ok(resolve.includes('--source-dir "${GITHUB_WORKSPACE}/source"'));
    const relative = resolve
      .replaceAll("${GITHUB_WORKSPACE}/tap", "")
      .replaceAll("${GITHUB_WORKSPACE}/source", "")
      .split("\n")
      .filter((line) => /(^|[ \s"'(=])tap\//.test(line) || /\bgit -C tap\b/.test(line))
      .map((line) => line.trim());
    assert.deepEqual(relative, [], "relative tap paths: " + relative.join(" | "));
  });

  it("delegates detection and gating to fbr ci detect", () => {
    const resolve = stepBody("Resolve the requested version and gate");
    assert.ok(resolve.includes('args=(detect --app "${APP_ID}"'));
    assert.ok(resolve.includes('--requested-version "${REQUESTED_VERSION}"'));
    assert.ok(resolve.includes("args+=(--force-build)"));
    assert.ok(resolve.includes('fbr ci "${args[@]}" >> "${GITHUB_OUTPUT}"'));
    assert.ok(workflow.includes("NOT_READY: ${{ needs.detect.outputs.not_ready }}"));
    assert.ok(entry.includes("requested_version: ${{ inputs.requested_version }}"));
    assert.ok(entry.includes("force_build: ${{ inputs.force_build }}"));
  });

  it("runs the build shim through the Go binary from the tap checkout", () => {
    const build = stepBody("Build AppImage");
    assert.ok(build.includes("FBR_BIN: ${{ github.workspace }}/tap/packaging/bin/fbr"));
    assert.ok(build.includes("FBR_FAILURE_OUT: ${{ github.workspace }}/report-code.json"));
  });

  it("authenticates the build job's resolver", () => {
    // The build step resolves the payload again. Without a token the release
    // list shares the runner IP's rate limit and 403s (issue #168); the
    // pipeline drops it after resolve, so upstream code never inherits it.
    assert.ok(stepBody("Build AppImage").includes("GH_TOKEN: ${{ github.token }}"));
  });
});

describe("classified failure exit codes", () => {
  // The band the workflow reads: 2 for a usage error, 8 for a typed not-ready
  // verdict, 3-7 for a failure that classified itself and left a fragment, 1
  // for everything else (which the report job names UNCLASSIFIED).
  it("maps each failure class to its documented exit code", () => {
    assert.equal(errorExitCode(new UpstreamUnavailableError("busy")), 3);
    assert.equal(errorExitCode(new GuardViolationError("guard")), 4);
    assert.equal(errorExitCode(new ChecksumMismatchError("digest")), 5);
    assert.equal(errorExitCode(new UpdaterResidualError("residual")), 6);
    assert.equal(errorExitCode(new UpstreamConflictError("conflict")), 7);
    assert.equal(errorExitCode(new NotReadyError("missing")), 8);
    assert.equal(errorExitCode(new DescriptorError("bad descriptor")), 1);
    assert.equal(errorExitCode(new Error("unclassified")), 1);
  });
});
