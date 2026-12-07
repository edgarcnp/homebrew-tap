// The builder-image provenance check: the pin job pulls the image back from
// the registry and holds its OCI labels and sha-<short> tag to the commit that
// built it. DOCKER points at a stub, so every comparison runs here.

import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import { afterEach, beforeEach, describe, it } from "node:test";
import { REPO_ROOT } from "../../lib/core/paths.ts";

const SCRIPT = path.join(REPO_ROOT, "packaging", "scripts", "verify-builder-image.sh");
const COMMIT = "0123456789abcdef0123456789abcdef01234567";
const SOURCE = "https://github.com/edgarcnp/homebrew-tap";
const NAME = "ghcr.io/edgarcnp/fbr-builder-base";
const VERSION = "2026.12.07.108";
const DIGEST = `sha256:${"b".repeat(64)}`;
const PINNED = `${NAME}:${VERSION}@${DIGEST}`;
const SHA_REF = `${NAME}:sha-${COMMIT.slice(0, 7)}`;

const FAKE_DOCKER = [
  "#!/usr/bin/env bash",
  "set -euo pipefail",
  'case "${1:-}" in',
  "  pull) exit 0 ;;",
  "  inspect)",
  '    format="$3"',
  '    case "${format}" in',
  "      *RepoDigests*) printf '%s\\n' \"${FAKE_REPO_DIGEST:?}\" ;;",
  "      *revision*) printf '%s\\n' \"${FAKE_REVISION:?}\" ;;",
  "      *version*) printf '%s\\n' \"${FAKE_VERSION:?}\" ;;",
  "      *source*) printf '%s\\n' \"${FAKE_SOURCE:?}\" ;;",
  "      *) exit 2 ;;",
  "    esac",
  "    ;;",
  "  *) exit 2 ;;",
  "esac",
].join("\n") + "\n";

let dir: string;
let docker: string;

function run(
  pinned = PINNED,
  shaRef = SHA_REF,
  commit = COMMIT,
  source = SOURCE,
  env: Record<string, string> = {},
): { status: number | null; stdout: string; stderr: string } {
  const result = spawnSync("bash", [SCRIPT, pinned, shaRef, commit, source], {
    encoding: "utf8",
    env: {
      ...process.env,
      DOCKER: docker,
      FAKE_REVISION: COMMIT,
      FAKE_VERSION: VERSION,
      FAKE_SOURCE: SOURCE,
      FAKE_REPO_DIGEST: `${NAME}@${DIGEST}`,
      ...env,
    },
  });
  return { status: result.status, stdout: result.stdout ?? "", stderr: result.stderr ?? "" };
}

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "fbr-verify-image-"));
  docker = path.join(dir, "docker");
  fs.writeFileSync(docker, FAKE_DOCKER, { mode: 0o755 });
});

afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
});

describe("verify-builder-image.sh", () => {
  it("accepts the image this commit and version tag name", () => {
    const result = run();
    assert.equal(result.status, 0, result.stderr);
    assert.match(result.stderr, /is 0123456789abcdef0123456789abcdef01234567's image/);
  });

  it("rejects an image built from another commit", () => {
    const result = run(PINNED, SHA_REF, COMMIT, SOURCE, { FAKE_REVISION: "f".repeat(40) });
    assert.equal(result.status, 1);
    assert.match(result.stderr, /was built from f{40}, not 0123/);
  });

  it("rejects a version label that does not match the tag", () => {
    const result = run(PINNED, SHA_REF, COMMIT, SOURCE, { FAKE_VERSION: "2026.11.30.7" });
    assert.equal(result.status, 1);
    assert.match(result.stderr, /declares version 2026\.11\.30\.7, and this tag is 2026\.12\.07\.108/);
  });

  it("rejects an image that declares another source repository", () => {
    const result = run(PINNED, SHA_REF, COMMIT, SOURCE, { FAKE_SOURCE: "https://github.com/edgarcnp/other" });
    assert.equal(result.status, 1);
    assert.match(result.stderr, /declares source https:\/\/github\.com\/edgarcnp\/other/);
  });

  it("rejects a sha tag that resolves to another digest", () => {
    const result = run(PINNED, SHA_REF, COMMIT, SOURCE, {
      FAKE_REPO_DIGEST: `${NAME}@sha256:${"c".repeat(64)}`,
    });
    assert.equal(result.status, 1);
    assert.match(result.stderr, /resolves to .*sha256:c{64}, not .*sha256:b{64}/);
  });

  it("rejects a sha tag from another image", () => {
    const result = run(PINNED, "ghcr.io/edgarcnp/other:sha-0123456");
    assert.equal(result.status, 1);
    assert.match(result.stderr, /sha tag does not belong to ghcr\.io\/edgarcnp\/fbr-builder-base/);
  });

  it("rejects a ref that is not pinned", () => {
    const result = run(`${NAME}:latest`);
    assert.equal(result.status, 1);
    assert.match(result.stderr, /not a pinned image reference/);
  });
});
