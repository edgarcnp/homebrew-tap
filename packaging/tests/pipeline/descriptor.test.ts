import assert from "node:assert/strict";
import * as fs from "node:fs";
import * as path from "node:path";
import { describe, it } from "node:test";
import {
  descriptorLines,
  listApps,
  loadAppImageDescriptor,
  loadDescriptor,
  resolveApp,
  validateDescriptor,
} from "../../lib/descriptor/index.ts";
import type { AppImageDescriptor } from "../../lib/descriptor/app.ts";
import { descriptorPath } from "../../lib/core/paths.ts";
import { APP_ID } from "../../lib/core/patterns.ts";
import { descriptorJsonSchema } from "../../lib/descriptor/schema.ts";

const APPS = listApps();
// The AppImage-specific assertions below read fields only that kind carries.
const APP_IMAGE_APPS = listApps("appimage");

function rawDescriptor(app: string): Record<string, unknown> {
  return JSON.parse(fs.readFileSync(descriptorPath(app), "utf8")) as Record<string, unknown>;
}

function mutated(app: string, mutate: (copy: Record<string, unknown>) => void): Record<string, unknown> {
  const copy = structuredClone(rawDescriptor(app));
  mutate(copy);
  return copy;
}

// Most assertions below read fields only an AppImage descriptor carries; the
// font kind has its own suite (tests/pipeline/font.test.ts).
function validateAppImage(raw: unknown, expectedId: string): AppImageDescriptor {
  const descriptor = validateDescriptor(raw, expectedId);
  assert.equal(descriptor.kind, "appimage");
  if (descriptor.kind !== "appimage") throw new Error("expected an AppImage descriptor");
  return descriptor;
}

function nested(source: Record<string, unknown>, key: string): Record<string, unknown> {
  return source[key] as Record<string, unknown>;
}

describe("descriptor loading", () => {
  it("lists every app that has a descriptor", () => {
    assert.ok(APPS.length > 0, "expected at least one app");
    assert.deepEqual(APPS, [...APPS].sort(), "app ids must be sorted");
  });

  it("resolves app ids, which are also the cask tokens", () => {
    // Dispatch names apps by id or cask token; validateDescriptor requires the
    // two to be the same string, so both forms resolve directly.
    assert.equal(resolveApp("little-genius"), "little-genius");
    assert.equal(resolveApp("opencode-desktop"), "opencode-desktop");
    assert.equal(resolveApp("gitcomet"), "gitcomet");
    assert.equal(resolveApp("vscode"), "vscode");
    // Every app's id and cask token are one name; an AppImage app also
    // releases under that name, so its asset prefix joins them.
    for (const id of APPS) {
      const descriptor = loadDescriptor(id);
      assert.equal(descriptor.cask, id);
      assert.equal(resolveApp(descriptor.cask), id);
    }
    for (const id of APP_IMAGE_APPS) {
      assert.equal(loadAppImageDescriptor(id).assetPrefix, id);
    }
    assert.equal(resolveApp("nope"), undefined);
  });

  it("loads every AppImage app descriptor", () => {
    for (const app of APP_IMAGE_APPS) {
      const descriptor = loadAppImageDescriptor(app);
      assert.equal(descriptor.id, app);
      assert.ok(descriptor.binaryTargets.length > 0);
      assert.equal(descriptor.sourceDir, `packaging/apps/${app}`);
    }
  });

  it("ships an executable build shim for every app", () => {
    // The build job runs the descriptor's `buildCommand` as `./build.sh`, so a
    // shim committed without its executable bit fails a dispatched build with
    // "Permission denied" before any stage runs. A local run invoking
    // `bash packaging/apps/<app>/build.sh` never touches the bit, which is why
    // the check is here rather than in the pipeline.
    for (const app of APP_IMAGE_APPS) {
      const shim = path.join(path.dirname(descriptorPath(app)), "build.sh");
      assert.ok(fs.statSync(shim).mode & 0o111, `${app}: build.sh is not executable`);
    }
  });

  it("renders the descriptor type as JSON Schema", () => {
    // The schema is generated from AppDescriptorInput, so it cannot drift from
    // the validator the CLI runs. Editors use it for app.json completion; one
    // branch per kind, discriminated by `kind`.
    const schema = descriptorJsonSchema() as {
      oneOf?: Array<{ properties?: Record<string, unknown> }>;
    };
    const branches = schema.oneOf ?? [];
    assert.equal(branches.length, 2, "one branch per descriptor kind");
    for (const branch of branches) {
      assert.ok(branch.properties?.["artifact"], "schema must describe artifact");
      assert.ok(branch.properties["payload"], "schema must describe payload");
      assert.ok(branch.properties["id"], "schema must describe id");
    }
    assert.ok(
      branches.some((branch) => branch.properties?.["buildCommand"] !== undefined),
      "the AppImage branch describes its build inputs",
    );
    assert.ok(
      branches.some((branch) => branch.properties?.["homepage"] !== undefined),
      "the font branch describes the cask stanzas it renders",
    );
  });

  it("rejects unknown apps and missing descriptors", () => {
    assert.throws(() => loadDescriptor("nope"), /Unknown app/);
    assert.throws(() => loadAppImageDescriptor("../etc"), /Invalid app name/);
  });

  it("enforces the API's app-id shape for the id, cask and asset prefix", () => {
    // The API's discovery regex: it skips app directories that do not match,
    // and POST /v1/homebrew/tap/event rejects a record whose `app` does not.
    assert.equal(APP_ID.source, "^[a-z0-9][a-z0-9-]{0,63}$");
    assert.equal(APP_ID.test("a".repeat(64)), true, "64 characters is the cap");
    assert.equal(APP_ID.test("a".repeat(65)), false, "65 characters is too long");
    for (const app of APPS) {
      assert.ok(APP_ID.test(app), `${app} must match the API's app id`);
    }
    assert.throws(() => loadAppImageDescriptor("VSCode"), /Invalid app name/);
    assert.throws(() => loadAppImageDescriptor("opencode_desktop"), /Invalid app name/);
    assert.throws(() => loadAppImageDescriptor(`a${"b".repeat(64)}`), /Invalid app name/);
  });

  it("rejects an app id the API's discovery would skip, even when the directory agrees", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["id"] = "vscode_2";
          }),
          "vscode_2",
        ),
      /\.id: must be a lowercase app id/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["cask"] = "VSCode";
            copy["assetPrefix"] = "VSCode";
          }),
          "vscode",
        ),
      /cask: must be a lowercase app id/,
    );
  });
});

describe("descriptor contents (regression against the previous per-app scripts)", () => {
  it("keeps vscode's JSON asset, tarball staging and updater neutralization", () => {
    const descriptor = loadAppImageDescriptor("vscode");
    assert.equal(descriptor.artifact.kind, "json-asset");
    if (descriptor.artifact.kind === "json-asset") {
      assert.equal(
        descriptor.artifact.url,
        "https://update.code.visualstudio.com/api/update/linux-x64/stable/latest",
      );
      assert.equal(descriptor.artifact.urlField, "url");
      assert.equal(descriptor.artifact.sha256Field, "sha256hash");
      assert.equal(descriptor.artifact.versionField, "productVersion");
      assert.deepEqual(descriptor.artifact.downloadHosts, [
        "update.code.visualstudio.com",
        "vscode.download.prss.microsoft.com",
      ]);
    }
    assert.equal(descriptor.payload.kind, "tarball-tree");
    assert.equal(descriptor.payload.kind === "tarball-tree" ? descriptor.payload.root : "", "VSCode-linux-x64");
    assert.equal(descriptor.payload.kind === "tarball-tree" ? descriptor.payload.target : "", "bin");
    assert.equal(descriptor.icon.size, "1024x1024");
    assert.equal(descriptor.icon.source, "resources/app/resources/linux/code.png");
    assert.equal(descriptor.updater.removeJsonKeys?.keys.join(","), "updateUrl,checksums");
    assert.equal(descriptor.updater.patchEndpoint?.from, "update.code.visualstudio.com");
    assert.equal(descriptor.updater.patchEndpoint?.targets, "all");
    assert.equal(descriptor.updater.patchEndpoint?.binaryReplacement.length, 28);
    assert.equal(descriptor.updater.residualScan?.severity, "error");
  });

  it("keeps opencode-desktop's Rune .deb, share tree and atom watch", () => {
    const descriptor = loadAppImageDescriptor("opencode-desktop");
    assert.equal(descriptor.artifact.kind, "github-release");
    if (descriptor.artifact.kind === "github-release") {
      assert.equal(
        descriptor.artifact.repository,
        "https://api.github.com/repos/anomalyco/opencode-rune",
      );
      assert.equal(descriptor.artifact.tagPrefix, "v");
      assert.equal(
        descriptor.artifact.assetNameTemplate,
        "OpenCode-Rune-{version}-linux-x64.deb",
      );
      assert.equal(descriptor.artifact.packageName, "opencode-rune");
    }
    // The cask token stays opencode-desktop, but Rune builds get their own
    // release prefix so the old Electron line is not in the prune window.
    assert.equal(descriptor.tagPrefix, "opencode-rune-v");
    assert.equal(descriptor.payload.kind, "deb-files");
    assert.deepEqual(
      descriptor.payload.kind === "deb-files" ? descriptor.payload.files : undefined,
      ["usr/bin/opencode-rune"],
    );
    // The Rust binary looks up ../share/opencode-rune from bin/, where the CLI,
    // its version file and the AppArmor profile live; the tree must stay there
    // rather than under bin/, so quick-sharun leaves the CLI host-runnable.
    assert.deepEqual(
      descriptor.payload.kind === "deb-files" ? descriptor.payload.trees : undefined,
      [{ source: "usr/share/opencode-rune", target: "share/opencode-rune" }],
    );
    assert.equal(descriptor.icon.source, "usr/share/icons/hicolor/128x128/apps/opencode-rune.png");
    assert.equal(descriptor.icon.size, "128x128");
    // The app disables its own updater on Linux and ships no app-update.yml;
    // the CEF sidecar still needs the shared namespace hook.
    assert.deepEqual(descriptor.updater, {});
    assert.equal(descriptor.hostHelpers, undefined);
    assert.deepEqual(descriptor.quickSharun, { hooks: ["fix-namespaces.hook"] });
    assert.equal(descriptor.waylandBackend, "auto");
  });

  it("keeps gitcomet's release .deb and its payload icon", () => {
    const descriptor = loadAppImageDescriptor("gitcomet");
    assert.equal(descriptor.artifact.kind, "github-release");
    if (descriptor.artifact.kind === "github-release") {
      assert.equal(descriptor.artifact.repository, "https://api.github.com/repos/Auto-Explore/GitComet");
      assert.equal(descriptor.artifact.tagPrefix, "v");
      assert.equal(descriptor.artifact.assetNameTemplate, "gitcomet_{version}-1_{arch}.deb");
      assert.equal(descriptor.artifact.packageName, "gitcomet");
    }
    assert.equal(descriptor.debloatArgs, "--add-common");
    assert.deepEqual(descriptor.architectures, ["amd64"]);
    assert.equal(descriptor.payload.kind, "deb-files");
    assert.deepEqual(
      descriptor.payload.kind === "deb-files" ? descriptor.payload.files : undefined,
      ["usr/bin/gitcomet"],
    );
    // The .deb carries the icon the tarball never did, so the repo-owned copy
    // this descriptor used with `base: "app"` is gone.
    assert.equal(descriptor.icon.source, "usr/share/icons/hicolor/512x512/apps/gitcomet.png");
    assert.equal(descriptor.icon.size, "512x512");
    assert.equal(descriptor.icon.base, undefined);
    // The upstream check is a read-only toast, so upstream's supported switch
    // (seeded into the AppDir .env) is the whole neutralization: no endpoint to
    // patch, no residual scan and no runtime hook.
    assert.deepEqual(descriptor.updater.env, { GITCOMET_NO_UPDATE_CHECK: "1" });
    assert.equal(descriptor.updater.hook, undefined);
    assert.equal(descriptor.updater.residualScan, undefined);
    assert.deepEqual(descriptor.quickSharun, { hooks: ["fix-namespaces.hook"] });
  });

  it("keeps little-genius' avakot artifact, file list and error-level scan", () => {
    const descriptor = loadAppImageDescriptor("little-genius");
    assert.equal(descriptor.artifact.kind, "avakot");
    assert.deepEqual(descriptor.architectures, ["amd64"]);
    assert.deepEqual(descriptor.binaryTargets, ["little-genius", "lg-linux-compat"]);
    assert.equal(descriptor.payload.kind, "deb-files");
    assert.deepEqual(
      descriptor.payload.kind === "deb-files" ? descriptor.payload.files : [],
      ["usr/bin/little-genius", "usr/bin/lg-linux-compat"],
    );
    assert.equal(descriptor.icon.size, "512x512");
    // The tray indicator is dlopened at runtime; buildPackages installs it and
    // the descriptor names it as a quick-sharun deploy target. The 0.8.10
    // payload links the OpenSSL 3 sonames, which current Arch ships only in
    // core/openssl-3 (its openssl package is version 4).
    assert.deepEqual(descriptor.buildPackages, ["libayatana-appindicator", "openssl-3"]);
    assert.deepEqual(descriptor.quickSharun.libraries, ["/usr/lib/libayatana-appindicator3.so.1"]);
    assert.equal(descriptor.updater.patchEndpoint?.from, "https://api.avakot.org/lg/manifest.json");
    assert.equal(descriptor.updater.patchEndpoint?.binaryReplacement.length, 39);
    assert.equal(descriptor.updater.residualScan?.severity, "error");
    // A Tauri payload on GTK 3: the hook exports the GTK switch, not Electron's
    // or Firefox's.
    assert.equal(descriptor.waylandBackend, "gdk");
  });

  it("keeps wfhelper's AppImage artifact, tree staging and required feed removal", () => {
    const descriptor = loadAppImageDescriptor("wfhelper");
    assert.equal(descriptor.artifact.kind, "github-release");
    assert.equal(
      descriptor.artifact.kind === "github-release" ? descriptor.artifact.assetNameTemplate : "",
      "WFHelper-{version}.AppImage",
    );
    assert.equal(
      descriptor.artifact.kind === "github-release" ? descriptor.artifact.tagPrefix : "",
      "v",
    );
    assert.equal(
      descriptor.artifact.kind === "github-release" ? descriptor.artifact.packageName : "",
      "wfhelper",
    );
    assert.deepEqual(descriptor.architectures, ["amd64"]);
    assert.equal(descriptor.payload.kind, "appimage-tree");
    assert.equal(descriptor.waylandBackend, "electron");
    assert.deepEqual(
      descriptor.payload.kind === "appimage-tree" ? descriptor.payload.exclude : [],
      ["AppRun", "wfhelper.desktop", "wfhelper.png", "usr"],
    );
    assert.equal(descriptor.icon.size, "512x512");
    assert.equal(descriptor.updater.removeFeed?.required, true);
    assert.deepEqual(descriptor.updater.env, { WF_DISABLE_AUTO_UPDATE: "1" });
    assert.equal(descriptor.updater.residualScan?.severity, "warning");
  });

  it("keeps zed's bundle tarball layout and tarball artifact", () => {
    const descriptor = loadAppImageDescriptor("zed");
    assert.equal(descriptor.artifact.kind, "github-release");
    assert.equal(
      descriptor.artifact.kind === "github-release" ? descriptor.artifact.assetNameTemplate : "",
      "zed-linux-{appimage_arch}.tar.gz",
    );
    assert.equal(descriptor.payload.kind, "tarball-tree");
    assert.equal(descriptor.payload.kind === "tarball-tree" ? descriptor.payload.root : "", "zed.app");
    assert.deepEqual(descriptor.binaryTargets, ["zed"]);
    assert.equal(descriptor.icon.source, "zed.app/share/icons/hicolor/512x512/apps/zed.png");
    assert.deepEqual(descriptor.updater.env, {
      ZED_UPDATE_EXPLANATION: "Installed by Homebrew: run brew upgrade --cask zed",
    });
    // Zed builds its cloud, LLM, updater and sign-in session URLs from one host
    // literal, so an endpoint patch on cloud.zed.dev also breaks sign-in.
    // ZED_UPDATE_EXPLANATION is upstream's own package-manager switch: init()
    // starts no updater poller, and the manual check only shows the message.
    assert.equal(descriptor.updater.patchEndpoint, undefined);
    assert.equal(descriptor.updater.residualScan, undefined);
  });

  it("keeps thinkrail's zstd bundle, layout links and updater patch", () => {
    const descriptor = loadAppImageDescriptor("thinkrail");
    assert.equal(descriptor.artifact.kind, "github-release");
    if (descriptor.artifact.kind === "github-release") {
      assert.equal(descriptor.artifact.repository, "https://api.github.com/repos/JetBrains/thinkrail");
      assert.equal(
        descriptor.artifact.assetNameTemplate,
        "stable-linux-x64-ThinkRail-{version}.tar.zst",
      );
      assert.equal(descriptor.artifact.tagPrefix, "v");
    }
    // The Atom feed lists the nightlies too; the pattern accepts only a
    // `vX.Y.Z` title, so the reader takes the first stable entry it sees.
    assert.deepEqual(descriptor.watch, {
      feedUrl: "https://github.com/JetBrains/thinkrail/releases.atom",
      format: "atom",
      versionPattern: "^v(\\d+\\.\\d+\\.\\d+)$",
      repo: "JetBrains/thinkrail",
    });
    assert.equal(descriptor.payload.kind, "tarball-tree");
    assert.equal(
      descriptor.payload.kind === "tarball-tree" ? descriptor.payload.root : "",
      "ThinkRail",
    );
    // The bundle ships its own entry (Exec=launcher); the pipeline renders the
    // one a user installs.
    assert.deepEqual(
      descriptor.payload.kind === "tarball-tree" ? descriptor.payload.exclude : undefined,
      ["ThinkRail.desktop"],
    );
    // The Electrobun runtime resolves Resources/ beside bin/ and its private
    // libraries from the bun process, which quick-sharun moves to shared/bin.
    assert.deepEqual(descriptor.appDirLinks, [
      { link: "shared/Resources", target: "Resources" },
      { link: "shared/bin/libElectrobunCore.so", target: "bin/libElectrobunCore.so" },
      { link: "shared/bin/libNativeWrapper.so", target: "bin/libNativeWrapper.so" },
      { link: "shared/bin/libasar.so", target: "bin/libasar.so" },
    ]);
    // libNativeWrapper.so carries GTK and WebKit as NEEDED entries, so the
    // closure scan finds them in the debloated packages. libayatana-appindicator
    // is the one nothing else pulls in, so it is the only declared package.
    assert.deepEqual(descriptor.buildPackages, ["libayatana-appindicator"]);
    assert.equal(descriptor.quickSharun.libraries, undefined);
    assert.equal(descriptor.debloatArgs, "--add-common --prefer-nano webkit2gtk-4.1-mini gdk-pixbuf2-mini");
    assert.deepEqual(descriptor.binaryTargets, ["thinkrail"]);
    // One JSON field carries the whole updater endpoint.
    const patch = descriptor.updater.patchEndpoint;
    assert.deepEqual(patch?.targets, ["Resources/version.json"]);
    assert.equal(patch?.binaryReplacement.length, patch?.from.length);
    assert.equal(descriptor.updater.residualScan?.severity, "error");
    // Electrobun's native wrapper sets GDK_BACKEND=x11 inside the process
    // before gtk_init, so this app draws through Xwayland and cannot honour
    // the tap's Wayland-only rule.
    assert.equal(descriptor.waylandOnly, false);
  });

  it("validates a payload-owned cask desktop entry", () => {
    const descriptor = loadAppImageDescriptor("zed");
    assert.deepEqual(descriptor.caskDesktopEntry, {
      from: "share/applications/dev.zed.Zed.desktop",
      exec: "Exec=zed",
    });

    const assertRejects = (entry: unknown, expected: RegExp): void => {
      assert.throws(
        () =>
          validateAppImage(
            mutated("zed", (copy) => {
              copy["caskDesktopEntry"] = entry;
            }),
            "zed",
          ),
        expected,
      );
    };
    assertRejects(
      { from: "share/applications/dev.zed.Zed.desktop", exec: "zed" },
      /caskDesktopEntry\.exec must be one "Exec=<command>" line/,
    );
    assertRejects(
      { from: "../outside.desktop", exec: "Exec=zed" },
      /caskDesktopEntry\.from must be a repository-relative path/,
    );
    assertRejects(
      { from: "share/applications/dev.zed.Zed.desktop", exec: "Exec=zed", path: "x" },
      /caskDesktopEntry\.path is not a known field/,
    );
  });

  it("validates an optional desktop id that renames the entry and the icon", () => {
    // Absent means the cask token stands, which is every app in the tap.
    assert.equal(loadAppImageDescriptor("gitcomet").desktopId, undefined);

    const assertRejects = (value: unknown, expected: RegExp): void => {
      assert.throws(
        () =>
          validateAppImage(
            mutated("gitcomet", (copy) => {
              copy["desktopId"] = value;
            }),
            "gitcomet",
          ),
        expected,
      );
    };
    // A desktop file name, not a display name: no space, no separator.
    assertRejects("Git Comet", /desktopId: must be a lowercase app id/);
    assertRejects("gitcomet/ide", /desktopId: must be a lowercase app id/);
    assertRejects("", /desktopId: must be a lowercase app id/);
  });

  it("pairs a zstd tarball container with a tarball-tree payload", () => {
    // ThinkRail publishes its desktop bundle zstd-compressed; `tar -f` reads
    // that like any other tarball, so the container is a tarball too.
    const descriptor = validateAppImage(
      mutated("zed", (copy) => {
        nested(copy, "artifact")["assetNameTemplate"] =
          "stable-linux-x64-ThinkRail-{version}.tar.zst";
      }),
      "zed",
    );
    assert.equal(
      descriptor.artifact.kind === "github-release" ? descriptor.artifact.assetNameTemplate : "",
      "stable-linux-x64-ThinkRail-{version}.tar.zst",
    );
    // Still a tarball, not a licence to skip the payload kind it stages.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("zed", (copy) => {
            nested(copy, "artifact")["assetNameTemplate"] = "ThinkRail-{version}.tar.zst";
            copy["payload"] = { kind: "appimage-tree" };
          }),
          "zed",
        ),
      /payload must be tarball-tree for a tarball asset/,
    );
  });

  it("validates a bundle tarball payload's root and target", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("zed", (copy) => {
            nested(copy, "payload")["root"] = "../outside";
          }),
          "zed",
        ),
      /must be a repository-relative path/,
    );
    // An omitted root is valid: the pipeline uses the tarball's single
    // top-level directory.
    const withoutRoot = validateAppImage(
      mutated("thinkrail", (copy) => {
        delete nested(copy, "payload")["root"];
      }),
      "thinkrail",
    );
    assert.equal(withoutRoot.payload.kind === "tarball-tree" ? withoutRoot.payload.root : "x", undefined);
    assert.deepEqual(
      withoutRoot.payload.kind === "tarball-tree" ? withoutRoot.payload.exclude : undefined,
      ["ThinkRail.desktop"],
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("thinkrail", (copy) => {
            nested(copy, "payload")["exclude"] = ["../evil"];
          }),
          "thinkrail",
        ),
      /payload\.exclude\[0\] must be a top-level name or glob/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "payload")["target"] = "usr";
          }),
          "vscode",
        ),
      /payload\.target: Invalid option/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("zed", (copy) => {
            nested(copy, "payload")["tree"] = "zed.app";
          }),
          "zed",
        ),
      /payload\.tree is not a known field/,
    );
  });

  it("validates a deb-files tree staged outside bin/", () => {
    const withTrees = (trees: unknown): Record<string, unknown> =>
      mutated("little-genius", (copy) => {
        nested(copy, "payload")["trees"] = trees;
      });

    // A target outside bin/ is accepted and survives the validated descriptor,
    // where the pack stage resolves it against the AppDir.
    const accepted = validateAppImage(
      withTrees([{ source: "usr/lib/app", target: "lib/app" }]),
      "little-genius",
    );
    assert.equal(accepted.payload.kind, "deb-files");
    assert.deepEqual(
      accepted.payload.kind === "deb-files" ? accepted.payload.trees : undefined,
      [{ source: "usr/lib/app", target: "lib/app" }],
    );

    const assertRejects = (trees: unknown, expected: RegExp): void => {
      assert.throws(() => validateDescriptor(withTrees(trees), "little-genius"), expected);
    };
    assertRejects(
      [{ source: "usr/lib/app", target: "../outside" }],
      /must be a repository-relative path/,
    );
    assertRejects(
      [{ source: "usr/lib/app", target: "bin/resources" }],
      /trees\[0\]\.target must stay outside bin\//,
    );
    assertRejects(
      [{ source: "usr/lib/app", target: "shared/lib/app" }],
      /trees\[0\]\.target is reserved by the pack stages/,
    );
    assertRejects(
      [
        { source: "usr/lib/app", target: "lib/app" },
        { source: "usr/lib/other", target: "lib/app" },
      ],
      /trees\[1\]\.target duplicates lib\/app/,
    );
    // Only deb-files carries trees: bin/ is the only place deb-tree stages.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("opencode-desktop", (copy) => {
            copy["payload"] = {
              kind: "deb-tree",
              tree: "usr",
              trees: [{ source: "usr/share/opencode-rune", target: "share/opencode-rune" }],
            };
          }),
          "opencode-desktop",
        ),
      /payload\.trees is not a known field/,
    );
  });

  it("validates declared quick-sharun runtime targets", () => {
    const withTargets = (targets: unknown): Record<string, unknown> =>
      mutated("little-genius", (copy) => {
        nested(copy, "quickSharun")["targets"] = targets;
      });

    const accepted = validateAppImage(
      withTargets(["lib/app/resources/node/node"]),
      "little-genius",
    );
    assert.deepEqual(accepted.quickSharun.targets, ["lib/app/resources/node/node"]);

    const assertRejects = (targets: unknown, expected: RegExp): void => {
      assert.throws(() => validateDescriptor(withTargets(targets), "little-genius"), expected);
    };
    assertRejects(["../outside"], /must be a repository-relative path/);
    assertRejects(["bin/node"], /is a staged bin\/ file, which is a target already/);
    assertRejects(["lib/a", "lib/a"], /targets\[1\] duplicates lib\/a/);
    assertRejects(
      ["lib/a/node", "lib/b/node"],
      /targets\[1\] shares the basename node with another target/,
    );
  });

  it("keeps firefox's signed release tarball, flat staging and codec dlopens", () => {
    const descriptor = loadAppImageDescriptor("firefox");
    assert.equal(descriptor.artifact.kind, "mozilla-release");
    if (descriptor.artifact.kind === "mozilla-release") {
      assert.equal(
        descriptor.artifact.urlTemplate,
        "https://ftp.mozilla.org/pub/firefox/releases/{version}/linux-x86_64/en-US/firefox-{version}.tar.xz",
      );
      assert.equal(descriptor.artifact.signatureTemplate, "{url}.asc");
      assert.equal(descriptor.artifact.packageName, "firefox");
      assert.equal(
        descriptor.artifact.fingerprint,
        "14F26682D0916CDD81E37B6D61B7B526D98F0353",
      );
      assert.equal(descriptor.artifact.keyPath, "packaging/apps/firefox/assets/mozilla-release-key.asc");
    }
    assert.deepEqual(descriptor.architectures, ["amd64"]);
    assert.deepEqual(descriptor.binaryTargets, ["firefox"]);
    assert.equal(descriptor.payload.kind, "tarball-tree");
    assert.equal(descriptor.payload.kind === "tarball-tree" ? descriptor.payload.root : "", "firefox");
    assert.equal(descriptor.payload.kind === "tarball-tree" ? descriptor.payload.target : "", "bin");
    assert.equal(descriptor.icon.size, "128x128");
    assert.equal(descriptor.icon.source, "browser/chrome/icons/default/default128.png");
    assert.equal(
      descriptor.debloatArgs,
      "--add-common --prefer-nano ffmpeg-mini intel-media-driver-mini gdk-pixbuf2-mini",
    );
    assert.deepEqual(descriptor.buildPackages, ["libcanberra", "libxss", "speech-dispatcher"]);
    // The update service endpoint lives in application.ini, firefox-bin and
    // libxul, which can be same-length patched (libxul stores the bare host,
    // hence the scheme-less `from`). omni.ja also carries it but is a
    // CRC-checked archive, so the scan records that inert copy as a warning.
    assert.equal(descriptor.updater.patchEndpoint?.from, "aus5.mozilla.org");
    assert.equal(descriptor.updater.patchEndpoint?.binaryReplacement.length, 16);
    assert.deepEqual(descriptor.updater.patchEndpoint?.targets, [
      "bin/application.ini",
      "bin/firefox-bin",
      "bin/libxul.so",
    ]);
    assert.equal(descriptor.updater.residualScan?.severity, "warning");
    assert.equal(descriptor.updater.hook, "templates/rdd-sandbox-nvidia.hook");
    assert.deepEqual(descriptor.updater.env, {
      MOZ_LEGACY_PROFILES: "1",
      MOZ_APP_LAUNCHER: "${APPIMAGE}",
      // Host library directories the bundled loader's built-in list misses
      // (Debian multiarch, WSL); the NVIDIA VA-API driver's dependencies come
      // from the host and the shim that used to bridge them is not deployed.
      SHARUN_FALLBACK_LIBRARY_PATH: "/usr/lib/x86_64-linux-gnu:/usr/lib/wsl/lib",
    });
    // Firefox 137+ needs the force-enabled pref for its VA-API probe to run at
    // all, so the AppImage ships it as a default pref (user-overridable).
    assert.deepEqual(descriptor.extraFiles, [
      {
        source: "templates/vaapi-defaults.js",
        target: "bin/defaults/pref/vaapi-defaults.js",
      },
    ]);
    // The libs Firefox only dlopens at runtime, i.e. nothing ldd would surface.
    assert.deepEqual(descriptor.quickSharun.libraries, [
      "/usr/lib/libavcodec.so.63",
      "/usr/lib/libpipewire-0.3.so.0",
      "/usr/lib/libva.so.2",
      "/usr/lib/libva-drm.so.2",
      "/usr/lib/libcups.so.2",
      "/usr/lib/libsecret-1.so.0",
      "/usr/lib/libgssapi_krb5.so.2",
      "/usr/lib/libudev.so.1",
      "/usr/lib/libXss.so.1",
      "/usr/lib/libcanberra.so.0",
      "/usr/lib/libspeechd.so.2",
    ]);
    assert.deepEqual(descriptor.quickSharun.env, {
      DEPLOY_OPENGL: "1",
      DEPLOY_VULKAN: "1",
      URUNTIME_PRELOAD: "1",
      // cross-libc-dlopen's version-compat forwarders resolve lazily via dlsym
      // and deadlock when CUDA's cuInit first calls one from inside dlopen.
      CROSS_LIBC_DLOPEN: "0",
    });
  });
});

describe("quick-sharun configuration", () => {
  it("deploys fix-namespaces for every app", () => {
    for (const app of APP_IMAGE_APPS) {
      const quickSharun = loadAppImageDescriptor(app).quickSharun;
      assert.deepEqual(quickSharun.hooks, ["fix-namespaces.hook"]);
    }
  });

  it("accepts verbatim environment variables", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        copy["quickSharun"] = {
          hooks: ["fix-namespaces.hook", "vulkan-check.hook"],
          env: { DEPLOY_VULKAN: "1" },
        };
      }),
      "vscode",
    );
    assert.deepEqual(descriptor.quickSharun, {
      hooks: ["fix-namespaces.hook", "vulkan-check.hook"],
      env: { DEPLOY_VULKAN: "1" },
    });
  });

  it("defaults to an empty configuration when the block is absent", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        delete copy["quickSharun"];
      }),
      "vscode",
    );
    assert.deepEqual(descriptor.quickSharun, {});
  });

  it("rejects a hook name that would split the ADD_HOOKS list", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["quickSharun"] = { hooks: ["fix-namespaces.hook:other"] };
          }),
          "vscode",
        ),
      /is not a hook name/,
    );
  });

  it("rejects an unsafe environment key", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["quickSharun"] = { env: { lower_case: "1" } };
          }),
          "vscode",
        ),
      /key is not a valid name/,
    );
  });

  it("rejects a library path that is not absolute", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["quickSharun"] = { libraries: ["usr/lib/libfoo.so.1"] };
          }),
          "vscode",
        ),
      /must be an absolute path/,
    );
  });
});

describe("host helpers", () => {
  it("omits the field when the block is absent", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        delete copy["hostHelpers"];
      }),
      "vscode",
    );
    assert.equal(descriptor.hostHelpers, undefined);
  });

  it("accepts AppDir paths under bin/", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        copy["hostHelpers"] = ["bin/resources/server", "bin/helper"];
      }),
      "vscode",
    );
    assert.deepEqual(descriptor.hostHelpers, ["bin/resources/server", "bin/helper"]);
  });

  it("rejects non-arrays, bad entries and paths outside bin/", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["hostHelpers"] = "bin/resources/server";
          }),
          "vscode",
        ),
      /hostHelpers: Invalid input: expected array/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["hostHelpers"] = [""];
          }),
          "vscode",
        ),
      /hostHelpers\.0: Too small/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["hostHelpers"] = ["/bin/server"];
          }),
          "vscode",
        ),
      /must be an AppDir-relative path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["hostHelpers"] = ["bin/../etc/passwd"];
          }),
          "vscode",
        ),
      /must be an AppDir-relative path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["hostHelpers"] = ["share/server"];
          }),
          "vscode",
        ),
      /must be a file under bin\//,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["hostHelpers"] = ["bin/"];
          }),
          "vscode",
        ),
      /must be a file under bin\//,
    );
  });
});

describe("extra files", () => {
  it("omits the field when the block is absent", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        delete copy["extraFiles"];
      }),
      "vscode",
    );
    assert.equal(descriptor.extraFiles, undefined);
  });

  it("accepts source/target pairs", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        copy["extraFiles"] = [
          { source: "templates/prefs.js", target: "bin/defaults/pref/prefs.js" },
        ];
      }),
      "vscode",
    );
    assert.deepEqual(descriptor.extraFiles, [
      { source: "templates/prefs.js", target: "bin/defaults/pref/prefs.js" },
    ]);
  });

  it("rejects non-arrays, escapes, unknown keys and duplicate targets", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["extraFiles"] = {};
          }),
          "vscode",
        ),
      /extraFiles: Invalid input: expected array/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["extraFiles"] = [{ source: "templates/prefs.js", target: "/bin/prefs.js" }];
          }),
          "vscode",
        ),
      /must be a repository-relative path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["extraFiles"] = [{ source: "templates/prefs.js", target: "bin/../prefs.js" }];
          }),
          "vscode",
        ),
      /must be a repository-relative path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["extraFiles"] = [
              { source: "templates/prefs.js", target: "bin/prefs.js", mode: "0644" },
            ];
          }),
          "vscode",
        ),
      /is not a known field/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["extraFiles"] = [
              { source: "templates/a.js", target: "bin/prefs.js" },
              { source: "templates/b.js", target: "bin/prefs.js" },
            ];
          }),
          "vscode",
        ),
      /duplicates/,
    );
  });
});

describe("AppDir links", () => {
  it("omits the field when the block is absent", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        delete copy["appDirLinks"];
      }),
      "vscode",
    );
    assert.equal(descriptor.appDirLinks, undefined);
  });

  it("accepts link/target pairs", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        copy["appDirLinks"] = [{ link: "resources", target: "bin/resources" }];
      }),
      "vscode",
    );
    assert.deepEqual(descriptor.appDirLinks, [{ link: "resources", target: "bin/resources" }]);
  });

  it("rejects non-arrays, escapes, unknown keys, duplicates and the staged bin directory", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["appDirLinks"] = {};
          }),
          "vscode",
        ),
      /appDirLinks: Invalid input: expected array/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["appDirLinks"] = [{ link: "/resources", target: "bin/resources" }];
          }),
          "vscode",
        ),
      /must be a repository-relative path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["appDirLinks"] = [{ link: "resources", target: "bin/../share" }];
          }),
          "vscode",
        ),
      /must be a repository-relative path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["appDirLinks"] = [{ link: "resources", target: "bin/resources", mode: "0644" }];
          }),
          "vscode",
        ),
      /is not a known field/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["appDirLinks"] = [
              { link: "resources", target: "bin/resources" },
              { link: "resources", target: "share" },
            ];
          }),
          "vscode",
        ),
      /duplicates/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["appDirLinks"] = [{ link: "bin", target: "share" }];
          }),
          "vscode",
        ),
      /must not be the staged bin directory/,
    );
  });
});

describe("smoke exceptions", () => {
  it("omits the field when the block is absent", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        delete copy["smoke"];
      }),
      "vscode",
    );
    assert.equal(descriptor.smoke, undefined);
  });

  it("accepts a defunct process name", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        copy["smoke"] = { ignoreDefunct: ["sh", "Xvfb"] };
      }),
      "vscode",
    );
    assert.deepEqual(descriptor.smoke, { ignoreDefunct: ["sh", "Xvfb"] });
  });

  it("rejects empty lists, unsafe names, duplicates and unknown keys", () => {
    const assertRejects = (block: unknown, expected: RegExp): void => {
      assert.throws(
        () =>
          validateAppImage(
            mutated("vscode", (copy) => {
              copy["smoke"] = block;
            }),
            "vscode",
          ),
        expected,
      );
    };
    assertRejects({}, /ignoreDefunct must not be empty/);
    assertRejects({ ignoreDefunct: [] }, /ignoreDefunct must not be empty/);
    assertRejects({ ignoreDefunct: ["/bin/sh"] }, /is not a process name/);
    assertRejects({ ignoreDefunct: ["a".repeat(16)] }, /is not a process name/);
    assertRejects({ ignoreDefunct: ["sh", "sh"] }, /duplicates/);
    assertRejects({ ignoreDefunct: ["sh"], timeoutSeconds: 30 }, /is not a known field/);
  });
});

describe("release watch", () => {
  it("loads each app's watch block", () => {
    assert.deepEqual(loadAppImageDescriptor("vscode").watch, {
      feedUrl: "https://update.code.visualstudio.com/api/update/linux-x64/stable/latest",
      format: "json",
      versionField: "productVersion",
      versionPattern: "^(\\d+\\.\\d+\\.\\d+)$",
      repo: "microsoft/vscode",
    });
    assert.deepEqual(loadAppImageDescriptor("opencode-desktop").watch, {
      feedUrl: "https://github.com/anomalyco/opencode-rune/releases.atom",
      format: "atom",
      versionPattern: "^OpenCode \\(Rune\\) (\\d+\\.\\d+\\.\\d+(?:[.-]\\w+)*)$",
      repo: "anomalyco/opencode-rune",
    });
    assert.deepEqual(loadAppImageDescriptor("firefox").watch, {
      feedUrl: "https://product-details.mozilla.org/1.0/firefox_versions.json",
      format: "json",
      versionField: "LATEST_FIREFOX_VERSION",
      versionPattern: "^(\\d+\\.\\d+(?:\\.\\d+)*)$",
      repo: "mozilla/gecko-dev",
    });
    assert.deepEqual(loadAppImageDescriptor("gitcomet").watch, {
      feedUrl: "https://github.com/Auto-Explore/GitComet/releases.atom",
      format: "atom",
      versionPattern: "^GitComet v(\\d+\\.\\d+\\.\\d+)$",
      repo: "Auto-Explore/GitComet",
    });
    assert.deepEqual(loadAppImageDescriptor("little-genius").watch, {
      feedUrl: "https://api.avakot.org/lg/manifest.json",
      format: "json",
      versionField: "version",
      versionPattern: "^(\\d+\\.\\d+\\.\\d+(?:[.-]\\w+)*)$",
    });
    assert.deepEqual(loadAppImageDescriptor("thinkrail").watch, {
      feedUrl: "https://github.com/JetBrains/thinkrail/releases.atom",
      format: "atom",
      versionPattern: "^v(\\d+\\.\\d+\\.\\d+)$",
      repo: "JetBrains/thinkrail",
    });
    assert.deepEqual(loadAppImageDescriptor("wfhelper").watch, {
      feedUrl: "https://github.com/WFHelper/WFHelper/releases.atom",
      format: "atom",
      versionPattern: "^v(\\d+\\.\\d+\\.\\d+)$",
      repo: "WFHelper/WFHelper",
    });
    assert.deepEqual(loadAppImageDescriptor("artcraft-launcher").watch, {
      feedUrl: "https://github.com/storytold/craft-launcher/releases.atom",
      format: "atom",
      versionPattern: "^ArtCraft Launcher v(\\d+\\.\\d+\\.\\d+)$",
      repo: "storytold/craft-launcher",
    });
    assert.deepEqual(loadAppImageDescriptor("zed").watch, {
      feedUrl: "https://github.com/zed-industries/zed/releases.atom",
      format: "atom",
      versionPattern: "^v(\\d+\\.\\d+\\.\\d+)$",
      repo: "zed-industries/zed",
    });
  });

  it("captures the version from a real feed value", () => {
    // An Atom watch reads the entry title, which names the release and carries
    // the tag after it; a provider API carries its own version string, which
    // is what the pattern sees there.
    const values: Record<string, [string, string]> = {
      "artcraft-launcher": ["ArtCraft Launcher v0.20.7", "0.20.7"],
      vscode: ["1.137.0", "1.137.0"],
      "opencode-desktop": ["OpenCode (Rune) 0.0.0-dev-524", "0.0.0-dev-524"],
      gitcomet: ["GitComet v0.3.6", "0.3.6"],
      firefox: ["161.0.1", "161.0.1"],
      // JSON feeds carry no titles; the pattern applies to the versionField
      // value instead — vscode reads "productVersion", while little-genius
      // reads its top-level "version".
      "little-genius": ["0.6.7", "0.6.7"],
      thinkrail: ["v0.5.0", "0.5.0"],
      wfhelper: ["v2.1.1", "2.1.1"],
      zed: ["v1.31.0", "1.31.0"],
    };
    for (const [app, [value, version]] of Object.entries(values)) {
      const watch = loadAppImageDescriptor(app).watch;
      assert.ok(watch !== undefined, `${app} must declare a watch block`);
      assert.equal(new RegExp(watch.versionPattern).exec(value)?.[1], version);
    }
  });

  it("rejects the prerelease and rolling titles an atom feed can carry", () => {
    // The latest-release endpoint answered only a stable release; an Atom feed
    // lists everything, so the pattern is what keeps a `-pre`, nightly or
    // staging title from being read as a version.
    const titles: Record<string, string> = {
      "artcraft-launcher": "ArtCraft Launcher v0.21.0-beta.1",
      gitcomet: "GitComet v0.3.7-rc.1",
      thinkrail: "Nightly 0.6.0-nightly.5",
      wfhelper: "v2.2.0-beta.1",
      zed: "v1.32.0-pre",
    };
    for (const [app, title] of Object.entries(titles)) {
      const watch = loadAppImageDescriptor(app).watch;
      assert.ok(watch !== undefined, `${app} must declare a watch block`);
      assert.equal(new RegExp(watch.versionPattern).exec(title), null, app);
    }
    assert.equal(
      new RegExp(loadAppImageDescriptor("zed").watch?.versionPattern ?? "").exec("nightly"),
      null,
    );
  });
});

describe("descriptor validation", () => {
  it("rejects an id that does not match the directory", () => {
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["id"] = "code"; }), "vscode"),
      /does not match directory/,
    );
  });

  it("rejects missing, empty and unsafe fields", () => {
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { delete copy["appName"]; }), "vscode"),
      /appName: Invalid input: expected string/,
    );
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["sourceDir"] = "/etc"; }), "vscode"),
      /must be a repository-relative path/,
    );
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["sourceDir"] = "../../etc"; }), "vscode"),
      /must be a repository-relative path/,
    );
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["binaryTargets"] = []; }), "vscode"),
      /binaryTargets: Too small/,
    );
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["tagPrefix"] = "bad prefix"; }), "vscode"),
      /tagPrefix: must be a safe reference/,
    );
  });

  it("requires assetPrefix to equal the cask token", () => {
    // The pipeline names the artifact after the cask token while CI looks up
    // release assets by assetPrefix; a mismatch makes the build unfindable.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { copy["assetPrefix"] = "code"; }),
          "vscode",
        ),
      /assetPrefix \(code\) must equal cask \(vscode\)/,
    );
    for (const app of APP_IMAGE_APPS) {
      const descriptor = loadAppImageDescriptor(app);
      assert.equal(descriptor.assetPrefix, descriptor.cask);
    }
  });

  it("requires the app id (directory name) to equal the cask token", () => {
    // Dispatch names apps by id or cask token and the pipeline keys on the id,
    // so they must be the same string; the directory is already asserted to be
    // the id, which makes the app directory, cask token and asset prefix one
    // name.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            // Keep assetPrefix === cask so the id check is the one that fires.
            copy["cask"] = "other-cask";
            copy["assetPrefix"] = "other-cask";
          }),
          "vscode",
        ),
      /id \(vscode\) must equal cask \(other-cask\)/,
    );
  });

  it("rejects unknown artifact and payload kinds", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { nested(copy, "artifact")["kind"] = "ftp"; }),
          "vscode",
        ),
      /Unknown artifact kind/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { nested(copy, "payload")["kind"] = "tar"; }),
          "vscode",
        ),
      /Unknown payload kind/,
    );
  });

  it("enforces the ELF same-length invariant at load time", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "updater").patchEndpoint = {
              from: "update.code.visualstudio.com",
              textReplacement: "update.invalid",
              binaryReplacement: "short",
              targets: "all",
            };
          }),
          "vscode",
        ),
      /patch length mismatch/,
    );
  });

  it("rejects payload renames and patch targets that leave their roots", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("wfhelper", (copy) => {
            nested(copy, "payload")["rename"] = { "WFHelper.AppImage": "../../evil" };
          }),
          "wfhelper",
        ),
      /repository-relative/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("little-genius", (copy) => {
            nested(nested(copy, "updater"), "patchEndpoint")["targets"] = ["../../etc/hosts"];
          }),
          "little-genius",
        ),
      /repository-relative/,
    );
  });

  it("accepts a release tag prefix with + and rejects empty patch targets", () => {
    assert.doesNotThrow(() =>
      validateAppImage(
        mutated("vscode", (copy) => {
          copy["tagPrefix"] = "v+";
        }),
        "vscode",
      ),
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("little-genius", (copy) => {
            nested(nested(copy, "updater"), "patchEndpoint")["targets"] = [];
          }),
          "little-genius",
        ),
      /targets: Too small/,
    );
  });

  it("rejects the removed advisory alias", () => {
    // The alias was documented as a one-release bridge; every descriptor now
    // uses `artifact`, so an unknown-key failure is the correct outcome.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["advisory"] = copy["artifact"];
          }),
          "vscode",
        ),
      /advisory is not a known field/,
    );
  });

  it("rejects the removed apt and redirect artifact kinds", () => {
    for (const kind of ["apt", "cdn-redirect", "electron-feed"]) {
      assert.throws(
        () =>
          validateAppImage(
            mutated("vscode", (copy) => {
              nested(copy, "artifact")["kind"] = kind;
            }),
            "vscode",
          ),
        /Unknown artifact kind/,
      );
    }
  });

  it("validates the JSON-asset and Mozilla artifact fields", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "artifact")["url"] = "http://update.example/json";
          }),
          "vscode",
        ),
      /must be https/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "artifact")["sha256Field"] = "not a field";
          }),
          "vscode",
        ),
      /must be a dotted field path/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("firefox", (copy) => {
            nested(copy, "artifact")["urlTemplate"] = "https://ftp.mozilla.org/fixed.tar.xz";
          }),
          "firefox",
        ),
      /urlTemplate must contain \{version\}/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("firefox", (copy) => {
            nested(copy, "artifact")["signatureTemplate"] = "signature.asc";
          }),
          "firefox",
        ),
      /signatureTemplate must contain \{url\}/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("firefox", (copy) => {
            nested(copy, "artifact")["fingerprint"] = "nope";
          }),
          "firefox",
        ),
      /fingerprint/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("firefox", (copy) => {
            nested(copy, "artifact")["keyPath"] = "../../etc/key";
          }),
          "firefox",
        ),
      /repository-relative path/,
    );
  });

  it("rejects unknown keys instead of dropping a typo", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["totallyUnknown"] = true;
          }),
          "vscode",
        ),
      /totallyUnknown is not a known field/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "updater")["patchEndpoit"] = {
              from: "a",
              textReplacement: "b",
              binaryReplacement: "c",
              targets: "all",
            };
          }),
          "vscode",
        ),
      /patchEndpoit is not a known field/,
    );
  });

  it("rejects unsafe updater configuration", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "updater")["env"] = { "bad key": "1" };
          }),
          "vscode",
        ),
      /not a valid name/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "updater")["env"] = { OK: "value\ninjected" };
          }),
          "vscode",
        ),
      /newlines or NUL/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "updater")["residualScan"] = { patterns: [], severity: "error" };
          }),
          "vscode",
        ),
      /patterns: Too small/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            nested(copy, "updater")["residualScan"] = { patterns: ["x"], severity: "loud" };
          }),
          "vscode",
        ),
      /severity: Invalid option/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("little-genius", (copy) => {
            nested(copy, "artifact")["downloadHosts"] = [];
          }),
          "little-genius",
        ),
      /downloadHosts: Too small/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { nested(copy, "icon")["size"] = "big"; }),
          "vscode",
        ),
      /icon\.size: must be a WxH size or scalable/,
    );
  });

  it("accepts a scalable svg icon", () => {
    const descriptor = validateAppImage(
      mutated("vscode", (copy) => {
        const icon = nested(copy, "icon");
        icon["source"] = "usr/share/icons/hicolor/scalable/apps/vscode.svg";
        icon["size"] = "scalable";
      }),
      "vscode",
    );
    assert.equal(descriptor.icon.size, "scalable");
    assert.equal(descriptor.icon.source, "usr/share/icons/hicolor/scalable/apps/vscode.svg");
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { nested(copy, "icon")["base"] = "remote"; }),
          "vscode",
        ),
      /icon\.base: Invalid option/,
    );
  });

  it("defaults to dual-arch and rejects bad architecture lists", () => {
    const without = mutated("vscode", (copy) => { delete copy["architectures"]; });
    assert.deepEqual(validateAppImage(without, "vscode").architectures, ["amd64", "arm64"]);
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["architectures"] = []; }), "vscode"),
      /architectures: Too small/,
    );
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["architectures"] = ["riscv"]; }), "vscode"),
      /architectures.*Invalid option/,
    );
    assert.throws(
      () => validateAppImage(mutated("vscode", (copy) => { copy["architectures"] = ["amd64", "amd64"]; }), "vscode"),
      /architectures\[1\] duplicates/,
    );
  });

  it("requires the GitHub-release template fields", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("wfhelper", (copy) => { delete nested(copy, "artifact")["tagPrefix"]; }),
          "wfhelper",
        ),
      /artifact\.tagPrefix: Invalid input: expected string/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("wfhelper", (copy) => { nested(copy, "artifact")["assetPrefix"] = "x"; }),
          "wfhelper",
        ),
      /artifact\.assetPrefix is not a known field/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("wfhelper", (copy) => { nested(copy, "artifact")["assetNameTemplate"] = "no-version-here.deb"; }),
          "wfhelper",
        ),
      /must contain a placeholder/,
    );
  });

  it("rejects malformed update-manifest artifacts", () => {
    const withUpdateManifest = (
      mutate: (copy: Record<string, unknown>) => void,
    ): Record<string, unknown> =>
      mutated("opencode-desktop", (copy) => {
        copy["artifact"] = {
          kind: "update-manifest",
          repository: "https://example.com/manifest.json",
          packageName: "opencode-rune",
          assetTemplate: "opencode-rune-linux-{arch}.deb",
          downloadHosts: ["example.com"],
        };
        copy["payload"] = { kind: "deb-files", files: ["usr/bin/opencode-rune"] };
        mutate(copy);
      });
    assert.throws(
      () =>
        validateDescriptor(
          withUpdateManifest((copy) => { delete nested(copy, "artifact")["assetTemplate"]; }),
          "opencode-desktop",
        ),
      /artifact\.assetTemplate: Invalid input: expected string/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          withUpdateManifest((copy) => {
            nested(copy, "artifact")["assetTemplate"] = "opencode.desb";
          }),
          "opencode-desktop",
        ),
      /must contain \{arch\}/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          withUpdateManifest((copy) => { nested(copy, "artifact")["downloadHosts"] = []; }),
          "opencode-desktop",
        ),
      /downloadHosts: Too small/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          withUpdateManifest((copy) => {
            nested(copy, "artifact")["downloadHosts"] = "opencode.ai";
          }),
          "opencode-desktop",
        ),
      /downloadHosts: Invalid input: expected array/,
    );
  });

  it("rejects malformed watch blocks and treats the block as optional", () => {
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { delete nested(copy, "watch")["feedUrl"]; }),
          "vscode",
        ),
      /watch\.feedUrl: Invalid input: expected string/,
    );
    // The format is declared, never defaulted: an omission must fail here rather
    // than silently watching an atom feed (the API defaults it only for
    // descriptors it did not write).
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { delete nested(copy, "watch")["format"]; }),
          "vscode",
        ),
      /watch\.format: Invalid option/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { nested(copy, "watch")["versionPattern"] = "("; }),
          "vscode",
        ),
      /watch\.versionPattern must be a valid regular expression/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("gitcomet", (copy) => { nested(copy, "watch")["skipPattern"] = "["; }),
          "gitcomet",
        ),
      /watch\.skipPattern must be a valid regular expression/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("gitcomet", (copy) => { nested(copy, "watch")["skipPattern"] = ""; }),
          "gitcomet",
        ),
      /watch\.skipPattern: Too small/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => { copy["watch"] = "https://example.com/releases.atom"; }),
          "vscode",
        ),
      /watch: Invalid input: expected object/,
    );

    const withoutWatch = mutated("vscode", (copy) => { delete copy["watch"]; });
    assert.equal(validateAppImage(withoutWatch, "vscode").watch, undefined);
    const minimal = mutated("vscode", (copy) => {
      copy["watch"] = {
        feedUrl: "https://example.com/releases.atom",
        format: "atom",
        versionPattern: "^(\\d+)$",
      };
    });
    assert.deepEqual(validateAppImage(minimal, "vscode").watch, {
      feedUrl: "https://example.com/releases.atom",
      format: "atom",
      versionPattern: "^(\\d+)$",
    });
  });

  it("validates the provider-specific avakot artifact", () => {
    const descriptor = loadAppImageDescriptor("little-genius");
    assert.equal(descriptor.artifact.kind, "avakot");
    if (descriptor.artifact.kind === "avakot") {
      assert.equal(descriptor.artifact.repository, "https://api.avakot.org/lg/manifest.json");
      assert.equal(descriptor.artifact.assetTemplate, "linux_x86_64_deb");
      assert.deepEqual(descriptor.artifact.downloadHosts, ["api.avakot.org"]);
    }
    assert.throws(
      () =>
        validateDescriptor(
          mutated("little-genius", (copy) => { nested(copy, "artifact")["downloadHosts"] = []; }),
          "little-genius",
        ),
      /downloadHosts: Too small/,
    );
    // The fixed artifact name belongs to the avakot kind: as update-manifest
    // it fails the {arch} requirement, keeping the generic contract strict.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("little-genius", (copy) => { nested(copy, "artifact")["kind"] = "update-manifest"; }),
          "little-genius",
        ),
      /must contain \{arch\}/,
    );
  });

  it("validates the json and github-release watch formats", () => {
    const jsonWatch = {
      feedUrl: "https://api.avakot.org/lg/manifest.json",
      format: "json",
      versionField: "version",
      versionPattern: "^(\\d+)$",
    };
    assert.deepEqual(validateAppImage(mutated("vscode", (copy) => { copy["watch"] = jsonWatch; }), "vscode").watch, jsonWatch);
    // Every descriptor declares its format; only json demands a version field.
    const atomWatch = {
      feedUrl: "https://example.com/releases.atom",
      format: "atom",
      versionPattern: "^(\\d+)$",
    };
    assert.deepEqual(validateAppImage(mutated("vscode", (copy) => { copy["watch"] = atomWatch; }), "vscode").watch, atomWatch);
    // The releases format pins the watch to the API's latest-release endpoint; a
    // trailing slash is allowed (the readers strip it).
    const releaseWatch = {
      feedUrl: "https://api.github.com/repos/acme/app/releases/latest",
      format: "github-release",
      versionPattern: "^(\\d+)$",
    };
    assert.deepEqual(validateAppImage(mutated("vscode", (copy) => { copy["watch"] = releaseWatch; }), "vscode").watch, releaseWatch);
    assert.deepEqual(
      validateAppImage(
        mutated("vscode", (copy) => { copy["watch"] = { ...releaseWatch, feedUrl: `${releaseWatch.feedUrl}/` }; }),
        "vscode",
      ).watch,
      { ...releaseWatch, feedUrl: `${releaseWatch.feedUrl}/` },
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = {
              feedUrl: "https://github.com/acme/app/releases.atom",
              format: "github-release",
              versionPattern: "^(\\d+)$",
            };
          }),
          "vscode",
        ),
      /must be a GitHub latest-release URL/,
    );
    // The list endpoint is the one spelling that must not pass: it answers
    // drafts and prereleases too, and the watch would dispatch one.
    for (const refused of [
      "https://api.github.com/repos/acme/app/releases",
      "https://api.github.com/repos/acme/app/releases/latest/hop",
    ]) {
      assert.throws(
        () =>
          validateAppImage(
            mutated("vscode", (copy) => {
              copy["watch"] = { ...releaseWatch, feedUrl: refused };
            }),
            "vscode",
          ),
        /must be a GitHub latest-release URL/,
        refused,
      );
    }
    // A json watch pointed at the releases API reads the release object itself
    // (ThinkRail's tag), which is the same transport: the pinned path and the
    // identifier fields are enforced there too, so the tag read cannot walk
    // back out of the guard.
    const tagWatch = {
      feedUrl: "https://api.github.com/repos/acme/app/releases/latest",
      format: "json",
      versionField: "tag_name",
      versionPattern: "^(\\d+)$",
    };
    assert.deepEqual(
      validateAppImage(mutated("vscode", (copy) => { copy["watch"] = tagWatch; }), "vscode").watch,
      tagWatch,
    );
    for (const refused of [
      "https://api.github.com/repos/acme/app/releases",
      "https://api.github.com/repos/acme/app/releases/latest/hop",
    ]) {
      assert.throws(
        () =>
          validateAppImage(
            mutated("vscode", (copy) => {
              copy["watch"] = { ...tagWatch, feedUrl: refused };
            }),
            "vscode",
          ),
        /must be a GitHub latest-release URL/,
        refused,
      );
    }
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = { ...tagWatch, versionField: "id" };
          }),
          "vscode",
        ),
      /versionField must be tag_name or name/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = { ...tagWatch, repo: "other/app" };
          }),
          "vscode",
        ),
      /does not match watch\.repo/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = {
              feedUrl: "https://api.avakot.org/lg/manifest.json",
              format: "json",
              versionPattern: "^(\\d+)$",
            };
          }),
          "vscode",
        ),
      /versionField is required when format is "json"/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = { feedUrl: "https://example.com/x", format: "rss", versionPattern: "^(\\d+)$" };
          }),
          "vscode",
        ),
      /watch\.format: Invalid option/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = {
              feedUrl: "https://example.com/releases.atom",
              format: "atom",
              versionPattern: "^(\\d+)$",
              versionField: "version",
            };
          }),
          "vscode",
        ),
      /versionField requires format "json"/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = { ...releaseWatch, versionField: "version" };
          }),
          "vscode",
        ),
      /versionField requires format "json"/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["watch"] = {
              feedUrl: "https://api.avakot.org/lg/manifest.json",
              format: "json",
              versionField: "a..b",
              versionPattern: "^(\\d+)$",
            };
          }),
          "vscode",
        ),
      /must be a dotted field path/,
    );
  });

  it("rejects a Wayland switch on an app that opted out of the rule", () => {
    // The hook that reads the switch is not installed for an opt-out, so a
    // declared backend there would be a field nothing honours.
    assert.throws(
      () =>
        validateDescriptor(
          mutated("thinkrail", (copy) => {
            copy["waylandBackend"] = "gdk";
          }),
          "thinkrail",
        ),
      /waylandBackend is set on an app that opts out of the rule/,
    );
    assert.throws(
      () =>
        validateDescriptor(
          mutated("vscode", (copy) => {
            copy["waylandBackend"] = "gtk";
          }),
          "vscode",
        ),
      /waylandBackend: Invalid option/,
    );
    // Absent means on, and the descriptor a consumer reads says so: one
    // boolean rather than a value that is sometimes missing.
    assert.equal(loadAppImageDescriptor("zed").waylandOnly, true);
    assert.equal(loadAppImageDescriptor("thinkrail").waylandOnly, false);
  });
});

describe("descriptor env and output lines", () => {
  it("emits the workflow variables", () => {
    const env = new Map(
      descriptorLines(loadAppImageDescriptor("little-genius"), "env").map((line) => {
        const [key = "", ...rest] = line.split("=");
        return [key, rest.join("=")] as [string, string];
      }),
    );
    assert.equal(env.get("APP_ID"), "little-genius");
    assert.equal(env.get("APP_CASK"), "little-genius");
    // The watch block is the API's input; the tap never reads it, so it is not
    // exported to CI.
    assert.equal(env.has("WATCH"), false);
    assert.equal(env.get("TAG_PREFIX"), "little-genius-v");
    assert.equal(env.get("SOURCE_DIR"), "packaging/apps/little-genius");
    assert.equal(env.get("BUILD_COMMAND"), "./build.sh");
    assert.equal(env.get("DEBLOAT_ARGS"), "--add-common --prefer-nano webkit2gtk-4.1-mini gdk-pixbuf2-mini");
    assert.equal(env.get("APP_ARCHITECTURES"), '["amd64"]');
    // The webkit closure, tray indicator and OpenSSL 3 sonames are build-time-only
    // packages.
    assert.equal(env.get("BUILD_PACKAGES"), "libayatana-appindicator openssl-3");
  });

  it("emits an empty build package list when an app declares none", () => {
    const lines = descriptorLines(loadAppImageDescriptor("opencode-desktop"), "env");
    assert.ok(lines.includes("BUILD_PACKAGES="));
  });

  it("emits lowercase keys for job outputs", () => {
    const littleGenius = loadAppImageDescriptor("little-genius");
    const lines = descriptorLines(littleGenius, "output");
    assert.ok(lines.includes("id=little-genius"));
    assert.ok(lines.includes("cask=little-genius"));
    assert.ok(lines.includes("asset_prefix=little-genius"));
    assert.ok(lines.every((line) => /^[a-z_]+=/.test(line)));
  });
});
