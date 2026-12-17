// The app build.sh shims route to the Go binary when FBR_BIN is set and keep
// the legacy shell pipeline as the default until the Phase 4 workflow cutover.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import { REPO_ROOT } from "../../lib/core/paths.ts";

test("build.sh routes to the Go build command when FBR_BIN is set", () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-shim-"));
  const log = path.join(dir, "args");
  const bin = path.join(dir, "fbr");
  fs.writeFileSync(bin, "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$FBR_SHIM_LOG\"\n");
  fs.chmodSync(bin, 0o755);
  try {
    const shim = path.join(REPO_ROOT, "packaging", "apps", "zed", "build.sh");
    const result = spawnSync("bash", [shim], {
      encoding: "utf8",
      env: { ...process.env, FBR_BIN: bin, FBR_SHIM_LOG: log },
    });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(fs.readFileSync(log, "utf8"), "build --app zed\n");
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
