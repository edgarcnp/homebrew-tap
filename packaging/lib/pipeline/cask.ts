// The one place that reads or writes a cask file (Casks/*.rb). `checkCask` ties
// each cask to its app descriptor, so the publish pipeline and CI agree.

import * as fs from "node:fs";
import * as path from "node:path";
import { githubDownloadBase } from "../advisories/github-api.ts";
import { APPIMAGE_ARCH, BREW_ARCH, resolveBrewArch, type Architecture } from "../core/architecture.ts";
import { assertSha256Hex, fail } from "../core/guards.ts";
import { writeFileAtomic } from "../core/http.ts";
import type { AppDescriptor, AppImageDescriptor, FontDescriptor } from "../descriptor/app.ts";
import { launcherId } from "./render.ts";

// What a cask pins. An AppImage cask names its architectures; a font cask pins
// one archive, which is the same on every architecture, so it carries one
// digest and no `depends_on arch`.
export type CaskState =
  | {
    kind: "appimage";
    version: string;
    // Architecture -> pinned SHA-256 (single-arch casks carry one entry).
    sha256: Partial<Record<Architecture, string>>;
  }
  | { kind: "font"; version: string; sha256: string };

const VERSION_STANZA = /^[ \t]*version "([^"]*)"/gm;
const ARM64_SHA256 = /^[ \t]*(?:sha256[ \t]+)?arm64_linux:[ \t]*"([0-9a-f]{64})"/gm;
const X86_64_SHA256 = /^[ \t]*(?:sha256[ \t]+)?x86_64_linux:[ \t]*"([0-9a-f]{64})"/gm;
const SINGLE_SHA256 = /^[ \t]*sha256 "([0-9a-f]{64})"/gm;
const DEPENDS_ARCH = /depends_on arch: :(x86_64|arm64)/g;

function isDualArch(architectures: readonly Architecture[]): boolean {
  return architectures.length === 2 && architectures.includes("amd64") && architectures.includes("arm64");
}

// The installed icon keeps the payload icon's extension: a WxH icon is a
// raster file, a scalable one an SVG. A dotless source keeps the historical
// png name.
function iconExtension(descriptor: AppImageDescriptor): string {
  const extension = path.extname(descriptor.icon.source);
  return extension === "" ? ".png" : extension;
}

function singleArch(architectures: readonly Architecture[]): Architecture {
  if (architectures.length !== 1 || architectures[0] === undefined) {
    fail(`expected a single architecture, got [${architectures.join(", ")}]`);
  }
  return architectures[0];
}

function exactlyOne(source: string, pattern: RegExp, label: string): string {
  const matches = [...source.matchAll(pattern)];
  if (matches.length !== 1) {
    fail(`cask must contain exactly one ${label} (found ${matches.length})`);
  }
  const value = matches[0]?.[1];
  if (value === undefined) fail(`cask ${label} has no captured value`);
  return value;
}

export function readCask(source: string): CaskState {
  const version = exactlyOne(source, VERSION_STANZA, "version stanza");
  if (version === "") fail("cask version is empty");
  const arm64Count = [...source.matchAll(ARM64_SHA256)].length;
  const x86Count = [...source.matchAll(X86_64_SHA256)].length;
  const singleMatches = [...source.matchAll(SINGLE_SHA256)];
  if (arm64Count === 1 && x86Count === 1 && singleMatches.length === 0) {
    const arm64 = exactlyOne(source, ARM64_SHA256, "arm64_linux sha256");
    const x86_64 = exactlyOne(source, X86_64_SHA256, "x86_64_linux sha256");
    return {
      kind: "appimage",
      version,
      sha256: {
        arm64: assertSha256Hex(arm64, "arm64 sha256"),
        amd64: assertSha256Hex(x86_64, "x86_64 sha256"),
      },
    };
  }
  if (arm64Count === 0 && x86Count === 0 && singleMatches.length === 1) {
    const hash = assertSha256Hex(singleMatches[0]?.[1] ?? fail("cask single sha256 has no captured value"), "sha256");
    const archMatches = [...source.matchAll(DEPENDS_ARCH)];
    // No arch guard: the pinned archive is the artifact on every architecture,
    // which is what a font cask installs.
    if (archMatches.length === 0) return { kind: "font", version, sha256: hash };
    if (archMatches.length !== 1) {
      fail(`single-arch cask must contain exactly one depends_on arch (found ${archMatches.length})`);
    }
    const architecture = resolveBrewArch(archMatches[0]?.[1] ?? "");
    const appimageArch = APPIMAGE_ARCH[architecture];
    if (!source.includes(`-${appimageArch}.AppImage`)) {
      fail(`single-arch cask URL does not contain -${appimageArch}.AppImage`);
    }
    const sha256: Partial<Record<Architecture, string>> = {};
    sha256[architecture] = hash;
    return { kind: "appimage", version, sha256 };
  }
  fail(
    `cask must pin either both arch checksums (arm64_linux + x86_64_linux) or one single sha256 (found arm64=${arm64Count}, x86_64=${x86Count}, single=${singleMatches.length})`,
  );
}

export function readCaskFile(caskFile: string): CaskState {
  return readCask(fs.readFileSync(caskFile, "utf8"));
}

function replaceOnce(
  source: string,
  pattern: RegExp,
  replacer: (...groups: string[]) => string,
  label: string,
): string {
  if ([...source.matchAll(pattern)].length !== 1) {
    fail(`cask must contain exactly one ${label} to update`);
  }
  return source.replace(pattern, (_match, ...groups: string[]) => replacer(...groups));
}

// Rewrites the version and checksums in place, preserving spacing. Each pattern
// must match once, so a restructured cask fails loudly instead of half-updating.
export function updateCask(source: string, state: CaskState): string {
  const version = assertVersionLine(state.version);
  const arm64Count = [...source.matchAll(ARM64_SHA256)].length;
  const x86Count = [...source.matchAll(X86_64_SHA256)].length;
  const singleCount = [...source.matchAll(SINGLE_SHA256)].length;
  let updated = replaceOnce(
    source,
    /^([ \t]*)version "[^"]*"/gm,
    (indent = "") => `${indent}version "${version}"`,
    "version stanza",
  );
  if (state.kind === "font") {
    if (arm64Count !== 0 || x86Count !== 0 || singleCount !== 1) {
      fail(
        `font cask update requires exactly one sha256 and no per-arch checksum ` +
          `(found arm64=${arm64Count}, x86_64=${x86Count}, single=${singleCount})`,
      );
    }
    const normalized = assertSha256Hex(state.sha256, "sha256");
    return replaceOnce(
      updated,
      /^([ \t]*sha256 ")[0-9a-f]{64}(")/gm,
      (indent = "", suffix = "") => `${indent}${normalized}${suffix}`,
      "single sha256",
    );
  }
  if (arm64Count === 1 && x86Count === 1 && singleCount === 0) {
    if (state.sha256.arm64 === undefined || state.sha256.amd64 === undefined) {
      fail("dual-arch cask update requires both arm64 and amd64 checksums");
    }
    const arm64 = assertSha256Hex(state.sha256.arm64, "arm64 sha256");
    const x86_64 = assertSha256Hex(state.sha256.amd64, "x86_64 sha256");
    updated = replaceOnce(
      updated,
      /(arm64_linux:[ \t]*)"[0-9a-f]{64}"/g,
      (prefix = "") => `${prefix}"${arm64}"`,
      "arm64_linux sha256",
    );
    updated = replaceOnce(
      updated,
      /(x86_64_linux:[ \t]*)"[0-9a-f]{64}"/g,
      (prefix = "") => `${prefix}"${x86_64}"`,
      "x86_64_linux sha256",
    );
    return updated;
  }
  if (arm64Count === 0 && x86Count === 0 && singleCount === 1) {
    const archMatches = [...updated.matchAll(DEPENDS_ARCH)];
    if (archMatches.length !== 1) fail("single-arch cask must contain exactly one depends_on arch");
    const architecture = resolveBrewArch(archMatches[0]?.[1] ?? "");
    const hash = state.sha256[architecture];
    if (hash === undefined) fail(`single-arch cask update requires the ${architecture} checksum`);
    const other: Architecture = architecture === "amd64" ? "arm64" : "amd64";
    if (state.sha256[other] !== undefined) {
      fail(`single-arch (${architecture}) cask update must not carry the ${other} checksum`);
    }
    const normalized = assertSha256Hex(hash, `${architecture} sha256`);
    updated = replaceOnce(
      updated,
      /^([ \t]*sha256 ")[0-9a-f]{64}(")/gm,
      (indent = "", suffix = "") => `${indent}${normalized}${suffix}`,
      "single sha256",
    );
    return updated;
  }
  fail(
    `cask must pin either both arch checksums (arm64_linux + x86_64_linux) or one single sha256 (found arm64=${arm64Count}, x86_64=${x86Count}, single=${singleCount})`,
  );
}

function assertVersionLine(version: string): string {
  if (version === "" || /["\\\r\n]/.test(version)) fail(`Unsafe cask version: ${version}`);
  return version;
}

export function writeCask(caskFile: string, state: CaskState): void {
  const source = fs.readFileSync(caskFile, "utf8");
  // A cask is repository content, not a secret: the atomic writer's 0600
  // default would leave the working copy unreadable to other users.
  writeFileAtomic(caskFile, updateCask(source, state), 0o644);
}

export function expectedCaskUrl(descriptor: AppImageDescriptor): string {
  const base =
    `https://github.com/${descriptor.sourceRepo}/releases/download/` +
    `${descriptor.tagPrefix}#{version}/${descriptor.assetPrefix}-#{version}-`;
  if (isDualArch(descriptor.architectures)) return `${base}#{arch}.AppImage`;
  const arch = singleArch(descriptor.architectures);
  return `${base}${APPIMAGE_ARCH[arch]}.AppImage`;
}

export function expectedAppImageAsset(descriptor: AppImageDescriptor): string {
  if (isDualArch(descriptor.architectures)) {
    return `${descriptor.assetPrefix}-#{version}-#{arch}.AppImage`;
  }
  const arch = singleArch(descriptor.architectures);
  return `${descriptor.assetPrefix}-#{version}-${APPIMAGE_ARCH[arch]}.AppImage`;
}

// The upstream release download a font cask points at: one archive per
// version, the same file on every architecture. A font archive name rarely
// carries the version, so the release tag in the path is the pin.
export function expectedFontUrl(descriptor: FontDescriptor): string {
  const template = descriptor.artifact.assetNameTemplate.split("{version}").join("#{version}");
  return `${githubDownloadBase(descriptor.artifact.repository)}/` +
    `${descriptor.artifact.tagPrefix}#{version}/${template}`;
}

// A font cask installs the archive's entries with `font` stanzas and nothing
// else: no AppImage, no PATH binary, no desktop entry and no arch guard.
function checkFontCask(descriptor: FontDescriptor, source: string): string[] {
  const problems: string[] = [];
  const require = (condition: boolean, message: string): void => {
    if (!condition) problems.push(message);
  };

  require(source.includes(`cask "${descriptor.cask}" do`), "cask token does not match the file");

  const versionMatches = [...source.matchAll(VERSION_STANZA)];
  require(versionMatches.length === 1, `expected one version stanza, found ${versionMatches.length}`);

  const single = [...source.matchAll(SINGLE_SHA256)];
  require(single.length === 1, `expected one single sha256, found ${single.length}`);
  require([...source.matchAll(ARM64_SHA256)].length === 0, "arch-independent cask must not pin arm64_linux");
  require([...source.matchAll(X86_64_SHA256)].length === 0, "arch-independent cask must not pin x86_64_linux");
  require([...source.matchAll(DEPENDS_ARCH)].length === 0, "arch-independent cask must not depend on an arch");

  const expectedUrl = expectedFontUrl(descriptor);
  require(source.includes(`url "${expectedUrl}"`), `url does not match ${expectedUrl}`);
  require(source.includes(`name "${descriptor.appName}"`), `cask name does not match appName "${descriptor.appName}"`);
  require(
    source.includes(`homepage "${descriptor.homepage}"`),
    `homepage does not match "${descriptor.homepage}"`,
  );

  for (const file of descriptor.payload.files) {
    require(source.includes(`font "${file}"`), `missing font stanza "${file}"`);
  }

  require(!/[ \t]app_image "/.test(source), "font cask must not install an AppImage");
  require(!/[ \t]binary "/.test(source), "font cask must not expose a PATH binary");
  require(source.includes("depends_on :linux"), "missing depends_on :linux");

  // The channel is the reminder, so it is asserted instead of described: a
  // prerelease pin explains itself in a caveat and silences livecheck, which
  // would otherwise propose the older stable release; a stable pin does the
  // opposite, so flipping the descriptor without the cask fails here.
  const skipsLivecheck = /livecheck do[ \t]*\n[ \t]*skip /.test(source);
  if (descriptor.channel === "prerelease") {
    require(source.includes("caveats"), "prerelease cask must explain the pin in a caveats block");
    require(skipsLivecheck, "prerelease cask must skip livecheck");
  } else {
    require(!source.includes("caveats"), "stable cask must not carry the prerelease caveats");
    require(!skipsLivecheck, "stable cask must not skip livecheck");
    require(source.includes("livecheck do"), "missing livecheck for the stable channel");
  }

  return problems;
}

// Problems (empty when consistent) tying a cask to its descriptor.
export function checkCask(descriptor: AppDescriptor, source: string): string[] {
  return descriptor.kind === "font" ? checkFontCask(descriptor, source) : checkAppImageCask(descriptor, source);
}

// The AppImage agreement: the image artifact, its PATH binary, the generated
// desktop entry and the arch pin all come from the descriptor.
function checkAppImageCask(descriptor: AppImageDescriptor, source: string): string[] {
  const problems: string[] = [];
  const require = (condition: boolean, message: string): void => {
    if (!condition) problems.push(message);
  };

  require(source.includes(`cask "${descriptor.cask}" do`), "cask token does not match the file");

  const versionMatches = [...source.matchAll(VERSION_STANZA)];
  require(versionMatches.length === 1, `expected one version stanza, found ${versionMatches.length}`);

  const arm64 = [...source.matchAll(ARM64_SHA256)];
  const x86_64 = [...source.matchAll(X86_64_SHA256)];
  const single = [...source.matchAll(SINGLE_SHA256)];
  if (isDualArch(descriptor.architectures)) {
    require(arm64.length === 1, `expected one arm64_linux sha256, found ${arm64.length}`);
    require(x86_64.length === 1, `expected one x86_64_linux sha256, found ${x86_64.length}`);
    require(single.length === 0, `dual-arch cask must not carry a single sha256 (found ${single.length})`);
    const archMapping = `arch arm: "${APPIMAGE_ARCH.arm64}", intel: "${APPIMAGE_ARCH.amd64}"`;
    require(source.includes(archMapping), `missing arch mapping: ${archMapping}`);
  } else {
    const arch = singleArch(descriptor.architectures);
    const brewArch = BREW_ARCH[arch];
    require(arm64.length === 0, `single-arch cask must not carry arm64_linux sha256 (found ${arm64.length})`);
    require(x86_64.length === 0, `single-arch cask must not carry x86_64_linux sha256 (found ${x86_64.length})`);
    require(single.length === 1, `expected one single sha256, found ${single.length}`);
    require(source.includes(`depends_on arch: :${brewArch}`), `missing depends_on arch: :${brewArch}`);
    require(
      !source.includes('arch arm: "aarch64"') && !source.includes('arch intel: "x86_64"'),
      "single-arch cask must not define an arch mapping",
    );
  }

  const expectedUrl = expectedCaskUrl(descriptor);
  require(source.includes(`url "${expectedUrl}"`), `url does not match ${expectedUrl}`);
  require(source.includes(`^${descriptor.tagPrefix}`), "livecheck does not match the tag prefix");

  const asset = expectedAppImageAsset(descriptor);
  require(source.includes(`app_image "${asset}"`), `missing app_image "${asset}"`);
  for (const target of descriptor.binaryTargets) {
    require(source.includes(`target: "${target}"`), `missing binary target "${target}"`);
  }

  require(source.includes("depends_on :linux"), "missing depends_on :linux");
  require(source.includes("auto_updates false"), "missing auto_updates false");
  require(source.includes("postflight_steps do"), "missing postflight_steps");

  // The desktop entry and icon are named by desktopId when the app needs a
  // launcher name of its own, else by the cask token.
  const launcher = launcherId(descriptor);
  const iconTarget = `.local/share/icons/hicolor/${descriptor.icon.size}/apps/${launcher}${iconExtension(descriptor)}`;
  require(source.includes(iconTarget), `postflight does not install the icon to ${iconTarget}`);
  require(source.includes(`~/${iconTarget}`), `zap does not remove ~/${iconTarget}`);

  // The cask repeats descriptor-derived strings a standalone file cannot
  // import; assert them so a displayName/comment change cannot drift out.
  require(
    source.includes(`name "${descriptor.appName}"`),
    `cask name does not match appName "${descriptor.appName}"`,
  );

  const caskDesktopEntry = descriptor.caskDesktopEntry;
  if (caskDesktopEntry === undefined) {
    const desktopTarget = `.local/share/applications/${launcher}.desktop`;
    require(source.includes(`write_file "${desktopTarget}"`), `postflight does not write ${desktopTarget}`);
    require(source.includes(`~/${desktopTarget}`), `zap does not remove ~/${desktopTarget}`);
    require(
      source.includes(`Name=${descriptor.displayName}`),
      `desktop entry Name does not match displayName "${descriptor.displayName}"`,
    );
    require(
      source.includes(`Comment=${descriptor.comment}`),
      `desktop entry Comment does not match comment "${descriptor.comment}"`,
    );
    require(
      source.includes(`Icon=${launcher}`),
      `desktop entry Icon does not match "${launcher}"`,
    );
    // A renamed launcher leaves the entry under the cask token behind: earlier
    // casks wrote it, and an image packed before the rename still installs it
    // through app_image, so the upgrade would end on two launchers.
    if (launcher !== descriptor.cask) {
      const legacy = `.local/share/applications/${descriptor.cask}.desktop`;
      require(
        source.includes(`remove "${legacy}", base: :home`),
        `postflight does not remove the pre-rename entry ${legacy}`,
      );
    }
  } else {
    // The payload owns the entry text (Name, Comment and Icon come from
    // upstream), so the cask patches that file and installs it. The extraction
    // directory is the cask's business; the payload path is the descriptor's.
    const entryName = caskDesktopEntry.from.slice(caskDesktopEntry.from.lastIndexOf("/") + 1);
    const desktopTarget = `.local/share/applications/${entryName}`;
    const entryPattern = caskDesktopEntry.from.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    // The rewrite mechanism is the cask's choice; the payload path and the
    // descriptor's Exec line are the contract.
    require(
      source.includes(`squashfs-root/${caskDesktopEntry.from}`),
      `postflight does not read squashfs-root/${caskDesktopEntry.from}`,
    );
    require(
      source.includes(`^${caskDesktopEntry.exec}`),
      `postflight does not rewrite ${caskDesktopEntry.exec}`,
    );
    require(
      new RegExp(`copy "[^"]*squashfs-root/${entryPattern}"`).test(source),
      `postflight does not install squashfs-root/${caskDesktopEntry.from}`,
    );
    require(source.includes(`"${desktopTarget}"`), `postflight does not install ${desktopTarget}`);
    require(source.includes(`~/${desktopTarget}`), `zap does not remove ~/${desktopTarget}`);
    require(
      !source.includes('write_file ".local/share/applications/'),
      "cask must not also write a generated desktop entry",
    );
  }

  return problems;
}
