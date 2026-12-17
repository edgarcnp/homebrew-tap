import * as fs from "node:fs";
import * as path from "node:path";

export interface ParityRunResult {
  status: number | null;
  stdout: string;
  stderr: string;
}

export interface ParityHarness {
  root: string;
  tmp: string;
  oldArgs: string[];
  newBin: string;
  run(command: string, args: string[], cwd: string): ParityRunResult;
  check(name: string, args: string[], options?: { knownWording?: boolean }): void;
  addTotal(): void;
  failMessage(message: string): void;
}

function listTree(dir: string, prefix = ""): string[] {
  const entries = fs.readdirSync(path.join(dir, prefix), { withFileTypes: true });
  const out: string[] = [];
  for (const entry of entries) {
    const relative = prefix === "" ? entry.name : prefix + "/" + entry.name;
    if (entry.isDirectory()) out.push(...listTree(dir, relative));
    else if (entry.isFile()) out.push(relative);
  }
  return out.sort();
}

function treeSnapshot(dir: string): Record<string, string> {
  const snapshot: Record<string, string> = {};
  for (const relative of listTree(dir)) {
    snapshot[relative] = fs.readFileSync(path.join(dir, relative)).toString("base64");
  }
  return snapshot;
}

function normalizeDir(text: string, dir: string): string {
  return text.split(dir).join("<appdir>");
}

export function runArtifactParity(harness: ParityHarness): void {
  const { root, tmp, oldArgs, newBin, run, check, addTotal, failMessage } = harness;

  function checkMutating(
    label: string,
    argsFor: (appdir: string) => string[],
    setup: (appdir: string) => void,
  ): void {
    addTotal();
    const oldDir = fs.mkdtempSync(path.join(tmp, "old-mut-"));
    const newDir = fs.mkdtempSync(path.join(tmp, "new-mut-"));
    setup(oldDir);
    setup(newDir);
    const oldResult = run("bun", [...oldArgs, ...argsFor(oldDir)], root);
    const newResult = run(newBin, argsFor(newDir), root);
    const oldOut = normalizeDir(oldResult.stdout, oldDir);
    const newOut = normalizeDir(newResult.stdout, newDir);
    const oldErr = normalizeDir(oldResult.stderr, oldDir);
    const newErr = normalizeDir(newResult.stderr, newDir);
    const oldTree = treeSnapshot(oldDir);
    const newTree = treeSnapshot(newDir);
    if (
      oldResult.status !== newResult.status ||
      oldOut !== newOut ||
      oldErr !== newErr ||
      JSON.stringify(oldTree) !== JSON.stringify(newTree)
    ) {
      failMessage(
        "MISMATCH " + label + "\n  old=" + JSON.stringify({ status: oldResult.status, stdout: oldOut, stderr: oldErr, tree: oldTree }) +
        "\n  new=" + JSON.stringify({ status: newResult.status, stdout: newOut, stderr: newErr, tree: newTree }),
      );
    }
  }

  // --- Phase 2: artifact resolution validation, neutralize, finalize, render-desktop ---

  // resolve validation paths that fail before any network access.
  for (const args of [
    ["resolve", "--app", "font-maple-mono-normal-nl-nf-mono", "--arch", "amd64", "--requested-version", "8.0-beta.4", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "resolve-out", "metadata.json")],
    ["resolve", "--app", "vscode", "--requested-version", "1.0.0", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "resolve-out", "metadata.json")],
    ["resolve", "--app", "vscode", "--arch", "riscv64", "--requested-version", "1.0.0", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "resolve-out", "metadata.json")],
    ["resolve", "--app", "vscode", "--arch", "amd64", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "resolve-out", "metadata.json")],
    ["resolve", "--app", "vscode", "--arch", "amd64", "--requested-version", "1.0.0", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "outside-metadata.json")],
    ["resolve", "--app", "zed", "--arch", "amd64", "--requested-version", "bad version", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "resolve-out", "metadata.json")],
    ["resolve", "--app", "nope", "--arch", "amd64", "--requested-version", "1.0.0", "--output-dir", path.join(tmp, "resolve-out"), "--metadata", path.join(tmp, "resolve-out", "metadata.json")],
  ]) {
    check("resolve validation", args);
  }

  // neutralize failure classifications (no mutation on these paths).
  const emptyAppDir = path.join(tmp, "neutralize-empty");
  fs.mkdirSync(emptyAppDir, { recursive: true });
  for (const args of [
    ["neutralize", "--app", "wfhelper", "--appdir", emptyAppDir],
    ["neutralize", "--app", "vscode"],
  ]) {
    check("neutralize failure", args);
  }
  const survivorDir = path.join(tmp, "neutralize-survivor");
  fs.mkdirSync(path.join(survivorDir, "node_modules", "pkg"), { recursive: true });
  fs.writeFileSync(
    path.join(survivorDir, "node_modules", "pkg", "index.js"),
    'const url = "update.code.visualstudio.com";\n',
  );
  check("neutralize survivor", ["neutralize", "--app", "vscode", "--appdir", survivorDir]);
  check("neutralize absent appdir", ["neutralize", "--app", "vscode", "--appdir", path.join(tmp, "absent-appdir")], { knownWording: true });

  checkMutating(
    "neutralize vscode patch",
    (appdir) => ["neutralize", "--app", "vscode", "--appdir", appdir],
    (appdir) => {
      fs.mkdirSync(path.join(appdir, "bin", "resources", "app", "out"), { recursive: true });
      fs.writeFileSync(
        path.join(appdir, "bin", "resources", "app", "out", "main.js"),
        'const u = "update.code.visualstudio.com";\n',
      );
      fs.writeFileSync(
        path.join(appdir, "bin", "resources", "app", "product.json"),
        JSON.stringify({ nameShort: "Code", updateUrl: "https://x", nested: { b: 1, a: 2 }, list: [1, 2], checksums: { sha: "x" } }),
      );
    },
  );

  checkMutating(
    "neutralize wfhelper feed",
    (appdir) => ["neutralize", "--app", "wfhelper", "--appdir", appdir],
    (appdir) => {
      fs.mkdirSync(path.join(appdir, "bin", "resources"), { recursive: true });
      fs.writeFileSync(path.join(appdir, "bin", "resources", "app-update.yml"), "provider: generic\n");
    },
  );

  checkMutating(
    "finalize zed",
    (appdir) => ["finalize", "--app", "zed", "--appdir", appdir],
    (appdir) => {
      fs.mkdirSync(path.join(appdir, "bin"), { recursive: true });
    },
  );

  checkMutating(
    "finalize firefox",
    (appdir) => ["finalize", "--app", "firefox", "--appdir", appdir],
    (appdir) => {
      fs.mkdirSync(path.join(appdir, "bin"), { recursive: true });
    },
  );

  check("finalize font app", ["finalize", "--app", "font-maple-mono-normal-nl-nf-mono", "--appdir", emptyAppDir]);

  // render-desktop across every real app template.
  const appNames = fs.readdirSync(path.join(root, "packaging", "apps")).sort();
  for (const app of appNames) {
    const descriptorPath = path.join(root, "packaging", "apps", app, "app.json");
    if (!fs.existsSync(descriptorPath)) continue;
    checkMutating(
      "render-desktop " + app,
      (appdir) => ["render-desktop", "--app", app, "--version", "1.2.3", "--appdir", appdir],
      () => {},
    );
  }
  check("render-desktop unsafe version", ["render-desktop", "--app", "gitcomet", "--version", "1.0.0;rm -rf /", "--appdir", emptyAppDir]);
  check("render-desktop font app", ["render-desktop", "--app", "font-maple-mono-normal-nl-nf-mono", "--version", "1.0.0", "--appdir", emptyAppDir]);
}
