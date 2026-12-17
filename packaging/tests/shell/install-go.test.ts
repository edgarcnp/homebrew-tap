// install-go.sh downloads and verifies the pinned Go toolchain, then cleans up
// its scratch directory on exit. The stubs keep the tests offline while still
// exercising the download, checksum and trap-cleanup paths.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { test } from "node:test";
import { REPO_ROOT } from "../../lib/core/paths.ts";

const SCRIPT = path.join(REPO_ROOT, "packaging", "scripts", "install-go.sh");

function writeStub(dir: string, name: string, body: string): void {
  const file = path.join(dir, name);
  fs.writeFileSync(file, body);
  fs.chmodSync(file, 0o755);
}

interface Fixture {
  dir: string;
  tmp: string;
  dest: string;
  run: () => { status: number | null; stderr: string; stdout: string };
}

function fixture(sha256sum: string): Fixture {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-install-go-"));
  const stubs = path.join(dir, "bin");
  const tmp = path.join(dir, "tmp");
  const dest = path.join(dir, "dest");
  fs.mkdirSync(stubs);
  fs.mkdirSync(tmp);
  writeStub(
    stubs,
    "uname",
    `#!/bin/sh
echo x86_64
`,
  );
  writeStub(
    stubs,
    "curl",
    `#!/bin/sh
out=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-o" ]; then
    out="$2"
    shift 2
    continue
  fi
  shift
done
: > "$out"
`,
  );
  writeStub(stubs, "sha256sum", sha256sum);
  writeStub(
    stubs,
    "tar",
    `#!/bin/sh
dir=""
while [ "$#" -gt 0 ]; do
  if [ "$1" = "-C" ]; then
    dir="$2"
    shift 2
    continue
  fi
  shift
done
mkdir -p "$dir/go/bin"
printf '#!/bin/sh\nif [ "$1" = "env" ]; then echo go1.27.5; else echo "go version go1.27.5"; fi\n' > "$dir/go/bin/go"
chmod 0755 "$dir/go/bin/go"
`,
  );
  return {
    dir,
    tmp,
    dest,
    run: () =>
      spawnSync("bash", [SCRIPT, dest], {
        encoding: "utf8",
        env: {
          ...process.env,
          PATH: `${stubs}:${process.env.PATH ?? ""}`,
          TMPDIR: tmp,
        },
      }),
  };
}

test("install-go.sh installs the toolchain and cleans its scratch directory", () => {
  const { dir, tmp, dest, run } = fixture(`#!/bin/sh
cat >/dev/null
exit 0
`);
  try {
    const result = run();
    assert.equal(result.status, 0, result.stderr);
    assert.equal(
      spawnSync(path.join(dest, "go", "bin", "go"), ["env", "GOVERSION"], {
        encoding: "utf8",
      }).stdout.trim(),
      "go1.27.5",
    );
    assert.deepEqual(fs.readdirSync(tmp), []);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test("install-go.sh rejects a checksum mismatch and cleans up", () => {
  const { dir, tmp, dest, run } = fixture(`#!/bin/sh
cat >/dev/null
exit 1
`);
  try {
    const result = run();
    assert.notEqual(result.status, 0);
    assert.match(result.stderr, /Go archive checksum mismatch/);
    assert.equal(fs.existsSync(path.join(dest, "go")), false);
    assert.deepEqual(fs.readdirSync(tmp), []);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
