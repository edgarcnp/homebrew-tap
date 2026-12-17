// The run record prefers the failure code a failing job wrote for itself over
// the report job's stage heuristic. The pickup and merge now live in
// internal/ci (fbr ci report): the workflow only points it at the downloaded
// fragments, and the Go command walks report-codes/ recursively so both the
// per-artifact and flat download layouts are found.

import assert from "node:assert/strict";
import * as fs from "node:fs";
import * as path from "node:path";
import { describe, it } from "node:test";
import { REPO_ROOT } from "../../lib/core/paths.ts";

const WORKFLOW = path.join(REPO_ROOT, ".github", "workflows", "build-appimage.yml");
const CI_REPORT = path.join(REPO_ROOT, "packaging", "internal", "ci", "report.go");

function stepBody(name: string): string {
  const lines = fs.readFileSync(WORKFLOW, "utf8").split("\n");
  const start = lines.findIndex((line) => line.includes("- name: " + name));
  assert.ok(start >= 0, "build-appimage.yml has no \"" + name + "\" step");
  const body: string[] = [];
  for (const [index, line] of lines.entries()) {
    if (index < start) continue;
    if (index > start && /^ {0,6}\S/.test(line)) break;
    body.push(line);
  }
  return body.join("\n");
}

describe("failure-fragment pickup", () => {
  it("delegates the pickup to fbr ci report over report-codes/", () => {
    const body = stepBody("Write the run record");
    assert.ok(body.includes('fbr ci "${args[@]}"'));
    assert.match(body, /args=\(report /);
    assert.match(body, /--fragments-dir report-codes/);
    assert.ok(body.includes('--download-outcome "${DOWNLOAD_OUTCOME}"'));
    assert.ok(body.includes('--detect-failure-code "${DETECT_FAILURE_CODE}"'));
  });

  it("walks report-codes recursively and sorts the fragments deterministically", () => {
    const source = fs.readFileSync(CI_REPORT, "utf8");
    assert.match(source, /filepath\.WalkDir\(/);
    assert.match(source, /entry\.Name\(\) == "report-code\.json"/);
    assert.match(source, /sort\.Strings\(found\)/);
  });

  it("keeps the missing-fragment warnings in the Go report command", () => {
    const source = fs.readFileSync(CI_REPORT, "utf8");
    assert.match(source, /the detect job uploaded a failure code, but none arrived/);
    assert.match(source, /the build job failed, but no failure code arrived/);
    assert.match(source, /failure-code download outcome: %s; files found: %d/);
  });
});
