import assert from "node:assert/strict";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { describe, it } from "node:test";
import { listApps, loadAppImageDescriptor } from "../../lib/descriptor/index.ts";
import { renderDesktopEntry, writeDesktopEntry } from "../../lib/pipeline/render.ts";

describe("renderDesktopEntry", () => {
  it("renders every app's real template", () => {
    for (const app of listApps("appimage")) {
      const descriptor = loadAppImageDescriptor(app);
      const rendered = renderDesktopEntry(descriptor, "1.2.3");
      assert.doesNotMatch(rendered, /__[A-Z_]+__/);
      const lines = rendered.split("\n");
      assert.ok(lines.includes(`Name=${descriptor.displayName}`), `${app}: Name line`);
      assert.ok(lines.includes(`Comment=${descriptor.comment}`), `${app}: Comment line`);
      assert.ok(lines.includes(`Icon=${descriptor.cask}`), `${app}: Icon line`);
      assert.match(rendered, /^Exec=/m);
      assert.match(rendered, /^Type=Application$/m);
      assert.match(rendered, /^X-AppImage-Version=1\.2\.3$/m);
      assert.equal(rendered.endsWith("\n"), true);
    }
  });

  it("substitutes literals without regex or sed escaping", () => {
    const descriptor = { ...loadAppImageDescriptor("vscode"), displayName: "Code & Co. / [x]" };
    const rendered = renderDesktopEntry(descriptor, "1.0.0");
    assert.match(rendered, /^Name=Code & Co\. \/ \[x\]$/m);
  });

  it("rejects unsafe versions and missing templates", () => {
    const descriptor = loadAppImageDescriptor("vscode");
    assert.throws(
      () => renderDesktopEntry(descriptor, "1.0.0\nPath=/etc"),
      /newlines or NUL/,
    );
    assert.throws(
      () => renderDesktopEntry(descriptor, "1.0.0;rm -rf /"),
      /Unsafe desktop entry version/,
    );
    assert.throws(
      () => renderDesktopEntry({ ...descriptor, desktopTemplate: "templates/absent.desktop" }, "1.0.0"),
      /Missing desktop template/,
    );
  });
});

describe("writeDesktopEntry", () => {
  it("writes a 0644 desktop entry", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-render-"));
    try {
      const destination = path.join(dir, "vscode.desktop");
      writeDesktopEntry(loadAppImageDescriptor("vscode"), "1.2.3", destination);
      assert.equal(fs.statSync(destination).mode & 0o777, 0o644);
      assert.match(fs.readFileSync(destination, "utf8"), /^Name=Visual Studio Code$/m);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
