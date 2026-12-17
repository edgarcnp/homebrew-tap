# Contract fixtures

Captured from the current TypeScript CLI at the start of the Go rewrite
(Phase 0), before any Go commands replaced behavior. They document the frozen
external contracts in `packaging/CONTRACTS.md` and feed the parity harness.
Do not regenerate them casually; a change here is a contract change.

| File | Produced by | Notes |
| --- | --- | --- |
| `descriptor-schema.json` | `bun packaging/bin/fbr.ts descriptor-schema` | Current Zod JSON Schema. Go must preserve validation behavior over the descriptor corpus, not byte-identical schema rendering. |
| `descriptor-zed.json` | `bun packaging/bin/fbr.ts descriptor --app zed` | Validated descriptor with defaults applied, pretty JSON. |
| `descriptor-env-zed.env` / `descriptor-env-zed.output` | `bun packaging/bin/fbr.ts descriptor-env --app zed --format env\|output` | CI projection `KEY=VALUE` lines. |
| `run-report.json` / `run-report-public.json` | `bun packaging/bin/fbr.ts report --app zed --phase failed --stage build --code BUILD_FAILED --message "build failed" --run-id 42 --run-attempt 2 --output <tmp> --public-output <tmp> --event-id 3f2504e0-4f89-41d3-9a0c-0305e82c3301 --request-id req-123 --resolved-version 1.33.0 --cask-version 1.32.0 --evidence reason=test` | Same invocation; only `request_id` differs (null in the public copy). `finished_at` is volatile — parity comparison normalizes it. |
| `failure-fragment.json` / `failure-fragment.stderr.txt` | `bun packaging/bin/fbr.ts descriptor --app no-such-app --failure-out <tmp>/failure-fragment.json` | Exit status 1; stdout empty; stderr captured in the `.stderr.txt` file. |
| `cask-zed-before.rb` / `cask-zed-after.rb` | copy of `Casks/zed.rb`, then `bun packaging/bin/fbr.ts cask --action set-version --tap <tmp> --app zed --version 1.33.1 --sha256-x86-64 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | Only the version and sha256 stanzas change; formatting is preserved. |
