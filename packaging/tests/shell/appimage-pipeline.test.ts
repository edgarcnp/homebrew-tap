// The sharun sidecar reconciliation stage. quick-sharun hardlinks sharun over
// every nested executable under bin/ whose basename also lands in shared/bin,
// and over lib/ executables deployed via ADD_DIR (e.g. webkit2gtk helpers).
// Only a wrapper directly under bin/ resolves shared/bin at runtime without
// the environment, so the stage re-points the rest at the bin/ wrapper.
// These tests drive the real shell stage against a synthetic AppDir: `-ef`
// only looks at the inode, so hardlinks are enough and no ELF is needed.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { after, afterEach, beforeEach, describe, it } from "node:test";
import { REPO_ROOT } from "../../lib/core/paths.ts";

const PIPELINE_LIB = path.join(REPO_ROOT, "packaging", "lib", "shell", "appimage-pipeline.sh");
const BUILD_SCRIPT = path.join(REPO_ROOT, "packaging", "lib", "shell", "build-appimage.sh");
const SHELL_COMMON = path.join(REPO_ROOT, "packaging", "lib", "shell", "shell-common.sh");
const STAGE = "pipeline_reconcile_sharun_sidecars";

// Every shell stage reads the descriptor through jq (which the pipeline
// requires anyway) but needs no build, so skip the tests when jq is missing.
const HAS_JQ = spawnSync("jq", ["--version"], { encoding: "utf8" }).status === 0;

let appDir: string;
let workDir: string;

function pathIn(relative: string): string {
  return path.join(appDir, relative);
}

function makeSharun(): void {
  fs.writeFileSync(pathIn("sharun"), "#!/bin/sh\nexit 0\n");
  fs.chmodSync(pathIn("sharun"), 0o755);
}

// What quick-sharun does to a wrapped binary: replace it with a sharun hardlink.
function wrap(relative: string): void {
  fs.mkdirSync(path.dirname(pathIn(relative)), { recursive: true });
  fs.linkSync(pathIn("sharun"), pathIn(relative));
}

function writeExecutable(relative: string): void {
  fs.mkdirSync(path.dirname(pathIn(relative)), { recursive: true });
  fs.writeFileSync(pathIn(relative), "#!/bin/sh\nexit 0\n");
  fs.chmodSync(pathIn(relative), 0o755);
}

function reconcile(): { status: number | null; stderr: string } {
  const result = spawnSync(
    "bash",
    ["-c", `set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; ${STAGE}`],
    { encoding: "utf8", env: { ...process.env, PIPELINE_LIB, APP_DIR: appDir } },
  );
  return { status: result.status, stderr: result.stderr };
}

beforeEach(() => {
  appDir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-sharun-"));
  workDir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-work-"));
});

afterEach(() => {
  fs.rmSync(appDir, { recursive: true, force: true });
  fs.rmSync(workDir, { recursive: true, force: true });
});

describe(STAGE, () => {
  it("re-points an Electron sidecar at the sibling bin/ wrapper", () => {
    makeSharun();
    wrap("bin/opencode-cli");
    wrap("bin/resources/opencode-cli");
    writeExecutable("shared/bin/opencode-cli");

    assert.equal(reconcile().status, 0);

    const sidecar = pathIn("bin/resources/opencode-cli");
    assert.equal(fs.lstatSync(sidecar).isSymbolicLink(), true);
    assert.equal(fs.readlinkSync(sidecar), "../opencode-cli");
    assert.equal(fs.realpathSync(sidecar), fs.realpathSync(pathIn("bin/opencode-cli")));

    // a resumed or re-run stage must stay clean
    assert.equal(reconcile().status, 0);
    assert.equal(fs.readlinkSync(sidecar), "../opencode-cli");
  });

  it("scales the relative target with the nesting depth", () => {
    makeSharun();
    wrap("bin/nested");
    wrap("bin/resources/app/nested");
    writeExecutable("shared/bin/nested");

    assert.equal(reconcile().status, 0);
    const sidecar = pathIn("bin/resources/app/nested");
    assert.equal(fs.readlinkSync(sidecar), "../../nested");
    assert.equal(fs.realpathSync(sidecar), fs.realpathSync(pathIn("bin/nested")));
  });

  it("re-points a lib/ helper at the bin/ wrapper (webkit2gtk)", () => {
    makeSharun();
    wrap("bin/WebKitWebProcess");
    wrap("lib/webkit2gtk-4.1/WebKitWebProcess");
    writeExecutable("shared/bin/WebKitWebProcess");

    assert.equal(reconcile().status, 0);

    const sidecar = pathIn("lib/webkit2gtk-4.1/WebKitWebProcess");
    assert.equal(fs.lstatSync(sidecar).isSymbolicLink(), true);
    assert.equal(fs.readlinkSync(sidecar), "../../bin/WebKitWebProcess");
    assert.equal(fs.realpathSync(sidecar), fs.realpathSync(pathIn("bin/WebKitWebProcess")));

    // a resumed or re-run stage must stay clean
    assert.equal(reconcile().status, 0);
    assert.equal(fs.readlinkSync(sidecar), "../../bin/WebKitWebProcess");
  });

  it("scales the lib/ relative target with the nesting depth", () => {
    makeSharun();
    wrap("bin/helper");
    wrap("lib/a/b/helper");
    writeExecutable("shared/bin/helper");

    assert.equal(reconcile().status, 0);
    const sidecar = pathIn("lib/a/b/helper");
    assert.equal(fs.readlinkSync(sidecar), "../../../bin/helper");
    assert.equal(fs.realpathSync(sidecar), fs.realpathSync(pathIn("bin/helper")));
  });

  it("leaves a real (non-sharun) nested binary untouched", () => {
    makeSharun();
    wrap("bin/command-code");
    writeExecutable("bin/resources/command-code");
    writeExecutable("shared/bin/command-code");

    assert.equal(reconcile().status, 0);
    assert.equal(fs.lstatSync(pathIn("bin/resources/command-code")).isSymbolicLink(), false);
  });

  it("fails the build when a nested wrapper cannot be mapped", () => {
    makeSharun();
    wrap("bin/resources/orphan");
    writeExecutable("shared/bin/orphan");

    const { status, stderr } = reconcile();
    assert.equal(status, 1);
    assert.match(stderr, /Nested sharun wrapper bin\/resources\/orphan has no bin\/orphan wrapper/);
  });

  it("fails on a sharun hardlink outside the legal slots", () => {
    makeSharun();
    wrap("bin/command-code");
    // an unmappable lib/ wrapper: no bin/ wrapper exists for it
    wrap("lib/gstreamer-1.0/gst-plugin-scanner");
    writeExecutable("shared/bin/gst-plugin-scanner");

    const { status, stderr } = reconcile();
    assert.equal(status, 1);
    assert.match(
      stderr,
      /sharun hardlink outside the legal slots \(lib\/gstreamer-1\.0\/gst-plugin-scanner\)/,
    );
  });

  it("no-ops when the app was not built with sharun", () => {
    writeExecutable("bin/resources/opencode-cli");

    assert.equal(reconcile().status, 0);
    assert.equal(fs.lstatSync(pathIn("bin/resources/opencode-cli")).isSymbolicLink(), false);
  });
});

// Host helpers: files the app runs outside the mount (e.g. a Tauri payload
// staging bin/resources/<sidecar> to userData). The pipeline stashes the
// pristine payload files before quick-sharun wraps everything, then restores
// them and drops quick-sharun's auto-created wrappers. These tests drive both
// stages against a synthetic AppDir plus a scratch WORK_DIR.

function writeHelperFile(relative: string, content: string): void {
  fs.mkdirSync(path.dirname(pathIn(relative)), { recursive: true });
  fs.writeFileSync(pathIn(relative), content);
  fs.chmodSync(pathIn(relative), 0o755);
}

function sameInode(a: string, b: string): boolean {
  const statA = fs.statSync(a);
  const statB = fs.statSync(b);
  return statA.ino === statB.ino && statA.dev === statB.dev;
}

function runHelperStage(
  stage: string,
  appJson: Record<string, unknown>,
): { status: number | null; stderr: string } {
  const result = spawnSync(
    "bash",
    ["-c", `set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; ${stage}`],
    {
      encoding: "utf8",
      env: {
        ...process.env,
        PIPELINE_LIB,
        APP_DIR: appDir,
        WORK_DIR: workDir,
        APP_JSON: JSON.stringify(appJson),
      },
    },
  );
  return { status: result.status, stderr: result.stderr ?? "" };
}

const HELPER_JSON = { hostHelpers: ["bin/resources/opencode-cli"] };

// What quick-sharun does to the helper: hardlink sharun over the nested file
// (_handle_nested_bins) and deploy a top-level wrapper plus the shared copy
// (the Electron resources scan).
function simulateQuickSharun(): void {
  fs.rmSync(pathIn("bin/resources/opencode-cli"));
  fs.linkSync(pathIn("sharun"), pathIn("bin/resources/opencode-cli"));
  fs.linkSync(pathIn("sharun"), pathIn("bin/opencode-cli"));
  writeHelperFile("shared/bin/opencode-cli", "patched-real");
}

describe("pipeline_stash_host_helpers", () => {
  it("stashes pristine helpers and records auto-created tops", { skip: !HAS_JQ }, () => {
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");

    assert.equal(runHelperStage("pipeline_stash_host_helpers", HELPER_JSON).status, 0);

    const stashed = path.join(workDir, "host-helpers", "bin", "resources", "opencode-cli");
    assert.equal(fs.readFileSync(stashed, "utf8"), "pristine-cli");
    assert.equal(
      fs.readFileSync(path.join(workDir, "host-helpers", ".auto-tops"), "utf8"),
      "opencode-cli\n",
    );
  });

  it("does not mark a pre-existing top-level file as auto-created", { skip: !HAS_JQ }, () => {
    writeHelperFile("bin/opencode-cli", "top-real");
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");

    assert.equal(runHelperStage("pipeline_stash_host_helpers", HELPER_JSON).status, 0);
    assert.equal(fs.existsSync(path.join(workDir, "host-helpers", ".auto-tops")), false);
  });

  it("fails when a helper is missing from the payload", { skip: !HAS_JQ }, () => {
    const { status, stderr } = runHelperStage("pipeline_stash_host_helpers", HELPER_JSON);
    assert.equal(status, 1);
    assert.match(stderr, /host helper bin\/resources\/opencode-cli/);
  });

  it("is a no-op without hostHelpers", { skip: !HAS_JQ }, () => {
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");

    assert.equal(runHelperStage("pipeline_stash_host_helpers", {}).status, 0);
    assert.equal(fs.existsSync(path.join(workDir, "host-helpers")), false);
  });
});

describe("pipeline_restore_host_helpers", () => {
  it("restores the pristine helper and drops auto-created wrappers", { skip: !HAS_JQ }, () => {
    makeSharun();
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");
    assert.equal(runHelperStage("pipeline_stash_host_helpers", HELPER_JSON).status, 0);
    simulateQuickSharun();

    assert.equal(runHelperStage("pipeline_restore_host_helpers", HELPER_JSON).status, 0);

    const dest = pathIn("bin/resources/opencode-cli");
    assert.equal(fs.lstatSync(dest).isSymbolicLink(), false);
    assert.equal(fs.readFileSync(dest, "utf8"), "pristine-cli");
    assert.ok((fs.statSync(dest).mode & 0o111) !== 0, "restored helper must be executable");
    assert.equal(sameInode(dest, pathIn("sharun")), false);
    assert.equal(fs.existsSync(pathIn("bin/opencode-cli")), false);
    assert.equal(fs.existsSync(pathIn("shared/bin/opencode-cli")), false);
  });

  it("restores over the reconcile symlink instead of following it", { skip: !HAS_JQ }, () => {
    makeSharun();
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");
    assert.equal(runHelperStage("pipeline_stash_host_helpers", HELPER_JSON).status, 0);
    simulateQuickSharun();
    // pipeline_reconcile_sharun_sidecars re-points the nested hardlink here;
    // a plain cp -a would follow this symlink and clobber the top wrapper.
    fs.rmSync(pathIn("bin/resources/opencode-cli"));
    fs.symlinkSync("../opencode-cli", pathIn("bin/resources/opencode-cli"));

    assert.equal(runHelperStage("pipeline_restore_host_helpers", HELPER_JSON).status, 0);

    assert.equal(fs.readFileSync(pathIn("bin/resources/opencode-cli"), "utf8"), "pristine-cli");
    assert.equal(fs.existsSync(pathIn("bin/opencode-cli")), false);
    assert.equal(fs.existsSync(pathIn("shared/bin/opencode-cli")), false);
  });

  it("keeps a pre-existing top-level binary and its shared copy", { skip: !HAS_JQ }, () => {
    makeSharun();
    writeHelperFile("bin/opencode-cli", "top-real");
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");
    assert.equal(runHelperStage("pipeline_stash_host_helpers", HELPER_JSON).status, 0);
    // quick-sharun wraps the pre-existing top-level file too.
    fs.rmSync(pathIn("bin/opencode-cli"));
    fs.linkSync(pathIn("sharun"), pathIn("bin/opencode-cli"));
    fs.rmSync(pathIn("bin/resources/opencode-cli"));
    fs.linkSync(pathIn("sharun"), pathIn("bin/resources/opencode-cli"));
    writeHelperFile("shared/bin/opencode-cli", "patched-real");

    assert.equal(runHelperStage("pipeline_restore_host_helpers", HELPER_JSON).status, 0);

    assert.equal(fs.readFileSync(pathIn("bin/resources/opencode-cli"), "utf8"), "pristine-cli");
    assert.equal(sameInode(pathIn("bin/opencode-cli"), pathIn("sharun")), true);
    assert.equal(fs.existsSync(pathIn("shared/bin/opencode-cli")), true);
  });

  it("refuses to delete a non-sharun top-level file", { skip: !HAS_JQ }, () => {
    makeSharun();
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");
    assert.equal(runHelperStage("pipeline_stash_host_helpers", HELPER_JSON).status, 0);
    fs.rmSync(pathIn("bin/resources/opencode-cli"));
    fs.linkSync(pathIn("sharun"), pathIn("bin/resources/opencode-cli"));
    // Something unexpected owns the top-level name: keep hands off, fail loud.
    writeHelperFile("bin/opencode-cli", "not-a-wrapper");
    writeHelperFile("shared/bin/opencode-cli", "patched-real");

    const { status, stderr } = runHelperStage("pipeline_restore_host_helpers", HELPER_JSON);
    assert.equal(status, 1);
    assert.match(stderr, /Refusing to remove non-sharun top-level file/);
  });

  it("is a no-op without a stash", { skip: !HAS_JQ }, () => {
    writeHelperFile("bin/resources/opencode-cli", "pristine-cli");

    assert.equal(runHelperStage("pipeline_restore_host_helpers", {}).status, 0);
    assert.equal(fs.readFileSync(pathIn("bin/resources/opencode-cli"), "utf8"), "pristine-cli");
  });
});

const EXPORTED_NAMES = ["ADD_HOOKS", "DEPLOY_OPENGL", "DEPLOY_VULKAN"];

function exportQuickSharun(
  appJson: string,
  extraEnv: Record<string, string> = {},
): { status: number | null; env: Record<string, string> } {
  const script = [
    "set -Eeuo pipefail",
    '. "$PIPELINE_LIB"',
    "pipeline_export_quick_sharun_env",
    `for name in ${EXPORTED_NAMES.join(" ")}; do`,
    '  eval "value=\\${$name:-}"',
    '  printf "%s=%s\\n" "$name" "$value"',
    "done",
  ].join("\n");
  const result = spawnSync("bash", ["-c", script], {
    encoding: "utf8",
    env: { ...process.env, PIPELINE_LIB, APP_JSON: appJson, ...extraEnv },
  });
  const env: Record<string, string> = {};
  for (const line of (result.stdout ?? "").split("\n")) {
    const separator = line.indexOf("=");
    if (separator > 0) env[line.slice(0, separator)] = line.slice(separator + 1);
  }
  return { status: result.status, env };
}

describe("pipeline_export_quick_sharun_env", () => {
  it("exports the descriptor's hooks and environment variables", { skip: !HAS_JQ }, () => {
    const { status, env } = exportQuickSharun(
      JSON.stringify({
        quickSharun: {
          hooks: ["fix-namespaces.hook"],
          env: { DEPLOY_OPENGL: "1", DEPLOY_VULKAN: "1" },
        },
      }),
    );
    assert.equal(status, 0);
    assert.equal(env["ADD_HOOKS"], "fix-namespaces.hook");
    assert.equal(env["DEPLOY_OPENGL"], "1");
    assert.equal(env["DEPLOY_VULKAN"], "1");
  });

  it("appends to hook lists already in the environment", { skip: !HAS_JQ }, () => {
    const { env } = exportQuickSharun(
      JSON.stringify({ quickSharun: { hooks: ["fix-namespaces.hook"] } }),
      { ADD_HOOKS: "vulkan-check.hook" },
    );
    assert.equal(env["ADD_HOOKS"], "vulkan-check.hook:fix-namespaces.hook");
  });

  it("is a no-op without a quickSharun block", { skip: !HAS_JQ }, () => {
    const { status, env } = exportQuickSharun("{}");
    assert.equal(status, 0);
    for (const name of EXPORTED_NAMES) assert.equal(env[name], "");
  });
});

// The quick-sharun deploy targets: the staged payload binaries plus the
// libraries the descriptor names for a runtime dlopen. quick-sharun only
// bundles what it is given directly or what ldd reaches, so a dlopened
// library missing from this list never lands in the AppImage.
function collectTargets(appJson: string): { status: number | null; targets: string[]; stderr: string } {
  const result = spawnSync(
    "bash",
    [
      "-c",
      'set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; pipeline_collect_targets; printf "%s\\n" "${TARGETS[@]}"',
    ],
    { encoding: "utf8", env: { ...process.env, PIPELINE_LIB, APP_DIR: appDir, APP_JSON: appJson } },
  );
  const targets = (result.stdout ?? "").split("\n").filter((line) => line.length > 0);
  return { status: result.status, targets, stderr: result.stderr };
}

describe("pipeline_collect_targets", () => {
  let library: string;

  beforeEach(() => {
    library = path.join(workDir, "libtray.so.1");
    fs.writeFileSync(library, "");
  });

  it("appends a declared library after the staged payload files", { skip: !HAS_JQ }, () => {
    const { status, targets } = collectTargets(
      JSON.stringify({
        payload: { kind: "deb-files", files: ["usr/bin/app", "usr/bin/helper"] },
        quickSharun: { libraries: [library] },
      }),
    );
    assert.equal(status, 0);
    assert.deepEqual(targets, [pathIn("bin/app"), pathIn("bin/helper"), library]);
  });

  it("lists only the payload files when no library is declared", { skip: !HAS_JQ }, () => {
    const { status, targets } = collectTargets(
      JSON.stringify({ payload: { kind: "deb-files", files: ["usr/bin/app"] } }),
    );
    assert.equal(status, 0);
    assert.deepEqual(targets, [pathIn("bin/app")]);
  });

  it("globs the staged bin/ for a tree payload", { skip: !HAS_JQ }, () => {
    writeExecutable("bin/electron-app");
    const { status, targets } = collectTargets(JSON.stringify({ payload: { kind: "appimage-tree" } }));
    assert.equal(status, 0);
    assert.deepEqual(targets, [pathIn("bin/electron-app")]);
  });

  it("fails when a tree payload staged nothing", { skip: !HAS_JQ }, () => {
    const { status, stderr } = collectTargets(JSON.stringify({ payload: { kind: "appimage-tree" } }));
    assert.equal(status, 1);
    assert.match(stderr, /No staged binaries/);
  });

  it("appends a runtime target the payload spawns outside bin/", { skip: !HAS_JQ }, () => {
    writeExecutable("lib/App/resources/node/node");
    const { status, targets } = collectTargets(
      JSON.stringify({
        payload: { kind: "deb-files", files: ["usr/bin/app"] },
        quickSharun: { targets: ["lib/App/resources/node/node"] },
      }),
    );
    assert.equal(status, 0);
    assert.deepEqual(targets, [pathIn("bin/app"), pathIn("lib/App/resources/node/node")]);
  });

  it("fails when a declared runtime target is not in the AppDir", { skip: !HAS_JQ }, () => {
    const { status, stderr } = collectTargets(
      JSON.stringify({
        payload: { kind: "deb-files", files: ["usr/bin/app"] },
        quickSharun: { targets: ["lib/missing/node"] },
      }),
    );
    assert.equal(status, 1);
    assert.match(stderr, /Missing quick-sharun target/);
  });

  it("fails when a declared library is not in the build environment", { skip: !HAS_JQ }, () => {
    const { status, stderr } = collectTargets(
      JSON.stringify({
        payload: { kind: "deb-files", files: ["usr/bin/app"] },
        quickSharun: { libraries: ["/does/not/exist/libtray.so.1"] },
      }),
    );
    assert.equal(status, 1);
    assert.match(stderr, /Missing quick-sharun library/);
  });
});

// The shell half of the failure contract: a pipeline site that knows why it
// failed hands the workflow a fragment, and a site that does not stays silent
// so the record job's UNCLASSIFIED fallback is the only guess in play.
describe("classify_failure", () => {
  function classify(
    script: string,
    env: Record<string, string>,
  ): { status: number | null; stdout: string; stderr: string } {
    const result = spawnSync("bash", ["-c", script], {
      encoding: "utf8",
      env: { ...process.env, COMMON: SHELL_COMMON, ...env },
    });
    return { status: result.status, stdout: result.stdout, stderr: result.stderr };
  }

  it("writes a one-line fragment when the workflow asked for one", () => {
    const fragment = path.join(workDir, "report-code.json");
    const result = classify(
      `set -Eeuo pipefail; . "$COMMON"; classify_failure SMOKE_FAILED "$(printf 'a\\n"b"')"`,
      { FBR_FAILURE_OUT: fragment },
    );
    assert.equal(result.status, 0, result.stderr);
    const parsed = JSON.parse(fs.readFileSync(fragment, "utf8")) as Record<string, unknown>;
    assert.equal(parsed["code"], "SMOKE_FAILED");
    // Newlines flattened and quotes dropped, so the fragment stays valid JSON
    // for the report job's jq.
    assert.equal(parsed["message"], "a b");
  });

  it("is a no-op outside the workflow", () => {
    const fragment = path.join(workDir, "report-code.json");
    const result = classify(
      `set -Eeuo pipefail; . "$COMMON"; classify_failure SMOKE_FAILED boom; echo no-fragment`,
      {},
    );
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stdout, /no-fragment/);
    assert.equal(fs.existsSync(fragment), false);
  });
});
// quick-sharun's closure scan is the authority on the payload's libraries: when
// a staged binary needs a soname the build environment does not carry, its scan
// aborts and nobody else knows why. Mapping that abort names the sonames in the
// record instead of leaving the job's generic BUILD_FAILED.
describe("classify_quick_sharun_failure", () => {
  function mapLog(lines: string[] | null): {
    status: number | null;
    fragment: Record<string, unknown> | null;
    stderr: string;
  } {
    const log = path.join(workDir, "quick-sharun.log");
    const fragment = path.join(workDir, "report-code.json");
    if (lines !== null) {
      fs.writeFileSync(log, `${lines.join("\n")}\n`);
    }
    const result = spawnSync(
      "bash",
      ["-c", `set -Eeuo pipefail; . "$PIPELINE_LIB"; classify_quick_sharun_failure "$LOG"`],
      { encoding: "utf8", env: { ...process.env, PIPELINE_LIB, LOG: log, FBR_FAILURE_OUT: fragment } },
    );
    const written = fs.existsSync(fragment)
      ? (JSON.parse(fs.readFileSync(fragment, "utf8")) as Record<string, unknown>)
      : null;
    return { status: result.status, fragment: written, stderr: result.stderr };
  }

  it("names the sonames quick-sharun reported missing", () => {
    const { status, fragment } = mapLog([
      " Starting deployment, checking if extra libraries need to be added...",
      "",
      "\tlibcrypto.so.3 => not found",
      "\tlibssl.so.3 => not found",
      " /tmp/appimage.AppDir/bin/little-genius is missing libraries! Aborting...",
      "=============================================================",
    ]);
    assert.equal(status, 0);
    assert.ok(fragment);
    assert.equal(fragment["code"], "MISSING_PAYLOAD_LIB");
    assert.equal(
      fragment["message"],
      "payload libraries missing from the build environment: libcrypto.so.3 libssl.so.3",
    );
  });

  it("leaves a failure it cannot attribute unclassified", () => {
    const { status, fragment } = mapLog([" Something unrelated went wrong"]);
    assert.equal(status, 1);
    assert.equal(fragment, null);
  });

  it("stays a no-op when there is no log to read", () => {
    const { status, fragment } = mapLog(null);
    assert.equal(status, 1);
    assert.equal(fragment, null);
  });
});

describe("pipeline_neutralize", () => {
  function neutralize(env: Record<string, string>): { status: number | null; args: string } {
    const log = path.join(workDir, "fbr-args.txt");
    const result = spawnSync(
      "bash",
      [
        "-c",
        `set -Eeuo pipefail; . "$PIPELINE_LIB"; APP_ID=vscode; APPDIR=/tmp/appdir; fbr() { printf '%s\\n' "$*" >> "$ARGS_LOG"; }; pipeline_neutralize`,
      ],
      { encoding: "utf8", env: { ...process.env, PIPELINE_LIB, ARGS_LOG: log, ...env } },
    );
    return {
      status: result.status,
      args: fs.existsSync(log) ? fs.readFileSync(log, "utf8") : "",
    };
  }

  it("hands the workflow's fragment path to fbr", () => {
    const result = neutralize({ FBR_FAILURE_OUT: "/tmp/failure-fragment.json" });
    assert.equal(result.status, 0);
    assert.match(result.args, /neutralize --app vscode --appdir \/tmp\/appdir/);
    assert.match(result.args, /--failure-out \/tmp\/failure-fragment\.json/);
  });

  it("keeps the local invocation clean when no fragment path is set", () => {
    const result = neutralize({});
    assert.equal(result.status, 0);
    assert.equal(result.args.includes("--failure-out"), false);
  });
});

describe("pipeline_resolve", () => {
  function resolve(env: Record<string, string>): {
    status: number | null;
    args: string;
    stderr: string;
  } {
    const log = path.join(workDir, "fbr-args.txt");
    const result = spawnSync(
      "bash",
      [
        "-c",
        `set -Eeuo pipefail; . "$PIPELINE_LIB"; APP_ID=vscode; DEB_ARCH=amd64; WORK_DIR="$WORK"; fbr() { if [ "$1" = "resolve" ]; then printf '%s\\n' "$*" >> "$ARGS_LOG"; printf '%s\\n' "/work/payload.AppImage"; else printf '1.2.3\\n'; fi; }; pipeline_resolve`,
      ],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          PIPELINE_LIB,
          ARGS_LOG: log,
          WORK: workDir,
          PACKAGE_VERSION: "1.2.3",
          ...env,
        },
      },
    );
    return {
      status: result.status,
      args: fs.existsSync(log) ? fs.readFileSync(log, "utf8") : "",
      stderr: result.stderr,
    };
  }

  it("hands the requested version and the workflow's fragment path to fbr", () => {
    const result = resolve({ FBR_FAILURE_OUT: "/tmp/failure-fragment.json" });
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.args, /resolve --app vscode --arch amd64/);
    assert.match(result.args, /--requested-version 1\.2\.3/);
    assert.match(result.args, /--failure-out \/tmp\/failure-fragment\.json/);
  });

  it("keeps the local invocation clean when no fragment path is set", () => {
    const result = resolve({});
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.args.includes("--failure-out"), false);
  });

  it("refuses to resolve without a requested version", () => {
    const result = resolve({ PACKAGE_VERSION: "" });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /PACKAGE_VERSION or REQUESTED_VERSION/);
  });

  it("refuses two different requested versions", () => {
    const result = resolve({ PACKAGE_VERSION: "1.2.3", REQUESTED_VERSION: "1.2.4" });
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /!= REQUESTED_VERSION/);
  });
});

describe("resolve_appdir_override", () => {
  const repoDir = "/repo";
  const distDir = "/repo/dist";

  function resolveAppdir(override: string | undefined): {
    status: number | null;
    stdout: string;
    stderr: string;
  } {
    const result = spawnSync(
      "bash",
      ["-c", `set -Eeuo pipefail; . "$COMMON"; resolve_appdir_override "$REPO" "$DIST"`],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          COMMON: SHELL_COMMON,
          REPO: repoDir,
          DIST: distDir,
          ...(override === undefined ? {} : { APPIMAGE_APPDIR_OVERRIDE: override }),
        },
      },
    );
    return { status: result.status, stdout: result.stdout.trim(), stderr: result.stderr };
  }

  it("accepts a normalized override inside DIST_DIR", () => {
    const result = resolveAppdir(`${distDir}/build/../appdir`);
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.stdout, `${distDir}/appdir`);
  });

  it("rejects an override that escapes DIST_DIR through ..", () => {
    const result = resolveAppdir(`${distDir}/../outside`);
    assert.equal(result.status, 1);
    assert.match(result.stderr, /must be inside DIST_DIR/);
  });

  it("defaults to DIST_DIR/appimage.AppDir", () => {
    const result = resolveAppdir(undefined);
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.stdout, `${distDir}/appimage.AppDir`);
  });
});

describe("validate_absolute_override", () => {
  function validate(value: string): { status: number | null; stdout: string; stderr: string } {
    const result = spawnSync(
      "bash",
      ["-c", `set -Eeuo pipefail; . "$COMMON"; validate_absolute_override "$VALUE" TEST`],
      { encoding: "utf8", env: { ...process.env, COMMON: SHELL_COMMON, VALUE: value } },
    );
    return { status: result.status, stdout: result.stdout.trim(), stderr: result.stderr };
  }

  it("normalizes a path and refuses the filesystem root", () => {
    assert.equal(validate("/tmp/../tmp").stdout, "/tmp");
    const root = validate("/tmp/..");
    assert.equal(root.status, 1);
    assert.match(root.stderr, /refusing TEST/);
  });
});

describe("assert_bin_elf_arch", () => {
  function elfFile(relative: string, machine: number): void {
    const target = pathIn(relative);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    const header = Buffer.alloc(19);
    header.write("\x7fELF", 0, "binary");
    header.writeUInt8(machine, 18);
    fs.writeFileSync(target, header);
  }

  function check(appimageArch: string): { status: number | null; stderr: string } {
    const result = spawnSync(
      "bash",
      [
        "-c",
        `set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; APPIMAGE_ARCH="${appimageArch}"; assert_bin_elf_arch`,
      ],
      { encoding: "utf8", env: { ...process.env, PIPELINE_LIB, APP_DIR: appDir } },
    );
    return { status: result.status, stderr: result.stderr };
  }

  it("accepts matching ELF machines and skips non-ELF entries", () => {
    elfFile("bin/app", 62);
    fs.writeFileSync(pathIn("bin/wrapper"), "#!/bin/sh\nexit 0\n");
    assert.equal(check("x86_64").status, 0);
    assert.equal(check("aarch64").status, 1);
  });

  it("fails a payload built for another architecture", () => {
    elfFile("bin/app", 183);
    const result = check("x86_64");
    assert.equal(result.status, 1);
    assert.match(result.stderr, /is not x86_64/);
  });
});

// A bundle tarball's CLI re-execs its sibling binary by relative path, and
// that exec goes through the host's loader against the AppImage's bundled
// libc. The stage re-points libexec/<name> at quick-sharun's bin/<name>
// wrapper, so the child always starts under the bundled loader.
function makeRecordingSharun(): void {
  fs.writeFileSync(
    pathIn("sharun"),
    '#!/bin/sh\nprintf "args=%s APPDIR=%s SHARUN_DIR=%s\\n" "$*" "${APPDIR:-}" "${SHARUN_DIR:-}" >> "$ARGS_LOG"\n',
  );
  fs.chmodSync(pathIn("sharun"), 0o755);
}

function writeFileExecutable(relative: string, content: string): void {
  fs.mkdirSync(path.dirname(pathIn(relative)), { recursive: true });
  fs.writeFileSync(pathIn(relative), content);
  fs.chmodSync(pathIn(relative), 0o755);
}

function runStage(stage: string): { status: number | null; stderr: string } {
  const result = spawnSync(
    "bash",
    ["-c", `set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; ${stage}`],
    { encoding: "utf8", env: { ...process.env, PIPELINE_LIB, APP_DIR: appDir } },
  );
  return { status: result.status, stderr: result.stderr ?? "" };
}

describe("pipeline_shim_bundle_libexec", () => {
  it("re-points a bundle binary at the bin/ wrapper and keeps the arguments", () => {
    makeRecordingSharun();
    wrap("bin/zed-editor");
    writeFileExecutable("libexec/zed-editor", "pristine-editor-binary");
    writeFileExecutable("shared/bin/zed-editor", "patched-editor-binary");

    assert.equal(runStage("pipeline_shim_bundle_libexec").status, 0);

    const shim = pathIn("libexec/zed-editor");
    assert.equal(fs.lstatSync(shim).isSymbolicLink(), false);
    const content = fs.readFileSync(shim, "utf8");
    assert.match(content, /^#!\/bin\/sh\n/);
    assert.match(content, /exec "\$\{appdir\}\/bin\/zed-editor" "\$@"/);

    const argsLog = path.join(workDir, "args.log");
    const run = spawnSync(shim, ["zed-cli:///tmp/socket"], {
      encoding: "utf8",
      env: {
        ...process.env,
        ARGS_LOG: argsLog,
        APPDIR: "/not-the-appdir",
        SHARUN_DIR: "/not-the-appdir",
      },
    });
    assert.equal(run.status, 0, run.stderr);
    const logged = fs.readFileSync(argsLog, "utf8");
    assert.match(logged, /^args=zed-cli:\/\/\/tmp\/socket /m);
    // The shim re-exports the AppDir: an inherited SHARUN_DIR from another
    // AppImage would send sharun to that mount's shared/bin instead.
    assert.ok(logged.includes(`APPDIR=${appDir} `), logged);
    assert.ok(logged.includes(`SHARUN_DIR=${appDir}\n`), logged);
  });

  it("stays clean when the stage runs again", () => {
    makeRecordingSharun();
    wrap("bin/zed-editor");
    writeFileExecutable("libexec/zed-editor", "pristine-editor-binary");
    writeFileExecutable("shared/bin/zed-editor", "patched-editor-binary");

    assert.equal(runStage("pipeline_shim_bundle_libexec").status, 0);
    const first = fs.readFileSync(pathIn("libexec/zed-editor"), "utf8");
    assert.equal(runStage("pipeline_shim_bundle_libexec").status, 0);
    assert.equal(fs.readFileSync(pathIn("libexec/zed-editor"), "utf8"), first);
  });

  it("leaves a libexec binary without a bin/ wrapper alone", () => {
    makeRecordingSharun();
    writeFileExecutable("libexec/helper", "pristine-helper");

    assert.equal(runStage("pipeline_shim_bundle_libexec").status, 0);
    assert.equal(fs.readFileSync(pathIn("libexec/helper"), "utf8"), "pristine-helper");
  });

  it("no-ops when the app was not built with sharun", () => {
    writeFileExecutable("libexec/zed-editor", "pristine-editor-binary");
    writeFileExecutable("bin/zed-editor", "plain-wrapper");

    assert.equal(runStage("pipeline_shim_bundle_libexec").status, 0);
    assert.equal(fs.readFileSync(pathIn("libexec/zed-editor"), "utf8"), "pristine-editor-binary");
  });

  it("fails when the wrapper has no shared/bin sibling", () => {
    makeRecordingSharun();
    wrap("bin/zed-editor");
    writeFileExecutable("libexec/zed-editor", "pristine-editor-binary");

    const { status, stderr } = runStage("pipeline_shim_bundle_libexec");
    assert.equal(status, 1);
    assert.match(stderr, /Missing shared\/bin\/zed-editor/);
  });
});

// The post-pack gate. A launcher that waits on a child which already exited
// leaves no message behind — the child's stderr is gone with it — so the gate
// reads the process tree instead of the output. python3 is the portable way to
// hold an unreaped child here; the rest of the suite never needs it.
const HAS_PYTHON = spawnSync("python3", ["--version"], { encoding: "utf8" }).status === 0;

function smokeApp(script: string): string {
  const file = path.join(workDir, "fake.AppImage");
  fs.writeFileSync(file, script);
  fs.chmodSync(file, 0o755);
  return file;
}

function runSmoke(
  appimage: string,
  extraEnv: Record<string, string> = {},
): { status: number | null; stderr: string } {
  const result = spawnSync(
    "bash",
    ["-c", 'set -Eeuo pipefail; . "$COMMON"; smoke_test_appimage "$APPIMAGE"'],
    {
      encoding: "utf8",
      env: {
        ...process.env,
        PATH: `${westonStubDir()}:${process.env.PATH ?? ""}`,
        COMMON: SHELL_COMMON,
        APPIMAGE: appimage,
        // Everything the gate makes for this run — the captured output and the
        // compositor's runtime dir — lands in the test's own directory, so a
        // failure path that exits before the cleanup still leaves nothing.
        TMPDIR: workDir,
        SMOKE_TIMEOUT: "8",
        SMOKE_DEFUNCT_SECONDS: "2",
        ...extraEnv,
      },
    },
  );
  return { status: result.status, stderr: result.stderr ?? "" };
}

// The smoke gate wants a Wayland compositor; these fake AppImages never draw,
// so a stub that binds the socket weston would and then idles is enough. It
// keeps the real readiness wait in the gate honest without needing weston.
let westonStub: string | undefined;

// A host weston would make the missing-compositor test vacuous instead of
// failing it, so that test runs only where the gate really has none.
const HAS_SYSTEM_WESTON = spawnSync("weston", ["--version"], { encoding: "utf8" }).status === 0;

after(() => {
  if (westonStub !== undefined) fs.rmSync(westonStub, { recursive: true, force: true });
});

function westonStubDir(): string {
  if (westonStub === undefined) {
    westonStub = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-weston-stub."));
    const file = path.join(westonStub, "weston");
    fs.writeFileSync(
      file,
      [
        "#!/bin/sh",
        'for arg do case "${arg}" in --socket=*) socket="${arg#--socket=}" ;; esac; done',
        '[ -n "${socket:-}" ] || exit 1',
        "exec python3 -c 'import socket, sys, time",
        "s = socket.socket(socket.AF_UNIX); s.bind(sys.argv[1]); s.listen(8); time.sleep(600)' \\",
        '  "${XDG_RUNTIME_DIR}/${socket}"',
        "",
      ].join("\n"),
    );
    fs.chmodSync(file, 0o755);
    // The X11 branch: xvfb-run takes -a before the command it wraps. The
    // marker is how a test proves the branch was taken without an X server.
    const xvfb = path.join(westonStub, "xvfb-run");
    fs.writeFileSync(
      xvfb,
      [
        "#!/bin/sh",
        "shift",
        'echo used > "${XVFB_MARKER:-/dev/null}"',
        'exec "$@"',
        "",
      ].join("\n"),
    );
    fs.chmodSync(xvfb, 0o755);
  }
  return westonStub;
}

describe("smoke_test_appimage", () => {
  it("fails the gate when no weston can be found", { skip: HAS_SYSTEM_WESTON }, () => {
    const failure = path.join(workDir, "failure.json");

    const { status, stderr } = runSmoke(smokeApp("#!/bin/sh\nsleep 1\n"), {
      // The stub is what PATH normally resolves weston through.
      PATH: (process.env.PATH ?? "")
        .split(":")
        .filter((dir) => dir !== westonStubDir())
        .join(":"),
      FBR_FAILURE_OUT: failure,
    });

    assert.equal(status, 1);
    assert.match(stderr, /needs weston/);
    assert.deepEqual(JSON.parse(fs.readFileSync(failure, "utf8")), {
      code: "GUARD_VIOLATION",
      message: "smoke test: weston is missing",
    });
  });

  it("fails when the launcher keeps its child defunct", { skip: !HAS_PYTHON, timeout: 20000 }, () => {
    const appimage = smokeApp(
      [
        "#!/bin/sh",
        "exec python3 -c 'import os, time",
        "if os.fork() == 0:",
        "    os._exit(0)",
        "time.sleep(30)'",
        "",
      ].join("\n"),
    );

    const { status, stderr } = runSmoke(appimage);
    assert.equal(status, 1);
    assert.match(stderr, /kept pid \d+ defunct/);
  });

  it("gives an app that opted out of Wayland an X11 display", { skip: !HAS_PYTHON }, () => {
    const marker = path.join(workDir, "xvfb-stub-used");

    const { status, stderr } = runSmoke(smokeApp("#!/bin/sh\nsleep 1\n"), {
      SMOKE_DISPLAY: "xvfb",
      XVFB_MARKER: marker,
    });

    assert.equal(status, 0, stderr);
    assert.equal(fs.existsSync(marker), true);
  });

  it("leaves the caller's EXIT trap in place", { skip: !HAS_PYTHON }, () => {
    // The gate installs a trap of its own while the compositor runs; the
    // pipeline's cleanup must survive it.
    const result = spawnSync(
      "bash",
      [
        "-c",
        'set -Eeuo pipefail; . "$COMMON"; trap \'echo caller-trap-ran >&2\' EXIT; smoke_test_appimage "$APPIMAGE"',
      ],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          PATH: `${westonStubDir()}:${process.env.PATH ?? ""}`,
          COMMON: SHELL_COMMON,
          APPIMAGE: smokeApp("#!/bin/sh\nsleep 1\n"),
          SMOKE_TIMEOUT: "8",
        },
      },
    );

    assert.equal(result.status, 0, result.stderr ?? "");
    assert.match(result.stderr ?? "", /caller-trap-ran/);
  });

  it("passes an app that exits on its own", { skip: !HAS_PYTHON }, () => {
    const { status, stderr } = runSmoke(smokeApp("#!/bin/sh\nsleep 1\n"));
    assert.equal(status, 0, stderr);
  });

  it("still fails on loader errors", { skip: !HAS_PYTHON }, () => {
    const { status, stderr } = runSmoke(
      smokeApp('#!/bin/sh\necho "symbol lookup error: /lib/x.so.1: undefined symbol: foo"\n'),
    );
    assert.equal(status, 1);
    assert.match(stderr, /loader errors/);
  });

  it(
    "skips a defunct process name the descriptor declares",
    { skip: !HAS_PYTHON, timeout: 30000 },
    () => {
      const appimage = smokeApp(
        [
          "#!/bin/sh",
          "exec python3 -c 'import os, time",
          'if os.fork() == 0:',
          '    os.execvp("sh", ["sh", "-c", "exit 0"])',
          "    os._exit(0)",
          "time.sleep(30)'",
          "",
        ].join("\n"),
      );

      // The orphaned `sh` is a zombie either way; only the declared exception
      // turns the verdict, so the test proves the name actually matters.
      const failing = runSmoke(appimage);
      assert.equal(failing.status, 1);
      assert.match(failing.stderr, /kept pid \d+ defunct/);

      const passing = runSmoke(appimage, { SMOKE_IGNORE_DEFUNCT: "sh" });
      assert.equal(passing.status, 0, passing.stderr);
    },
  );
});

// AppDir links: an app whose self-extraction expects its payload beside the
// launcher at the AppImage root (it asks for resources/bin/<launcher>) needs the
// staged tree linked into that shape before the image is packed.

describe("pipeline_link_appdir_entries", () => {
  it("creates a relative symlink at the AppDir root", () => {
    writeHelperFile("bin/resources/bin/app-helper", "#!/bin/sh\nexit 0\n");

    const { status, stderr } = runHelperStage("pipeline_link_appdir_entries", {
      appDirLinks: [{ link: "resources", target: "bin/resources" }],
    });
    assert.equal(status, 0, stderr);
    assert.equal(fs.lstatSync(pathIn("resources")).isSymbolicLink(), true);
    assert.equal(fs.readlinkSync(pathIn("resources")), "bin/resources");
    assert.equal(
      fs.realpathSync(pathIn("resources/bin/app-helper")),
      fs.realpathSync(pathIn("bin/resources/bin/app-helper")),
    );
  });

  it("creates the parent directories of a nested link", () => {
    writeHelperFile("bin/resources/app.asar", "asar");

    const { status, stderr } = runHelperStage("pipeline_link_appdir_entries", {
      appDirLinks: [{ link: "compat/resources", target: "bin/resources" }],
    });
    assert.equal(status, 0, stderr);
    assert.equal(fs.readlinkSync(pathIn("compat/resources")), "../bin/resources");
  });

  it("fails when the target does not exist", () => {
    const { status, stderr } = runHelperStage("pipeline_link_appdir_entries", {
      appDirLinks: [{ link: "resources", target: "bin/missing" }],
    });
    assert.equal(status, 1);
    assert.match(stderr, /Missing AppDir link target: bin\/missing/);
  });

  it("fails when the link path already exists", () => {
    writeHelperFile("resources", "already here");

    const { status, stderr } = runHelperStage("pipeline_link_appdir_entries", {
      appDirLinks: [{ link: "resources", target: "bin" }],
    });
    assert.equal(status, 1);
    assert.match(stderr, /AppDir link already exists: resources/);
  });

  it("no-ops when the descriptor declares no links", () => {
    const { status, stderr } = runHelperStage("pipeline_link_appdir_entries", {});
    assert.equal(status, 0, stderr);
    assert.deepEqual(fs.readdirSync(appDir), []);
  });
});

// The desktop entry packed into the AppImage carries the launcher name. The
// cask installs its own entry under the same name, so an app whose generic
// name belongs to another program on the desktop must not ship a second entry
// under that name for the app's own desktop integration to install beside it.
describe("launcher_name", () => {
  function launcherName(appJson: string): { status: number | null; stdout: string; stderr: string } {
    const result = spawnSync("bash", ["-c", `set -Eeuo pipefail; . "$PIPELINE_LIB"; launcher_name`], {
      encoding: "utf8",
      env: { ...process.env, PIPELINE_LIB, APP_JSON: appJson },
    });
    return { status: result.status, stdout: (result.stdout ?? "").trim(), stderr: result.stderr ?? "" };
  }

  function realDescriptor(app: string): string {
    return fs.readFileSync(path.join(REPO_ROOT, "packaging", "apps", app, "app.json"), "utf8");
  }

  it("uses the descriptor's desktopId", () => {
    // No app renames its launcher today, so the synthetic descriptor is what
    // keeps the branch covered.
    assert.equal(launcherName(JSON.stringify({ cask: "gitcomet", desktopId: "gitcomet-ide" })).stdout, "gitcomet-ide");
  });

  it("falls back to the cask token", () => {
    assert.equal(launcherName(realDescriptor("gitcomet")).stdout, "gitcomet");
  });

  it("refuses a name that would leave the applications directory", () => {
    const result = launcherName(JSON.stringify({ cask: "gitcomet", desktopId: "../evil" }));
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /unsafe desktop entry name: \.\.\/evil/);
  });
});

// The pack gate: Homebrew's app_image artifact installs every "*.desktop" the
// AppImage carries at its root, so the root has to hold the one entry the
// cask's postflight writes and nothing else. A second name there is a second
// launcher in the user's applications directory.
describe("pipeline_assert_packaged_desktop", () => {
  let scratch: string;
  let imageRoot: string;
  let appimage: string;

  beforeEach(() => {
    scratch = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-pack-gate-"));
    imageRoot = path.join(scratch, "root");
    appimage = path.join(scratch, "app-x86_64.AppImage");
    fs.mkdirSync(imageRoot);
    // What the AppImage runtime does for "--appimage-extract '*.desktop'":
    // it puts the matched root files under ./squashfs-root in the cwd.
    fs.writeFileSync(
      appimage,
      [
        "#!/bin/bash",
        "set -euo pipefail",
        `printf '%s\\n' "$@" > "${scratch}/args"`,
        "[[ \"${1:-}\" = --appimage-extract ]]",
        "[[ \"${2:-}\" = '*.desktop' ]]",
        "mkdir -p squashfs-root",
        "shopt -s nullglob",
        `cp "${imageRoot}"/*.desktop squashfs-root/ 2>/dev/null || true`,
        "",
      ].join("\n"),
    );
    fs.chmodSync(appimage, 0o755);
  });

  afterEach(() => {
    fs.rmSync(scratch, { recursive: true, force: true });
  });

  function entryNames(...names: string[]): void {
    for (const name of names) {
      fs.writeFileSync(path.join(imageRoot, name), "[Desktop Entry]\nName=App\n");
    }
  }

  function run(launcher = "app"): { status: number | null; stderr: string } {
    const result = spawnSync(
      "bash",
      ["-c", `set -Eeuo pipefail; . "$PIPELINE_LIB"; LAUNCHER_NAME="$LAUNCHER"; pipeline_assert_packaged_desktop "$IMAGE"`],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          PIPELINE_LIB,
          LAUNCHER: launcher,
          IMAGE: appimage,
          TMPDIR: scratch,
        },
      },
    );
    return { status: result.status, stderr: result.stderr ?? "" };
  }

  it("accepts the launcher's entry alone", () => {
    entryNames("app.desktop");
    const { status, stderr } = run();
    assert.equal(status, 0, stderr);
    assert.equal(fs.readFileSync(path.join(scratch, "args"), "utf8"), "--appimage-extract\n*.desktop\n");
  });

  it("rejects a root entry under the cask token", () => {
    entryNames("app-token.desktop");
    const { status, stderr } = run();
    assert.equal(status, 1);
    assert.match(stderr, /ships 'app-token\.desktop' at its root; expected only app\.desktop/);
  });

  it("rejects a second entry beside the launcher's", () => {
    entryNames("app.desktop", "app-token.desktop");
    const { status, stderr } = run();
    assert.equal(status, 1);
    assert.match(stderr, /ships 'app-token\.desktop\napp\.desktop' at its root/);
  });

  it("rejects an image with no root entry at all", () => {
    const { status, stderr } = run();
    assert.equal(status, 1);
    assert.match(stderr, /ships 'no desktop entry' at its root/);
  });

  it("leaves no scratch directory behind", () => {
    entryNames("app.desktop");
    run();
    assert.deepEqual(fs.readdirSync(scratch).sort(), ["app-x86_64.AppImage", "args", "root"].sort());
  });
});

// deb-files staging: the declared files land in bin/ (and are the quick-sharun
// targets), while a declared tree keeps an AppDir path of its own. A Tauri
// payload resolves <APPDIR>/usr/lib/<product name> at runtime, so staging that
// tree under bin/ would leave the resources out of reach.
describe("pipeline_stage", () => {
  const APP_JSON = JSON.stringify({
    payload: {
      kind: "deb-files",
      files: ["usr/bin/app"],
      trees: [{ source: "usr/lib/Pi Agent", target: "usr/lib/Pi Agent" }],
    },
    icon: { size: "128x128" },
  });

  function stage(
    appJson: string,
    layout: Record<string, string>,
  ): { status: number | null; stderr: string } {
    const payloadRoot = path.join(workDir, "payload");
    fs.mkdirSync(payloadRoot, { recursive: true });
    for (const [relative, content] of Object.entries(layout)) {
      const full = path.join(payloadRoot, relative);
      fs.mkdirSync(path.dirname(full), { recursive: true });
      fs.writeFileSync(full, content);
    }
    const result = spawnSync(
      "bash",
      [
        "-c",
        'set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; PAYLOAD_ROOT="$PAYLOAD_ROOT"; pipeline_stage',
      ],
      {
        encoding: "utf8",
        env: {
          ...process.env,
          PIPELINE_LIB,
          APP_DIR: appDir,
          PAYLOAD_ROOT: payloadRoot,
          APP_JSON: appJson,
        },
      },
    );
    return { status: result.status, stderr: result.stderr ?? "" };
  }

  it("stages a declared tree at its own AppDir path", { skip: !HAS_JQ }, () => {
    const { status, stderr } = stage(APP_JSON, {
      "usr/bin/app": "binary",
      "usr/lib/Pi Agent/resources/server/desktop-server.cjs": "server",
    });
    assert.equal(status, 0, stderr);
    assert.equal(fs.readFileSync(pathIn("bin/app"), "utf8"), "binary");
    assert.equal(
      fs.readFileSync(pathIn("usr/lib/Pi Agent/resources/server/desktop-server.cjs"), "utf8"),
      "server",
    );
    assert.equal(fs.existsSync(pathIn("bin/usr")), false);
  });

  it("fails when a declared tree is not in the payload", { skip: !HAS_JQ }, () => {
    const { status, stderr } = stage(APP_JSON, { "usr/bin/app": "binary" });
    assert.equal(status, 1);
    assert.match(stderr, /Missing payload tree: .*usr\/lib\/Pi Agent/);
  });

  // The source and target are read one per line, so a path holding a tab (the
  // scalar pattern allows one) survives; a TSV transport would escape it.
  it("keeps a tab in a declared tree path", { skip: !HAS_JQ }, () => {
    const appJson = JSON.stringify({
      payload: {
        kind: "deb-files",
        files: ["usr/bin/app"],
        trees: [{ source: "usr/lib/a\tb", target: "lib/a\tb" }],
      },
      icon: { size: "128x128" },
    });
    const { status, stderr } = stage(appJson, {
      "usr/bin/app": "binary",
      "usr/lib/a\tb/resources/node": "node",
    });
    assert.equal(status, 0, stderr);
    assert.equal(fs.readFileSync(pathIn("lib/a\tb/resources/node"), "utf8"), "node");
  });
});

// A declared runtime target (a bundled Node) must resolve to its bin/ wrapper.
// quick-sharun only hardlinks sharun over executables under bin/, so without
// this stage the declared path keeps the pristine host-linked copy while the
// deployed one goes unreached, and the image carries the binary twice.
describe("pipeline_link_runtime_targets", () => {
  const APP_JSON = JSON.stringify({ quickSharun: { targets: ["lib/App/resources/node/node"] } });

  function linkRuntimeTargets(appJson = APP_JSON): { status: number | null; stderr: string } {
    const result = spawnSync(
      "bash",
      [
        "-c",
        'set -Eeuo pipefail; . "$PIPELINE_LIB"; APPDIR="$APP_DIR"; pipeline_link_runtime_targets',
      ],
      {
        encoding: "utf8",
        env: { ...process.env, PIPELINE_LIB, APP_DIR: appDir, APP_JSON: appJson },
      },
    );
    return { status: result.status, stderr: result.stderr ?? "" };
  }

  // What quick-sharun leaves: a bin/<name> wrapper, the deployed binary, and
  // the pristine copy at the declared path.
  function seedWrappedTarget(): void {
    makeSharun();
    wrap("bin/node");
    writeExecutable("shared/bin/node");
    writeExecutable("lib/App/resources/node/node");
  }

  it("points the declared path at the bin/ wrapper", { skip: !HAS_JQ }, () => {
    seedWrappedTarget();
    const { status, stderr } = linkRuntimeTargets();
    assert.equal(status, 0, stderr);
    const target = pathIn("lib/App/resources/node/node");
    assert.equal(fs.lstatSync(target).isSymbolicLink(), true);
    assert.equal(fs.realpathSync(target), fs.realpathSync(pathIn("bin/node")));
    // relative, so the link survives the read-only mount path changing per run
    assert.equal(fs.readlinkSync(target).startsWith("/"), false);
  });

  it("stays clean when the stage runs again", { skip: !HAS_JQ }, () => {
    seedWrappedTarget();
    assert.equal(linkRuntimeTargets().status, 0);
    const before = fs.readlinkSync(pathIn("lib/App/resources/node/node"));
    assert.equal(linkRuntimeTargets().status, 0);
    assert.equal(fs.readlinkSync(pathIn("lib/App/resources/node/node")), before);
  });

  it("fails when quick-sharun created no wrapper", { skip: !HAS_JQ }, () => {
    makeSharun();
    writeExecutable("shared/bin/node");
    writeExecutable("lib/App/resources/node/node");
    const { status, stderr } = linkRuntimeTargets();
    assert.equal(status, 1);
    assert.match(stderr, /Runtime target lib\/App\/resources\/node\/node has no sharun wrapper at bin\/node/);
  });
});

describe("GitHub API token scope", () => {
  it("unsets both token spellings", () => {
    const probe = [
      'set -Eeuo pipefail; . "$PIPELINE_LIB";',
      "export GH_TOKEN=gh GITHUB_TOKEN=github;",
      "pipeline_drop_github_token;",
      "printf '%s|%s\\n' \"${GH_TOKEN:-}\" \"${GITHUB_TOKEN:-}\"",
    ].join(" ");
    const result = spawnSync("bash", ["-c", probe], {
      encoding: "utf8",
      env: { ...process.env, PIPELINE_LIB },
    });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.stdout.trim(), "|");
  });

  it("runs after resolve and before the payload is unpacked", () => {
    const script = fs.readFileSync(BUILD_SCRIPT, "utf8");
    const resolve = script.indexOf("pipeline_resolve");
    const drop = script.indexOf("pipeline_drop_github_token");
    const extract = script.indexOf("pipeline_extract");
    assert.ok(
      resolve >= 0 && drop > resolve && extract > drop,
      "build-appimage.sh must drop the token between resolve and extract",
    );
  });
});
