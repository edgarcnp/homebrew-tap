# Contract fixtures

Golden fixtures captured from the frozen pre-rewrite CLI at the start of the Go
rewrite and kept as the external contract corpus for `packaging/CONTRACTS.md`.
Go tests check the current CLI against them. Do not regenerate them casually;
a change here is a contract change.

| File | Produced by | Notes |
| --- | --- | --- |
| `descriptor-schema.json` | `tapbuild descriptor-schema` | Generated JSON Schema; validation behavior over the descriptor corpus is the contract. |
| `descriptor-example.json` | `tapbuild descriptor --app <app>` | Validated descriptor with defaults applied, pretty JSON. |
| `descriptor-example.env` / `descriptor-example.output` | `tapbuild descriptor-env --app <app> --format env\|output` | CI projection `KEY=VALUE` lines. |
| `run-report.json` / `run-report-public.json` | `tapbuild report --app <app> --phase failed --stage build --code BUILD_FAILED --message "build failed" --run-id 42 --run-attempt 2 --output <tmp> --public-output <tmp> --event-id 3f2504e0-4f89-41d3-9a0c-0305e82c3301 --request-id req-123 --resolved-version 1.33.0 --cask-version 1.32.0 --evidence reason=test` | Same invocation; only `request_id` differs (null in the public copy). `finished_at` is volatile — tests normalize it. |
| `failure-fragment.json` / `failure-fragment.stderr.txt` | `tapbuild descriptor --app no-such-app --failure-out <tmp>/failure-fragment.json` | Exit status 1; stdout empty; stderr captured in the `.stderr.txt` file. |
| `cask-example-before.rb` / `cask-example-after.rb` | copy of a cask at capture, then `tapbuild cask --action set-version --tap <tmp> --app <app> --version 1.33.1 --sha256-x86-64 aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | Only the version and sha256 stanzas change; formatting is preserved. |
