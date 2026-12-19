# `tapbuild` CLI

```
tapbuild list-apps [--json] [--kind appimage|font]
                                             app ids; --kind filters to the
                                             apps with (or without) a build
tapbuild resolve-app --name X                     app name -> app id
tapbuild descriptor --app X [--field a.b]         validated descriptor (or one field)
tapbuild descriptor-schema                        JSON Schema for app.json (editor validation)
tapbuild descriptor-env --app X [--format env|output]
                                             KEY=VALUE lines for $GITHUB_ENV/$GITHUB_OUTPUT
tapbuild build --app X [--repo D] [--failure-out F]
                                             run the Go AppImage build pipeline
tapbuild check --all [--repo D]                   validate every descriptor, CI projection,
                                             schema export and cask
tapbuild check-desktop-entries --app X [--applications-dir D] [--repo D]
                                             require exactly one installed desktop entry for the app
tapbuild pin-builder-image --pins-file F --image-ref R
                                             rewrite the pinned builder image ref in pins.json
tapbuild verify-builder-image --pinned-ref R --sha-ref S --commit C --source-url U
                                             verify a pushed builder image's labels and sha tag
tapbuild ci plan-apps --requested X|all [--repo D]
                                             GITHUB_OUTPUT lines for the build app list
tapbuild ci matrix --app X [--repo D]             pinned builder image + build matrix
tapbuild ci source --source-repo R --source-owner O
                                             choose the upstream repo (repo=...)
tapbuild ci detect --app X [--tap D] [--source-dir D]
     [--requested-version V] [--force-build] [--repository R]
                                             resolve and gate across architectures
tapbuild ci report --requested-app X --run-id N --run-attempt A
     --output F [--public-output F] [--app X] [--fragments-dir D]
     [--download-outcome O] [--detect-failure-code C]
     [--detect-result S] [--build-result S] [--publish-result S]
     [--pin-cask-result S] [--skipped] [--repair-cask] [--not-ready]
     [--reason R] [--resolved-version V] [--cask-version V]
     [--request-id ID]                       merge fragments into the run record
tapbuild ci publish-rollback --tag T [--release-created]
     [--release-exists] [--tag-exists]       print the rollback action; message on stderr
tapbuild resolve --app X --arch A --requested-version V
     --output-dir D --metadata F
     [--metadata-only] [--failure-out F]     resolve the requested version; a missing
                                             artifact exits 8 (not-ready), a classified
                                             failure writes its verdict to F
tapbuild metadata --file F --field version|sha256|url|path
tapbuild gate --app X --requested-version V [--artifact-version V]
     [--release-exists] [--tap T]            cask gate decision; omit --artifact-version
                                             when resolve was not-ready, and the gate
                                             reports the typed not-ready skip
tapbuild report --app X --phase P --stage S --message M --run-id N
     --run-attempt A --output F [--code C] [--reason not-ready]
     [--event-id UUID] [--request-id ID] [--public-output F]
     [--resolved-version V] [--cask-version V]
     [--evidence k=v]...                     write the machine-readable run record the API
                                             reads; --phase is accepted|succeeded|failed|
                                             skipped, --event-id defaults to a fresh UUID,
                                             and --public-output is the artifact copy with
                                             request_id redacted
tapbuild retry-plan --reports-dir D --attempt N
     --conclusion S                          decide from a completed run's failed records
                                             whether the CI re-runs it; prints the plan
                                             JSON the retry workflow executes
tapbuild cask --action read|set-version|check     read, re-pin or check casks
     [--app X] [--tap T] [--version V]       set-version takes --version plus the
     [--sha256-x86-64 H] [--sha256-arm-64 H] checksum of each architecture the
     [--sha256 H]                            descriptor ships; an arch-independent
                                             font cask pins one --sha256 instead
tapbuild release-prune --prefix P --keep N TAGS   stale release versions to prune, oldest first
tapbuild release-cleanup --prefix P [--prefix P]... TAGS
                                             releases outside every current tag prefix
tapbuild release-notes --app X --asset-dir D      release-notes markdown
     [--upstream arch=SHA=URL]... [--output F]
tapbuild neutralize --app X --appdir D [--failure-out F]
                                             disable the in-AppDir updater; a surviving
                                             endpoint is classified as UPDATER_RESIDUAL
tapbuild finalize --app X --appdir D              write .env and install the hook
tapbuild render-desktop --app X --version V --appdir D
tapbuild arch --arch S                            arch spelling -> "<deb-arch> <appimage-arch>"
tapbuild version-compare A B                      dpkg-equivalent comparison (-1|0|1)
tapbuild version-compare --sort A B [C ...]       dpkg-order a list ascending, one per line
```

Every command declares its flags: an unknown or duplicate flag is a usage error
(exit 2), never silently ignored. A typed not-ready verdict exits 8 and writes
no failure fragment. A classified failure exits 3 (upstream unavailable), 4
(guard violation), 5 (checksum mismatch), 6 (updater residual) or 7 (upstream
conflict) and, when the caller passed `--failure-out`, leaves the run-record
fragment there. Every other failure exits 1, which the record reports
UNCLASSIFIED. `tapbuild ci` is the workflow-facing layer: its commands print
`GITHUB_OUTPUT` lines except `report` (prints the written output path on stdout
and warnings/landed files on stderr) and `publish-rollback` (prints the action
token on stdout and its human message on stderr).

## The run record

Each build answers with one JSON record per app and phase. The workflow POSTs
the full record, OIDC-authenticated, to the API's `/v1/homebrew/tap/event`
endpoint (written by `tapbuild report`); the concluding `succeeded`/`failed`/
`skipped` record is also uploaded as a public `run-report-<app>` artifact, the
input `retry.yml` reads. The phases are the API's contract: `accepted` goes out
from the plan job before planning can fail (this is how the API binds the
attempt to the run), and `succeeded`/`failed`/`skipped` conclude it from the
report job. A cask-only repair reports `succeeded`: the API treats the observed
cask pin as the truth. The record also carries `run_attempt`, `stage`, `class`,
`retryable` and `retry_after_seconds` for the CI's own retry decision; the API
ignores them. There is no `schema` field.

`request_id` is the API's correlation id for the dispatch that caused the run
(null for manual runs); it stays in the POSTed record, is redacted to null in
the artifact, and is never traced into logs. `event_id` is a UUID, fresh per
report and stable across delivery retries: delivery lives in
`.github/actions/deliver-report`, which fetches a fresh GitHub OIDC token
(audience `api.edgarcnp.dev`) for every attempt — a token may deliver one body
— and retries 429/5xx with the same body while 401, 413, 415 and 422 are
permanent. The API accepts tokens only from `refs/heads/main`,
`workflow_dispatch` runs of `dispatch.yml` or `build.yml`, and `workflow_call`
runs through `build.yml`/`dispatch.yml` (the reusable `build-appimage.yml`
itself declares only `workflow_call`).

A manual run has no request id, so it uploads its artifact but stays out of the
API's inbox. A manual run with no requested version resolves the cask pin. A
dispatched run resolves the version the API asked for; when the vendor has not
published that artifact yet, resolve returns a typed not-ready and the gate
reports a `skipped` record with `reason: "not-ready"` (the human `message` also
names it), and the API asks again later. A not-ready is **never** `failed`, and
the tap never builds an older version instead. The tap does not re-run skips:
`retry.yml` consumes the public copy and `tapbuild retry-plan` decides only on failed
records, from the record's own verdict:

- `phase`/`stage`/`code` — what happened, where, and why. `code` carries its
  own verdict (`class`, `retryable`, `retry_after_seconds`), so the retry plan
  needs no table from this repository. A `skipped` record may carry the typed
  `reason: not-ready`; the API reads that field to wait and ask again, never the
  human message.
- `evidence` — what the transport said, e.g. `http_status`,
  `retry_after_seconds`, `reason`, `rate_limited` on a transient failure. A
  value is one line of at most 256 bytes, and the serialized map at most 4096
  bytes; the API rejects a record beyond either bound, so `tapbuild report` and the
  failure-fragment writer refuse it first. The message is clamped at 2 KiB with
  a truncation marker, so an over-long one never costs the record; the whole
  body is capped at 64 KiB.
- `resolved_version` / `cask_version` — the resolved (requested) version and
  the cask pin.

A failure site writes a fragment (`{"code","message","stage"?,"evidence"?}`)
before exiting; the report job downloads the fragments and prefers the site's
verdict over its job-level fallback, logging the download's real outcome and
what landed on disk so a fragment that goes missing cannot change a verdict
without a trace. An absent record means the run died before
the report job could start (runner loss, cancellation), which is
infrastructure, not a verdict — and the one failure `retry.yml` re-runs without
a classification. The retry budget is `MaxAttempts` in `internal/retry/retry.go`
(initial run plus one re-run), and a record's `retry_after_seconds` paces the
next attempt, capped.
