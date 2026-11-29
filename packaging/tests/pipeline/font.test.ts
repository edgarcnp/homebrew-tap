import assert from "node:assert/strict";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { describe, it } from "node:test";
import { resolveWithGithubRelease } from "../../lib/advisories/github-release.ts";
import { descriptorJsonSchema } from "../../lib/descriptor/schema.ts";
import {
  listApps,
  loadAppImageDescriptor,
  loadDescriptor,
  validateDescriptor,
} from "../../lib/descriptor/index.ts";
import { caskPath, descriptorPath } from "../../lib/core/paths.ts";
import type { FontDescriptor } from "../../lib/descriptor/app.ts";
import { checkCask, expectedFontUrl, readCask, updateCask } from "../../lib/pipeline/cask.ts";

const HASH = "c".repeat(64);
const FONT_APP = "font-maple-mono-normal-nl-nf-mono";

// The real app's descriptor, read from disk so the fixture below stays honest:
// a font descriptor names a release archive and the entries the cask installs.
// It lives under packaging/fonts, which is the kind's own directory.
function fontDoc(app: string): Record<string, unknown> {
  return JSON.parse(
    fs.readFileSync(descriptorPath(app, "fonts"), "utf8"),
  ) as Record<string, unknown>;
}

function mutated(app: string, mutate: (copy: Record<string, unknown>) => void): Record<string, unknown> {
  const copy = structuredClone(fontDoc(app));
  mutate(copy);
  return copy;
}

function validate(raw: unknown): FontDescriptor {
  const descriptor = validateDescriptor(raw, FONT_APP, "fonts");
  assert.equal(descriptor.kind, "font");
  if (descriptor.kind !== "font") throw new Error("expected a font descriptor");
  return descriptor;
}

describe("font descriptor", () => {
  it("loads the real font app and defaults its channel to stable", () => {
    const descriptor = validate(fontDoc(FONT_APP));
    assert.equal(descriptor.id, FONT_APP);
    assert.equal(descriptor.cask, FONT_APP);
    assert.equal(descriptor.payload.kind, "font-files");
    assert.ok(descriptor.payload.files.length > 0);
    assert.ok(["stable", "prerelease"].includes(descriptor.channel));
    // Nothing an AppImage app declares leaks into the font document.
    for (const key of ["buildCommand", "sourceDir", "assetPrefix", "icon", "updater", "payload.trees"]) {
      assert.equal(key.includes(".") ? undefined : (descriptor as unknown as Record<string, unknown>)[key], undefined);
    }
  });

  it("rejects an AppImage-only field on a font descriptor", () => {
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { copy["buildCommand"] = "./build.sh"; })),
      /buildCommand is not a known field/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { copy["icon"] = { source: "a.png", size: "512x512" }; })),
      /icon is not a known field/,
    );
  });

  it("rejects a payload or artifact kind a font cannot have", () => {
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { (copy["payload"] as Record<string, unknown>)["kind"] = "deb-tree"; })),
      /Unknown payload kind: deb-tree/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { (copy["artifact"] as Record<string, unknown>)["kind"] = "avakot"; })),
      /Unknown artifact kind: avakot/,
    );
  });

  it("requires a zip archive with a fixed name and no architecture", () => {
    const artifact = (copy: Record<string, unknown>): Record<string, unknown> =>
      copy["artifact"] as Record<string, unknown>;
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { artifact(copy)["assetNameTemplate"] = "fonts.tar.gz"; })),
      /must be a \.zip archive/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { artifact(copy)["assetNameTemplate"] = "fonts-{arch}.zip"; })),
      /must not name an architecture/,
    );
    // A fixed asset name is the normal font case: the archive is not
    // version-stamped, so the release tag is what pins it.
    const fixed = mutated(FONT_APP, (copy) => { artifact(copy)["assetNameTemplate"] = "MapleMono-static.zip"; });
    assert.equal(validate(fixed).artifact.assetNameTemplate, "MapleMono-static.zip");
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { artifact(copy)["tagPrefix"] = ""; })),
      /tagPrefix/,
    );
  });

  it("accepts only font files, once each, as payload entries", () => {
    const files = (copy: Record<string, unknown>): unknown[] =>
      (copy["payload"] as Record<string, unknown>)["files"] as unknown[];
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { files(copy).push("LICENSE.txt"); })),
      /is not a font file: LICENSE\.txt/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { files(copy).push("fonts/Otro.ttf"); })),
      /payload\.files\.\d+: must be a top-level payload entry name/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { files(copy).push(files(copy)[0]); })),
      /duplicates/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { (copy["payload"] as Record<string, unknown>)["files"] = []; })),
      /payload\.files: Too small/,
    );
  });

  it("keeps the identity rule and rejects an unknown channel", () => {
    assert.throws(
      () => validateDescriptor(mutated(FONT_APP, (copy) => { copy["cask"] = "other"; }), FONT_APP, "fonts"),
      /must equal cask/,
    );
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { copy["channel"] = "nightly"; })),
      /channel: Invalid option/,
    );
    // The kinds are disjoint: a font document read as an AppImage one is
    // missing every build input, so the shape rejects it.
    assert.throws(
      () => validateDescriptor({ ...fontDoc(FONT_APP), kind: "appimage" }, FONT_APP, "fonts"),
      /displayName/,
    );
  });

  it("belongs under packaging/fonts and refuses the app directory", () => {
    // The directory is the kind, so a descriptor in the wrong root is refused
    // before any consumer reads it: a font in apps/ would reach the build
    // matrix, an AppImage app in fonts/ would ship as a font.
    assert.throws(
      () => validateDescriptor(fontDoc(FONT_APP), FONT_APP, "apps"),
      /declares kind "font", which belongs under packaging\/fonts/,
    );
    const appImageDoc = JSON.parse(fs.readFileSync(descriptorPath("vscode"), "utf8")) as Record<string, unknown>;
    assert.throws(
      () => validateDescriptor(appImageDoc, "vscode", "fonts"),
      /declares kind "appimage", which belongs under packaging\/apps/,
    );
  });

  it("names the file the descriptor lives in", () => {
    assert.throws(
      () => validate(mutated(FONT_APP, (copy) => { (copy["artifact"] as Record<string, unknown>)["tagPrefix"] = ""; })),
      /fonts\/font-maple-mono-normal-nl-nf-mono\/app\.json\.artifact\.tagPrefix/,
    );
  });

  it("describes both kinds in the editor schema", () => {
    const schema = descriptorJsonSchema() as {
      oneOf?: Array<{ properties?: Record<string, unknown> }>;
    };
    const fontBranch = schema.oneOf?.find((branch) => branch.properties?.["homepage"] !== undefined);
    assert.ok(fontBranch, "the font branch must be described");
    assert.ok(fontBranch.properties?.["channel"], "the schema names the channel field");
    assert.equal(fontBranch.properties?.["buildCommand"], undefined);
  });
});

describe("font apps in the app list", () => {
  it("filters by kind and refuses a build for a font app", () => {
    assert.ok(listApps("appimage").includes("vscode"));
    assert.ok(!listApps("appimage").includes(FONT_APP));
    assert.deepEqual(listApps("font"), [FONT_APP]);
    assert.ok(listApps().includes(FONT_APP), "the unfiltered list keeps every app");

    assert.equal(loadDescriptor(FONT_APP).kind, "font");
    assert.throws(() => loadAppImageDescriptor(FONT_APP), /is a font app/);
    assert.equal(loadAppImageDescriptor("vscode").kind, "appimage");
  });
});

describe("font cask", () => {
  const descriptor = (): FontDescriptor => validate(fontDoc(FONT_APP));
  // A cask as the maintainer writes it: one archive, one digest, one stanza per
  // file, and the channel's caveat or livecheck.
  function caskSource(overrides: { version?: string; channel?: "stable" | "prerelease" } = {}): string {
    const font = descriptor();
    const version = overrides.version ?? "8.0-beta.4";
    const lines = [
      `cask "${font.cask}" do`,
      `  version "${version}"`,
      `  sha256 "${HASH}"`,
      "",
      `  url "${expectedFontUrl(font).replace("#{version}", version)}"`,
      `  name "${font.appName}"`,
      `  homepage "${font.homepage}"`,
      "",
    ];
    if ((overrides.channel ?? font.channel) === "prerelease") {
      lines.push("  livecheck do", "    skip \"pinned to the upstream prerelease\"", "  end", "");
    } else {
      lines.push("  livecheck do", "    url :homepage", "  end", "");
    }
    for (const file of font.payload.files) lines.push(`  font "${file}"`);
    lines.push("", "  depends_on :linux");
    if ((overrides.channel ?? font.channel) === "prerelease") {
      lines.push("", "  caveats <<~EOS", "    Pinned to the upstream prerelease.", "  EOS");
    }
    lines.push("end", "");
    return lines.join("\n");
  }

  it("reads and rewrites the pin without touching anything else", () => {
    const source = caskSource();
    const state = readCask(source);
    assert.equal(state.kind, "font");
    assert.equal(state.version, "8.0-beta.4");
    assert.equal(state.kind === "font" ? state.sha256 : undefined, HASH);

    const updated = updateCask(source, { kind: "font", version: "8.0", sha256: "d".repeat(64) });
    assert.equal(updated.split("\n").length, source.split("\n").length);
    assert.match(updated, /^ {2}version "8\.0"$/m);
    assert.match(updated, new RegExp(`^ {2}sha256 "d{64}"$`, "m"));
    assert.match(updated, new RegExp(`font "${descriptor().payload.files[0]}"`));
  });

  it("refuses an arch pin in an arch-independent cask update", () => {
    const appimageCask = ['cask "demo" do', '  version "1.0.0"', `  sha256 arm64_linux:  "${HASH}",`];
    assert.throws(
      () => updateCask(appimageCask.join("\n"), { kind: "font", version: "2.0", sha256: HASH }),
      /font cask update requires exactly one sha256 and no per-arch checksum/,
    );
  });

  it("accepts the real cask and reports every kind of drift", () => {
    const font = descriptor();
    const source = fs.readFileSync(caskPath(font.cask), "utf8");
    assert.deepEqual(checkCask(font, source), []);

    const missingStanza = source.replace(`  font "${font.payload.files[0]}"`, "");
    assert.match(checkCask(font, missingStanza).join("; "), /missing font stanza/);

    const urlDrift = checkCask({ ...font, homepage: "https://example.com/" }, source);
    assert.match(urlDrift.join("; "), /homepage does not match/);

    const nameDrift = checkCask({ ...font, appName: "Other" }, source);
    assert.match(nameDrift.join("; "), /cask name does not match appName/);

    const archived = checkCask(
      { ...font, artifact: { ...font.artifact, assetNameTemplate: "Other.zip" } },
      source,
    );
    assert.match(archived.join("; "), /url does not match/);

    const withImage = `${source}\n  app_image "x.AppImage"\n`;
    assert.match(checkCask(font, withImage).join("; "), /must not install an AppImage/);

    const withArch = `${source}\n  depends_on arch: :x86_64\n`;
    assert.match(checkCask(font, withArch).join("; "), /must not depend on an arch/);
  });

  it("keeps the channel reminder and the cask in step", () => {
    const font = descriptor();
    const source = fs.readFileSync(caskPath(font.cask), "utf8");
    // The real app is a prerelease pin: it explains itself and silences
    // livecheck, which would otherwise propose the older stable release.
    assert.equal(font.channel, "prerelease");
    assert.match(source, /caveats/);
    assert.match(source, /livecheck do\s*\n\s*skip /);

    // Flipping the descriptor to stable without the cask fails the check, and
    // so does the reverse.
    const stable = { ...font, channel: "stable" as const };
    assert.match(checkCask(stable, source).join("; "), /stable cask must not carry the prerelease caveats/);
    assert.match(checkCask(stable, source).join("; "), /stable cask must not skip livecheck/);
    const prereleaseCask = caskSource({ channel: "stable" });
    assert.match(
      checkCask(font, prereleaseCask).join("; "),
      /prerelease cask must explain the pin in a caveats block/,
    );
  });

  it("builds the upstream URL from the release tag and the fixed asset", () => {
    const font = descriptor();
    assert.equal(
      expectedFontUrl(font),
      `https://github.com/${font.artifact.repository.replace("https://api.github.com/repos/", "")}` +
        `/releases/download/${font.artifact.tagPrefix}#{version}/${font.artifact.assetNameTemplate}`,
    );
  });
});

describe("resolving a font release", () => {
  // The digest the stub publishes; the cask pins whatever the real release
  // publishes, so the resolver is what keeps a re-pin off the keyboard.
  const DIGEST = "e".repeat(64);
  const SIZE = 22039106;

  function stubRelease(prerelease: boolean): () => void {
    const font = descriptorForTest();
    const originalFetch = globalThis.fetch;
    globalThis.fetch = (async () =>
      new Response(
        JSON.stringify([
          {
            tag_name: `v8.0-beta.4`,
            draft: false,
            prerelease,
            assets: [{ name: font.artifact.assetNameTemplate, digest: `sha256:${DIGEST}`, size: SIZE }],
          },
        ]),
        { status: 200 },
      )) as unknown as typeof fetch;
    return () => {
      globalThis.fetch = originalFetch;
    };
  }

  function descriptorForTest(): FontDescriptor {
    return validate(fontDoc(FONT_APP));
  }

  it("measures the pinned prerelease archive without downloading it", async () => {
    const font = descriptorForTest();
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-font-resolve-"));
    const restore = stubRelease(true);
    try {
      const outcome = await resolveWithGithubRelease(font.artifact, {
        architecture: "amd64",
        allowPrerelease: font.channel === "prerelease",
        requestedVersion: "8.0-beta.4",
        outputDir: dir,
        metadataPath: path.join(dir, "metadata.json"),
        metadataOnly: true,
        token: "",
      });
      assert.equal(outcome.status, "ready");
      if (outcome.status !== "ready") return;
      assert.equal(outcome.metadata.sha256, DIGEST);
      assert.equal(outcome.metadata.size, SIZE);
      assert.equal(outcome.metadata.path, null, "metadata-only downloads nothing");
      assert.match(
        outcome.metadata.repositoryPath,
        /^v8\.0-beta\.4\/MapleMonoNormalNL-NFMono-unhinted\.zip$/,
      );
    } finally {
      restore();
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("does not take a prerelease without the channel asking for one", async () => {
    const font = descriptorForTest();
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-font-resolve-"));
    const restore = stubRelease(true);
    try {
      const outcome = await resolveWithGithubRelease(font.artifact, {
        architecture: "amd64",
        requestedVersion: "8.0-beta.4",
        outputDir: dir,
        metadataPath: path.join(dir, "metadata.json"),
        metadataOnly: true,
        token: "",
      });
      assert.equal(outcome.status, "not-ready");
    } finally {
      restore();
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
