import assert from "node:assert/strict";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { describe, it } from "node:test";
import { checkCask, readCask, readCaskFile, updateCask, writeCask } from "../../lib/pipeline/cask.ts";
import { listApps, loadAppImageDescriptor, loadDescriptor } from "../../lib/descriptor/index.ts";
import { caskPath } from "../../lib/core/paths.ts";

const HASH_A = "a".repeat(64);
const HASH_B = "b".repeat(64);

describe("readCask", () => {
  it("reads every real cask", () => {
    for (const app of listApps("appimage")) {
      const descriptor = loadAppImageDescriptor(app);
      const state = readCaskFile(caskPath(descriptor.cask));
      assert.match(state.version, /^\d/);
      assert.equal(state.kind, "appimage");
      if (state.kind !== "appimage") return;
      for (const architecture of descriptor.architectures) {
        assert.match(state.sha256[architecture] ?? "", /^[0-9a-f]{64}$/, `${app} ${architecture}`);
      }
    }
  });

  it("reads the single-arch cask with one checksum", () => {
    const descriptor = loadAppImageDescriptor("opencode-desktop");
    const state = readCaskFile(caskPath(descriptor.cask));
    assert.equal(state.kind, "appimage");
    if (state.kind !== "appimage") return;
    assert.equal(state.sha256["amd64"]?.length, 64);
    assert.equal(state.sha256["arm64"], undefined);
  });

  it("requires exactly one version and a complete checksum pin", () => {
    const halfDual = ["  version \"1.0.0\"", `  sha256 arm64_linux:  "${HASH_A}"`].join("\n");
    assert.throws(() => readCask(halfDual), /must pin either both arch checksums/);
    const single = ["  version \"1.0.0\"", `  sha256 "${HASH_A}"`, "  depends_on arch: :x86_64"].join("\n") +
      "\n  url \"https://example.com/app-1.0.0-x86_64.AppImage\"\n";
    const parsed = readCask(single);
    assert.equal(parsed.kind, "appimage");
    assert.equal(parsed.kind === "appimage" ? parsed.sha256["amd64"] : undefined, HASH_A);
    assert.throws(() => readCask(""), /version stanza/);
    assert.throws(
      () => readCask('  version "1.0.0"\n  version "1.0.1"\n'),
      /exactly one version stanza/,
    );
  });
});

describe("updateCask", () => {
  const source = [
    'cask "demo" do',
    '  version "1.0.0"',
    `  sha256 arm64_linux:  "${HASH_A}",`,
    `         x86_64_linux: "${HASH_B}"`,
    "end",
    "",
  ].join("\n");

  it("rewrites only the version and the two checksums", () => {
    const updated = updateCask(source, {
      kind: "appimage",
      version: "1.2.3",
      sha256: { amd64: "1".repeat(64), arm64: "2".repeat(64) },
    });
    assert.equal(updated.split("\n").length, source.split("\n").length);
    assert.match(updated, /^ {2}version "1\.2\.3"$/m);
    assert.match(updated, new RegExp(`sha256 arm64_linux:  "2{64}",`));
    assert.match(updated, new RegExp(`x86_64_linux: "1{64}"`));
    assert.match(updated, /^cask "demo" do$/m);
    assert.equal(updated.endsWith("end\n"), true);
  });

  it("fails instead of half-updating an unexpected file", () => {
    assert.throws(
      () => updateCask('  version "1.0.0"\n', { kind: "appimage", version: "2.0.0", sha256: { amd64: HASH_A, arm64: HASH_B } }),
      /must pin either both arch checksums/,
    );
    assert.throws(
      () => updateCask(source, { kind: "appimage", version: "bad\"version", sha256: { amd64: HASH_A, arm64: HASH_B } }),
      /Unsafe cask version/,
    );
    assert.throws(
      () => updateCask(source, { kind: "appimage", version: "2.0.0", sha256: { amd64: "short", arm64: HASH_B } }),
      /Invalid x86_64 sha256/,
    );
    assert.throws(
      () => updateCask(source, { kind: "appimage", version: "2.0.0", sha256: { amd64: HASH_A } }),
      /requires both arm64 and amd64/,
    );
  });

  it("rewrites the single checksum of a single-arch cask", () => {
    const single = [
      'cask "solo" do',
      '  version "0.1.29"',
      `  sha256 "${HASH_A}"`,
      '  url "https://example.com/solo-#{version}-x86_64.AppImage"',
      "  depends_on arch: :x86_64",
      "end",
      "",
    ].join("\n");
    const updated = updateCask(single, { kind: "appimage", version: "0.1.30", sha256: { amd64: HASH_B } });
    assert.match(updated, /^ {2}version "0\.1\.30"$/m);
    assert.match(updated, new RegExp(`sha256 "${HASH_B}"`));
    assert.throws(
      () => updateCask(single, { kind: "appimage", version: "0.1.30", sha256: { arm64: HASH_B } }),
      /requires the amd64 checksum/,
    );
  });

  it("writes atomically and leaves no temporary file", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-cask-"));
    try {
      const file = path.join(dir, "demo.rb");
      fs.writeFileSync(file, source);
      writeCask(file, { kind: "appimage", version: "9.9.9", sha256: { amd64: HASH_A, arm64: HASH_B } });
      assert.match(fs.readFileSync(file, "utf8"), /version "9\.9\.9"/);
      assert.equal(fs.statSync(file).mode & 0o777, 0o644, "a cask must stay repository-readable");
      assert.deepEqual(fs.readdirSync(dir), ["demo.rb"]);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});

describe("checkCask", () => {
  it("accepts every real cask", () => {
    for (const app of listApps()) {
      const descriptor = loadDescriptor(app);
      const problems = checkCask(descriptor, fs.readFileSync(caskPath(descriptor.cask), "utf8"));
      assert.deepEqual(problems, [], `${app}: ${problems.join("; ")}`);
    }
  });

  it("ignores a commented-out checksum and rejects an arch mapping on a single-arch cask", () => {
    const single = loadAppImageDescriptor("opencode-desktop");
    const singleSource = fs.readFileSync(caskPath(single.cask), "utf8");
    const commented = `${singleSource}\n  # arm64_linux: "${HASH_A}"\n`;
    assert.deepEqual(checkCask(single, commented), []);

    const mapped = `${singleSource}\n  arch intel: "x86_64"\n`;
    assert.match(checkCask(single, mapped).join("; "), /must not define an arch mapping/);
  });

  it("reports descriptor drift", () => {
    const descriptor = loadAppImageDescriptor("vscode");
    const source = fs.readFileSync(caskPath(descriptor.cask), "utf8");

    const iconDrift = checkCask({ ...descriptor, icon: { ...descriptor.icon, size: "999x999" } }, source);
    assert.equal(iconDrift.length, 2, iconDrift.join("; "));
    assert.match(iconDrift.join("; "), /does not install the icon/);

    const urlDrift = checkCask({ ...descriptor, sourceRepo: "someone/else" }, source);
    assert.match(urlDrift.join("; "), /url does not match/);

    const binaryDrift = checkCask({ ...descriptor, binaryTargets: ["code-tunnel"] }, source);
    assert.match(binaryDrift.join("; "), /missing binary target "code-tunnel"/);

    const tagDrift = checkCask({ ...descriptor, tagPrefix: "other-v" }, source);
    assert.match(tagDrift.join("; "), /livecheck does not match/);

    const broken = source.replace("depends_on :linux", "depends_on :macos");
    assert.match(checkCask(descriptor, broken).join("; "), /missing depends_on :linux/);

    const nameDrift = checkCask({ ...descriptor, appName: "Other Name" }, source);
    assert.match(nameDrift.join("; "), /cask name does not match appName/);

    const displayNameDrift = checkCask({ ...descriptor, displayName: "Other Name" }, source);
    assert.match(displayNameDrift.join("; "), /desktop entry Name does not match/);

    const commentDrift = checkCask({ ...descriptor, comment: "Other comment" }, source);
    assert.match(commentDrift.join("; "), /desktop entry Comment does not match/);
  });

  it("checks a payload-owned desktop entry instead of a generated one", () => {
    const zed = loadAppImageDescriptor("zed");
    const source = fs.readFileSync(caskPath(zed.cask), "utf8");
    assert.deepEqual(checkCask(zed, source), []);

    const unpatched = source.replace("^Exec=zed", "^Exec=other");
    assert.match(checkCask(zed, unpatched).join("; "), /does not rewrite Exec=zed/);

    const noCopy = source.replace(
      'copy "squashfs-root/share/applications/dev.zed.Zed.desktop"',
      'copy "squashfs-root/other.desktop"',
    );
    assert.match(checkCask(zed, noCopy).join("; "), /does not install .*dev\.zed\.Zed\.desktop/);

    // A descriptor that asks for a payload entry still rejects a cask that
    // writes its own: the two install paths must not both run.
    const other = loadAppImageDescriptor("opencode-desktop");
    const otherSource = fs.readFileSync(caskPath(other.cask), "utf8");
    const borrowed = checkCask(
      { ...other, caskDesktopEntry: { from: "share/applications/dev.zed.Zed.desktop", exec: "Exec=zed" } },
      otherSource,
    );
    assert.match(borrowed.join("; "), /does not read squashfs-root\/share\/applications/);
    assert.match(borrowed.join("; "), /must not also write a generated desktop entry/);
  });

  it("checks an svg icon at its scalable hicolor path", () => {
    const descriptor = loadAppImageDescriptor("vscode");
    const source = fs.readFileSync(caskPath(descriptor.cask), "utf8");
    const svgIcon = {
      ...descriptor,
      icon: { source: "usr/share/icons/hicolor/scalable/apps/vscode.svg", size: "scalable" },
    };
    const problems = checkCask(svgIcon, source);
    assert.match(problems.join("; "), /scalable\/apps\/vscode\.svg/);
  });
});

function zapPaths(source: string): string[] {
  const block = source.match(/^ {2}zap trash: \[\n([\s\S]*?)^ {2}\]$/m)?.[1];
  assert.ok(block, "cask has no zap trash block");
  const paths: string[] = [];
  for (const match of block.matchAll(/^ {4}"([^"]+)",$/gm)) {
    if (match[1] !== undefined) paths.push(match[1]);
  }
  return paths;
}

describe("zap", () => {
  it("never removes state a bundled binary shares with a standalone install", () => {
    const shared = [
      "~/.opencode",
      "~/.config/opencode",
      "~/.local/share/opencode",
      "~/.local/state/opencode",
      "~/.cache/opencode",
      "~/.pi",
    ];
    for (const app of listApps("appimage")) {
      const descriptor = loadDescriptor(app);
      const paths = zapPaths(fs.readFileSync(caskPath(descriptor.cask), "utf8"));
      for (const path of shared) {
        assert.ok(
          !paths.some((entry) => entry === path || entry.startsWith(`${path}/`)),
          `${app} zaps ${path}`,
        );
      }
    }
  });

  it("removes OpenCode Rune's profile but not OpenCode Desktop's", () => {
    const descriptor = loadAppImageDescriptor("opencode-desktop");
    const paths = zapPaths(fs.readFileSync(caskPath(descriptor.cask), "utf8"));
    for (const path of [
      "~/.cache/rune-opencode",
      "~/.config/rune-opencode",
      "~/.local/share/rune-opencode",
      "~/.local/state/rune-opencode",
    ]) {
      assert.ok(paths.includes(path), `${descriptor.cask} does not zap ${path}`);
    }
    assert.ok(
      !paths.some((path) => path.startsWith("~/.cache/ai.opencode.desktop") ||
        path.startsWith("~/.config/ai.opencode.desktop") ||
        path.startsWith("~/.local/share/ai.opencode.desktop")),
      "OpenCode Desktop's profile is another app's",
    );
  });
});
