# Exploratory pass: unused code, design rules and SARIF paths (2026-12-05)

Five bugs confirmed and filed: [#337](https://github.com/quality-gates/messgo/issues/337),
[#338](https://github.com/quality-gates/messgo/issues/338),
[#339](https://github.com/quality-gates/messgo/issues/339),
[#340](https://github.com/quality-gates/messgo/issues/340),
[#341](https://github.com/quality-gates/messgo/issues/341). No product code changed.

## Build, setup and evidence

- Commit `6bb942b0c87ec93ba5aea299a4a17098ca058437`, built with
  `GOFLAGS=-mod=readonly go build -o messgo ./cmd/messgo` (`messgo dev`), go1.26.6, darwin/arm64.
- The module has no external dependencies and no `go.sum`, so there was nothing to install.
- Fixtures and logs were written in a `mktemp -d "$TMPDIR/et.XXXXXX"` scratch directory.
  The scripts and captured output kept below are the only copies published. The build output stayed in this run's worktree.
- The SARIF checks used the schema from `https://json.schemastore.org/sarif-2.1.0.json`
  (SHA-256 `c96eb2d311c37b0a38cbd18c52d79a68f778bbd2d831abed7412d9850740f785`, not committed) and
  `jsonschema` fetched by `uv` (unpinned) through the shared tool download cache.

| Evidence | Contents |
| :--- | :--- |
| [replay.sh](2026-12-05-unused-design-sarif-evidence/replay.sh) | `replay.sh /abs/messgo /abs/empty-dir [schema.json]`: every confirmed bug, its controls and deletion checks |
| [replay-output.txt](2026-12-05-unused-design-sarif-evidence/replay-output.txt) | Captured output. Two runs from empty directories were byte-identical |
| [journeys.sh](2026-12-05-unused-design-sarif-evidence/journeys.sh) | `journeys.sh /abs/messgo /abs/empty-dir`: ordinary paths and variations |
| [journeys-output.txt](2026-12-05-unused-design-sarif-evidence/journeys-output.txt) | Captured output. Two runs were identical after replacing the run directory with `$DIR` |
| [journeys-schema-validation.txt](2026-12-05-unused-design-sarif-evidence/journeys-schema-validation.txt) | Schema validation (declared Draft 7, with format checks) of the journey 3 SARIF report |
| [uri_check.py](2026-12-05-unused-design-sarif-evidence/uri_check.py), [validate_sarif.py](2026-12-05-unused-design-sarif-evidence/validate_sarif.py) | SARIF checkers used by the replay |

`go run` output in `replay-output.txt` has log timestamps stripped. Deletion checks
remove the reported declaration from a copy and append `var _ = fmt.Sprint`, so an
unused import cannot be the reason for a result.

## Journeys

| # | User goal and oracle | State | Outcome |
| :--- | :--- | :--- | :--- |
| 1 | Delete dead code reported by `unusedcode`. Oracle: [docs/rules.md](../rules.md) and the Go compiler and runtime | Explored | #337, #338, #339 |
| 2 | Adopt the `design` ruleset and tune it with a custom ruleset. Oracle: documented rules and properties, Go semantics | Explored | #340 |
| 3 | Apply a team ruleset in CI and consume the reports. Oracle: [docs/usage.md](../usage.md) options and exit codes, SARIF 2.1.0 schema | Explored | #341 |

Exercised without a confirmed failure:

- Journey 1: the mixed fixture's method values, method expressions, `sort.Interface`
  implementation, closures, type switch and constant array size drew no findings.
  A top-level named interface and a selector without a pointer conversion are clean controls.
- Journey 2: `GlobalVariable`, `ExitExpression`, `GotoStatement`, `CountInLoopExpression`,
  `DevelopmentCodeFragment` and `EmptyCatchBlock` ran on an ordinary fixture; shadowed
  locals did not trigger `GlobalVariable`, and a shadowed `os` did not trigger `ExitExpression`.
  Custom `maximum`, `unwanted-functions` and `report-immutable` properties took effect,
  as did `--only` and `--disable`.
- Journey 3: overlapping inputs were deduplicated; `<exclude-pattern>`, `--exclude`,
  `--minimumpriority`, an explicitly named excluded file, an absolute path, a parse error (exit 3),
  `--ignore-errors-on-exit` with violations (exit 2), a missing path and a report file that is a
  directory (exit 1) behaved consistently with the usage guide. `--exclude=value` and
  `--maximumpriority=4` were rejected as unknown options; the guide shows the space-separated form.
  `github`, `gitlab`, `checkstyle` and `sarif` output was produced. Schema validation of the
  journey 3 SARIF report found one error, the unencoded `my pkg/a #1.go` URI (#341).

## Confirmed bugs

Each was reproduced in two clean replays. Expected and actual output for every case is in
[replay-output.txt](2026-12-05-unused-design-sarif-evidence/replay-output.txt).
Starting state for all: an empty directory holding only the fixture module written by `replay.sh`.

### #337: interfaces that are not top-level named types do not count as method use

- **Impact:** the default `go` gate fails on valid code. Following the advice breaks the build or silently changes behaviour.
- **Replay:** section "Bug 1"; `messgo ./assert text unusedcode`.
- **Expected:** no finding, because `docs/rules.md` counts any interface declared in the package.
- **Actual:** `UnusedPrivateMethod`, exit 2, for an interface in a type assertion, type-switch case, constraint, slice literal, struct field or function-local type. The top-level control exits 0.
- **Deletion:** assertion prints `not flushable`; type switch prints nothing; constraint, literal, struct field and local type fail to compile.

### #338: members used through a pointer conversion are reported unused

- **Impact:** valid code fails the gate; deleting the member breaks the build.
- **Replay:** section "Bug 2"; `messgo ./ptrfield text unusedcode`.
- **Expected:** a selector on `(*view)(x)` uses `view`'s member.
- **Actual:** `UnusedPrivateField` or `UnusedPrivateMethod`, exit 2, for direct selection and for a variable initialised from the conversion (of `nil` or a pointer to another type) and then used for a field read or method call. The `&view{}` control is clean.
- **Deletion:** `v.show undefined`; emptying `view` gives `cannot convert`.

### #339: fields required by a struct conversion are reported unused

- **Impact:** valid code fails the default gate; removing the fields breaks the build.
- **Replay:** section "Bug 3"; `messgo ./convert text unusedcode`.
- **Expected:** no finding for fields that `View(d)` copies into fields that are read.
- **Actual:** `UnusedPrivateField` for `dto.a` and `dto.b`, exit 2.
- **Deletion:** `cannot convert d (variable of struct type dto) to type View`.

### #340: `DevelopmentCodeFragment` ignores identifier case

- **Impact:** user functions `Print`/`Println` and dot-imported `fmt.Println` fail the default gate.
- **Replay:** section "Bug 4"; `messgo ./userfunc text go`.
- **Expected:** `Print` and `Println` differ from the unwanted builtins `print` and `println`.
- **Actual:** findings, exit 2. The qualified `fmt.Println` control exits 0.

### #341: SARIF `artifactLocation.uri` is a raw path

- **Impact:** paths with spaces, `#` or `%` produce invalid URI references; `my pkg/a#1.go` resolves to the non-existent `my pkg/a`.
- **Replay:** section "Bug 5"; `messgo . sarif go`.
- **Expected:** percent-encoded URI references, as the schema's `"format": "uri-reference"` requires.
- **Actual:** both URIs fail the format check; one resolves to no file. Validation with the schema's declared Draft 7 and format checks reports 2 errors on the replay report.
- **Correction to earlier coverage:** the [2026-10-10 pass](2026-10-10-naming-and-report-context.md) validated SARIF with a Draft 4 validator, which does not check `uri-reference`. SARIF should be validated with the draft the schema declares, with format checks enabled.

## Prior reports and rejections

Open and closed issues were searched before filing. No duplicate was found. Nearest:
#70, #71, #330 (other unused-member cases), #223 (`DevelopmentCodeFragment` qualified names),
#50 and #258 (other SARIF schema errors). The only issue labelled `wontfix` seen in these
searches, #22, is a release task. `docs/adr` holds no relevant rejection.

## Unresolved candidates

None.

## Usability observations (not filed)

| Observation (fixture in `journeys.sh`) | Suggestion |
| :--- | :--- |
| A user function `print`, a `println` parameter and a local `len` are flagged as the builtins (`shadowfn`, `shadowlocal`). Matching appears lexical | Document it, or skip shadowed names |
| `EmptyCatchBlock` flags `if n.next != nil {}` on a non-error pointer and the message says `err` (`nilptr`). A source comment says matching any nil comparison is deliberate | Make the message neutral |
| `if e := work(); e != nil { ; }`, a block holding only an empty statement, draws no `EmptyCatchBlock` (`j2`, line 53) | Treat empty statements as empty |
| `os.Exit` and `println` inside a package-level function literal are not reported (`lit`) | Document or cover package-level literals |
| `log.Fatalf` outside `main` and `debug.PrintStack` were not reported (`fatal`) | None; neither is documented as covered |
| With `report-immutable`, the read-only `ErrX` is called a "mutable global variable" (`j2d`) | Adjust the message |
| `--minimumpriority 1` filtering every rule exits 0 with no output (`pkg/b.go` case) | Warn that no rules ran |

## Blocked, unexplored and limitations

- Nothing selected was blocked.
- Unexplored in this pass: `explicitness` rulesets, `codesize` metrics, `naming`, `cleancode`,
  `controversial`; `xml`, `json`, `html` and `ansi` reports; Docker, Homebrew and release
  archives; git hooks; Linux and Windows.
- No report was uploaded to GitHub code scanning, GitLab or a Checkstyle consumer, so the
  effect of #341 on a specific consumer is not verified.
- The SARIF processing-error URI path was read in source but not replayed with a special-character path.
- Source leads in the issues are not verified root causes.
- Only small purpose-built modules were analysed.

## Tool failures and deviations

- The first schema validation used a Draft 4 validator although the schema declares Draft 7, and
  reported 0 errors. Independent review caught it; the checker now picks the declared draft, and
  both scripts were rerun in the scratch directory.
- Some early shell globs did not match under zsh; they were rerun with explicit paths.
- An early journey 1 command also ran an already-built `messgo` from the previous directory, read-only, with identical output.
- No temporary script, fixture or log was written outside the scratch directory.

## Cleanup

The pass started no background process, container or port. Its resources were the scratch
directory, one git worktree and the binary built in it. They are removed after this report lands.
