# Changelog

All notable changes to this project will be documented here.

Format follows [Keep a Changelog](https://keepachangelog.com/en/1.0.0/). This project uses [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added
- An exploratory report and replay cover unused-member findings, design rules and SARIF paths (#337-#341).
- A CLI contract test compares findings for equivalent parenthesized Go forms.
- An exploratory report and replay cover CLI policy and JSON reports.
- A verification skill checks bounded promoted selectors against Go's type checker.

### Changed
- `IdenticalBranches` formats each non-empty branch at most once. This speeds up large switches and keeps the same findings in the same order (#297).

### Fixed
- Resolve a pointer conversion such as `(*T)(x)` to `T`, directly or through an assigned variable, so `UnusedPrivateField` and `UnusedPrivateMethod` no longer report members used through the conversion. The explicitness rules now follow method calls through such a conversion, so a caller can gain findings that come from the method (#338).
- Fix `UnusedPrivateMethod` false positives for methods required by interfaces that are not top-level named types. Interface methods are now collected from every interface type in the package — type assertions, type switches, generic constraints, composite literals, struct fields, signatures, and function-local declarations — so such methods count as used when their signature matches (#337).
- Resolve dot-imported package calls (`import . "os"`, `import . "syscall"`, `import . "fmt"`) in `model.Calls`, `ExitExpression`, and `explicitness` so bare exported calls like `Exit(1)` and `Println(1)` are detected just like qualified calls (#332).
- Report caller-visible field writes through slice-of-struct elements (`s[i].Field`) as `ImplicitOutput` in `explicitness` and `explicitness-strict`. Slice indexing now resolves the element type, and an index or field selection through shared storage preserves its outer storage and parameter origin (#331).
- Allow 180 seconds per test execution in the pre-push mutation check. The CLI explicitness golden test on the model package legitimately takes 68-134 seconds on a shared host, so the previous 30-second timeout made the mandatory hook fail on coverage collection before any mutant ran (follow-up to #331, #316).
- Resolve member uses through generic function calls and generic struct instantiations, so `UnusedPrivateField` and `UnusedPrivateMethod` no longer report members accessed via type-parameter substitution (#330).
- Treat calls through unmodelled embedded types as unknown when they could hide or compete with local methods (#319).
- Resolve promoted methods through same-package generic type aliases, preserving caller-visible effects (#313).
- Reject conflicting direct rule definitions even when inherited rules or overrides appear first (#312).
- Resolve promoted selectors by Go embedding depth and field shadowing (#308, #310).
- The pre-push mutation check now allows 30 seconds for each test execution,
  matching CI. Coverage failures no longer report a low mutation score (#316).
- Reject conflicting explicit rule overrides regardless of inherited-rule order (#309).
- Fixed effective line counts for block and line comments containing carriage returns (#311).
- Fixed CLI and source-discovery tests when the temporary directory has a symlinked path (#305, #306).
- Fixed explicitness analysis rebuilding the effect graph for every function
  in a file. One graph per file now serves every function, so long call
  chains no longer take cubic time.

## [0.5.13] - 2026-11-07

### Changed
- Centralized report file grouping and format-specific severity mappings without changing output (#168).
- Extracted source discovery from the runner and compiled ruleset exclude patterns once per discovery call (#221).

## [0.5.12] - 2026-11-02

### Added
- Added an exploratory report and replay for the CLI gate, JSON reports, and explicitness rulesets.

### Changed
- Removed the unused name-only member index and interface-method name cache. Typed member analysis and interface signature matching are unchanged (#165).
- Reuse callee storage summaries in `explicitness` instead of expanding the
  call tree at every call site. Summaries preserve argument aliases, captures,
  caller-specific allocations, named-result types, and strict receiver policy;
  recursive summaries converge through dependency-driven fixed points (#292).
- Derived the built-in ruleset catalogue from embedded XML for loading, help,
  and rule-owner resolution. Removed stale repo-root `rulesets/` copies so
  canonical references use current built-ins when run from this repository (#290).
- Moved CBO type dependency queries into the AST model and exposed parameter
  type expressions. CBO now includes named types inside callbacks, anonymous
  structs, and interfaces without parsing formatted type strings (#222).

### Fixed
- Fixed `ImplicitOutput` labeling ambient locals without a parameter origin as
  parameters. Receiver aliases now follow direct receiver write classification:
  `UnknownEffect` in non-strict mode and receiver outputs in strict mode (#286).

## [0.5.11] - 2026-10-18

### Added
- Added an exploratory testing report for the recommended gate, explicitness
  effect classification, and the Docker entrypoint, with a replay script for
  findings #275–#279.
- Added native explicitness effect summaries for Go. Resolved same-package
  calls now propagate `ImplicitInput`, `ImplicitOutput`, and `UnknownEffect`
  to a fixed point; function literals keep their own execution owner; shallow
  copies retain shared reachable storage; and unresolved callbacks or opaque
  calls remain unknown.
- Added `<module>` ownership for package initialization and effect transfer
  from invoked `defer` and `go` function literals while preserving their
  separate `<lambda>` owners.

### Fixed
- Fixed `explicitness` naming a local alias as a parameter in
  `ImplicitOutput`. After `q := p`, a write through `q` (or through
  `t := s`, a `slices.Clone` result, or an alias passed to a writing helper)
  now reports "write through parameter p", once for each parameter the alias
  may share storage with. A parameter whose type cannot share storage, such as
  a `string` passed to an unresolved call, is never named (#279).
- Fixed `explicitness` certifying `return ctx.Done()` as a calculation. A
  `context.Context.Done` call is unresolved interface dispatch, so it is now
  `UnknownEffect` like `Err`, `Value`, `Deadline`, and other interface methods,
  and the uncertainty propagates to same-package callers. `<-ctx.Done()` still
  reports its receive as `ImplicitInput`, now alongside `UnknownEffect`, and the
  receive is also detected when the call is parenthesised, as in
  `<-(ctx.Done())` (#278).
- Fixed non-strict `explicitness` classifying caller-visible receiver writes as
  `ImplicitOutput` and omitting receiver reads, which certified those methods
  and their callers as pure. Receiver reads and caller-visible receiver writes
  excluded by policy are now `UnknownEffect` and propagate through resolved
  same-package calls. `explicitness-strict` still reports precise receiver
  inputs and outputs. An unused receiver stays clean, and a copy-only field
  write is not treated as caller-visible mutation. The shared Go
  explicitness contract now expects that unknown result (#277).
- Fixed explicitness analysis failing to finish when same-package calls build
  cyclic storage inside loops. Fixed-point joins now retain heap references
  instead of expanding copied cell snapshots, while keeping effect propagation
  and unresolved-call findings (#276).
- Fixed an explicitness stack overflow after a function takes a local's address, passes it to a call, and then reads a field or index. The address is no longer stored back into that local as its own value, and selection stops if that address cycle is still present. Unresolved calls stay `UnknownEffect`, and known input and output effects are kept (#275).
- Fixed `GlobalVariable`, `ImplicitInput`, and `ImplicitOutput` disagreeing
  about which operations change a variable. Package analysis and explicitness
  now share one mutation classifier, so mutating calls with a parenthesized or
  explicitly instantiated callee such as `(copy)(g, src)` or
  `(slices.Sort)(g)` are mutations for all three rules, a local function that
  shadows a builtin such as `copy` is not, and `append(g[:1], v)` makes `g` a
  mutable global. A range clause that assigns to a captured variable now makes
  reads of that variable an implicit input, as a plain assignment does (#263).
- Fixed parenthesized type declarations such as `type S (struct{...})` and
  `type I ((interface{...}))` being skipped by the model. They are now
  collected as classes and interfaces, so class naming and size rules apply
  and their methods attach to them (#269).
- Fixed methods with parenthesized receiver types such as `(*T)`, `(T)`,
  `*(T)`, and `(*T[P])` being treated as free functions. They now attach to
  their class, so `ShortMethodName`, `UnusedPrivateMethod`, class metrics, and
  report class/method attribution include them (#268).
- Fixed inferred package-global value types through array, slice, and map
  indexing and struct field selection. Copied structs keep private scalar
  fields even when their initializer selects another value.
- Fixed value-parameter and copied package-struct ownership for array fields.
  Array elements remain private after a value copy, while slice-backed fields
  retain shared writes. Package initializers that dereference a typed pointer
  preserve the resulting struct's value semantics.
- Fixed explicitness ownership for value copies of package structs, including
  constructor-initialized values and package aliases. Scalar fields of a copy
  stay private, while slice and other reference-bearing fields retain shared
  storage and report writes at the actual mutation line.
- Length metrics, artifact spans, and report locations now use physical lines in the scanned file. A `//line` directive can no longer shrink ordinary LOC below effective LOC, or place a finding on a line that is not in the reported file (#264).
- Fixed JSON reports escaping callback names such as `<lambda>`, so normalized
  report consumers can match function metadata and descriptions directly.
- Fixed explicitness analysis walking effects inside literal `if false` branches.
  Dead standard-library actions and unresolved callback calls no longer make a
  function look impure.
- Fixed explicitness storage tracking across existing aliases and helper calls.
  Later field and element inserts expose caller storage, while private
  replacements remove the old origins. Returned aliases retain their storage
  identity, and separate factory calls keep separate private allocations.
- Fixed field and element addresses retaining their connection to the
  containing storage. Pointer writes and direct writes now share the same
  slots; private replacements and sibling slots stay separate.
- Fixed reads of mutable captured storage, including writes through an alias
  and standard-library in-place mutations. Uncalled literals no longer change
  their definer's storage, literal-false loops stay quiet, and transferred
  effects use the earliest source line.

## [0.5.10] - 2026-10-11

### Fixed
- `ShortVariable`, `LongVariable`, `ShortClassName`, `LongClassName` and
  `ShortMethodName` now measure identifier length in characters, not UTF-8
  bytes. A 19-character `überÄnderungsgrößen` no longer trips `LongVariable`,
  and a 2-character `名前` is now reported by `ShortVariable` (#256).
- `ShortClassName`, `LongClassName` and `CamelCaseClassName` now record the
  struct or interface name as the violation's class, so JSON `class` and the
  XML `class` attribute are filled in as they are for `TooManyFields` (#257).
- SARIF reports with `controversial` findings now pass SARIF 2.1.0 schema
  validation. The six controversial rules had a placeholder
  `externalInfoUrl="#"`; they now link to their phpmd.org documentation. The
  `sarif` renderer also leaves out `helpUri` when a rule's URL is not an
  absolute URL, so a custom ruleset with a placeholder or relative URL cannot
  make the report invalid (#258).

### Changed
- New package `internal/model/controlflow` unrolls Go's
  `if / else if / else` chains into an `IfChain` of ordered clauses plus an
  optional trailing `else`. `IfChains` enumerates chain heads only.
  `NestingDepth`, `CognitiveComplexity`, `NPathComplexity`, `IdenticalBranches`
  and `ElseExpression` all use it instead of walking `ast.IfStmt.Else`
  themselves; metric values and rule output are unchanged (#245).

## [0.5.9] - 2026-10-07

### Changed
- `model.File` now exposes `Constants`, every package-level and
  function-scoped constant collected at build time. `ConstantNamingConventions`
  uses it instead of its own AST walk; rule output is unchanged (#248).
- `ruleset.Loader` now applies `--enable`/`--only`/`--disable` name filters
  itself through new `Enable` and `Disable` fields, and reports filter warnings
  through `Warn`. Filter warnings and exit codes are unchanged. Rules excluded
  by name are no longer constructed or configured, so they no longer produce
  property warnings, configuration errors, or duplicate-definition errors.
  `ruleset.FilterRules` and `ruleset.ApplyRuleFilter` are removed (#246).

## [0.5.8] - 2026-10-03

### Fixed
- Fixed `DuplicatedArrayKey` ignoring duplicate keys written as type
  conversions, including qualified conversions such as `time.Duration(1)` (#236).
- Fixed `UnusedPrivateMethod` reporting methods that implement a package
  interface when the signatures differ only by predeclared aliases (`any` vs
  `interface{}`, `byte` vs `uint8`, `rune` vs `int32`), including nested
  types such as `map[string]any` and `[]byte` (#235).
- Fixed `UnusedPrivateMethod` skipping unexported methods on named non-struct
  types, including scalar, function, map, and slice types (#237).

## [0.5.7] - 2026-10-03

### Fixed
- Fixed `CognitiveComplexity` undercounting control flow inside `else` blocks by applying the else-block nesting level (#234).

### Added
- Added an exploratory testing report for type semantics and metrics (CognitiveComplexity nesting in else blocks, InterfaceMethodSatisfied alias equivalence, DuplicatedArrayKey type conversions, and UnusedPrivateMethod on non-struct types), with a replay script for findings #234–#237.

## [0.5.6] - 2026-10-02

### Fixed
- Fixed `DevelopmentCodeFragment` missing calls made through an import alias.
  An `unwanted-functions` entry such as `fmt.Println` now also matches
  `myfmt.Println` when `myfmt` aliases `"fmt"`; entries still match the
  lexical callee name as before (#223).
- Fixed `CognitiveComplexity` panicking on a function declared with an empty
  receiver list (`func () f() {}`), which `go/parser` accepts (#227).
- Fixed `UnusedPrivateMethod` flagging methods referenced only through method
  expressions such as `T.m`, `(*T).m`, `T[int].m`, or a promoted `Outer.m`
  (#228).
- Fixed `CognitiveComplexity` missing direct recursion when a generic function
  calls itself with explicit type arguments (`f[T]()`, `f[K, V]()`) or through
  a parenthesised callee (`(f)()`) (#229).

### Removed
- Removed the unused `util.Calls`, `util.Call`, and `util.CalleeName` AST
  helpers; `model.Call` is the single callee representation and now exposes
  `QualifiedName()` (#223).

## [0.5.5] - 2026-09-29

### Changed
- Threshold rules now declare function, class, and interface awareness through
  constructor wrappers, so each is dispatched only to the artifact kinds it
  measures. Function rules run on declared functions and concrete methods;
  interface signatures are handled as interfaces. `TooManyMethods` remains
  aware of both classes and interfaces (#169).

### Fixed
- Fixed `NestingDepth` ignoring control flow inside function literals. An
  `if`/`for`/`switch` chain in a closure, `defer`, or `go` statement now counts
  toward the enclosing function, starting from the depth where the literal
  appears (#212).
- Fixed `CognitiveComplexity` scoring same-named calls as direct recursion.
  A method `Walk` calling `filepath.Walk`, a function `Serve` calling
  `http.Serve`, or method `f` calling `other.f()` no longer adds +1; only a
  call through the method's own receiver (`t.Walk()`) counts (#209).
- Fixed `ImplicitInput` missing package-variable reads in the keys of map
  literals whose type is a generic map instantiation (`M[string, string]{n: "x"}`)
  or an alias or defined type of a named map (`type Alias = Named`), in the
  same file or another file of the package (#210).
- Fixed the explicitness rules ignoring parenthesized forms of documented
  inputs and outputs: a write through a parenthesized pointer receiver
  (`func (t (*T)) set()`) under `explicitness-strict`, a range over a
  parenthesized channel parameter (`for range (ch)`), and a stream call with a
  parenthesized callee (`(fmt.Fprintf)(w, "x")`) now report like their
  unparenthesized forms (#211).
- Fixed `GlobalVariable` and `ImplicitOutput` missing in-place slice changes.
  `slices.Delete`, `DeleteFunc`, `Compact`, `CompactFunc`, `Replace` and
  `Insert` overwrite the backing array of their first argument even when the
  result is discarded, so they now count as a mutation of a package variable
  and as a write through a parameter, like `slices.Sort` (#213).

## [0.5.4] - 2026-09-27

### Fixed
- Fixed directory inputs analyzing Go files that the current build excludes.
  Files ruled out by `//go:build` constraints or by `_GOOS`/`_GOARCH` filename
  suffixes for another platform no longer produce violations or feed
  cross-file package analysis. A file named explicitly on the command line is
  still analyzed whatever its constraints say (#205).

## [0.5.3] - 2026-09-26

### Fixed
- Fixed `DuplicatedArrayKey` missing duplicate composite-literal keys that are
  package-qualified identifiers, such as `http.StatusOK` or `time.Second`.
  Selector chains rooted at an identifier are now compared and reported by
  their qualified name (#196).

## [0.5.2] - 2026-09-26

### Added
- Added an exploratory testing report for rules and metrics (opinionated ruleset, slice mutation tracking in GlobalVariable/ImplicitOutput, DuplicatedArrayKey on qualified identifiers, and CognitiveComplexity in methods), with a replay script for findings #194–#197.

### Fixed
- Fixed `CognitiveComplexity` missing direct recursive method calls through
  receiver selectors, such as `t.f()` (#197).
- Fixed `GlobalVariable` and `ImplicitOutput` missing mutations made through a
  slice expression, such as `copy(arr[:], src)`, `sort.Ints(s[1:])`, or
  `copy(r.items[:], src)` on a receiver field (#194).
- Fixed `IdenticalBranches` missing duplicate bodies in `else if` chains and in
  type switches (`switch x.(type)`). Every branch of an if/else-if/else chain
  is now compared, like switch cases (#195).

## [0.5.1] - 2026-09-25

### Changed
- Rules that inspect local variables and parameters now use model queries
  (`Locals`, `LocalRead`, `UnreadParameters`) instead of walking `go/ast`
  themselves. The raw-AST local-variable helpers in `internal/util` have moved
  behind the `model` package, and the LCOM4 receiver queries now live in
  `internal/model/receiver.go` (#170).

### Fixed
- Fixed `GlobalVariable` missing package-level channels that are mutated only
  by sends (`ch <- x`) or `close(ch)` (#187).
- Fixed `ImplicitInput` missing mutable package variable reads used as keys in
  map literals of named map types declared in another file (#186).
- Fixed `UnusedPrivateField` false positive for struct fields initialized in
  composite literals (slices, arrays, and maps) with omitted element or
  key/value types (#185).

## [0.5.0] - 2026-09-23

### Added
- Added the opt-in `explicitness` ruleset with the `ImplicitInput` and
  `ImplicitOutput` rules. They flag data that goes into a function from a
  source that is not an argument, and data that comes out by a path that is
  not a return value: mutable package variables, writes to data that a
  parameter shares with the caller, channels, streams, standard library I/O,
  `panic` and `recover`. The `explicitness-strict` ruleset also flags receiver
  reads, receiver method calls, writes through pointer receivers, and writes
  to elements or pointer targets of value receivers (`include-receiver=true`).
- Added an exploratory testing report for the explicitness rulesets, with a
  replay script for findings #179–#181.

### Fixed
- Fixed `GlobalVariable` missing package variables that only `copy` or an
  in-place sort (`sort.Ints`, `slices.Sort`, ...) changes (#179).

## [0.4.6] - 2026-09-20

### Added
- Added an exploratory testing report for the CLI's gating, ruleset-tuning,
  and report-format journeys, with a replay script for findings #150–#154.

### Fixed
- Fixed `LackOfCohesionOfMethods` rebuilding the package type index for every
  class: promoted-member analysis now builds the index once per package (#175).
- Fixed exponential-time member and method lookup through diamond-embedded
  struct chains: each reachable type is now visited at most once per lookup
  (#174).
- Fixed the pre-commit hook validating the working tree instead of the staged
  tree: checks now run from a temporary export of the index and clean up that
  export on exit (#173).
- Fixed ruleset XML `<exclude-pattern>` being silently ignored: matching files
  are now skipped during discovery, as in phpmd (#152).
- Fixed GitLab Code Quality report emitting duplicate fingerprints for multiple
  findings on the same line: fingerprints now incorporate the violation
  description so that concurrent findings for the same rule have distinct
  identifiers (#153).
- Fixed `--reportfile` exiting 1 when the report's parent directory does not
  exist: missing parent directories are now created before the report is
  written, matching phpmd (#150).
- Fixed recursive directory discovery scanning `testdata/` directories:
  directory walking now skips directories named `testdata` by default matching
  the Go toolchain convention, while explicitly targeted paths remain
  analyzable (#154).
- Fixed ruleset XML and command-line specs rejecting phpmd's canonical
  `rulesets/<name>.xml` and `rulesets/<name>.xml/<Rule>` references: they now
  resolve to the matching built-in ruleset or rule when no file exists at that
  path (#151).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` falsely flagging members
  used through the variable of a type switch (`switch v := x.(type)`): the
  variable is now bound to the case type in single-type clauses (#141).
- Fixed `CyclomaticComplexity` silently ignoring `showMethodsComplexity`:
  setting the property to `false` now suppresses per-method violations
  instead of reporting them regardless (#144).
- Fixed `NPathComplexity` undercounting comma-separated case labels in `switch`
  statements: each expression after the first in `case expr1, expr2:` now adds
  a path, matching the equivalent `||` chain (#143).
- Fixed `BooleanArgumentFlag` silently ignoring `ignorepattern`: methods and
  functions whose name matches the configured regex are no longer flagged for
  boolean parameters (#142).
- Fixed `UnusedLocalVariable` silently ignoring `allow-unused-foreach-variables`:
  unused range and for-loop iteration variables are now skipped when the
  property is set to `true` (#135).
- Fixed the controversial CamelCase rules ignoring `allow-underscore` and
  `allow-underscore-test` overrides: one leading underscore is now permitted
  when configured, and underscores are permitted in `Test`-prefixed method and
  property names when the test-specific option is enabled (#134).
- Fixed `NPathComplexity` ignoring boolean operators and func-literal bodies in
  `switch` case labels: a tagless `switch { case a && b: }` now counts the same
  paths as the equivalent `if a && b { } else { }` chain, and a func literal
  invoked in a case label multiplies that clause's paths (#133).
- Fixed `NPathComplexity` ignoring func-literal bodies in `for` headers, range
  expressions, and `select` communication clauses: closure paths in those
  positions now multiply the enclosing loop or select-clause paths (#132).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` false positives when a
  member is used through the key variable of a map range loop. Range iteration
  variables are now bound by container shape: a map binds its key type to the
  key variable and its value type to the value variable, a slice or array binds
  its element type to the value variable only (the index variable is no longer
  bound to the element type), and a channel binds its element type to the first
  variable (#131).

## [0.4.5] - 2026-09-13

### Fixed
- Fixed unknown ruleset property names being silently ignored: a property
  the referenced rule does not declare now warns on stderr without
  `--verbose` (for example `rule NPathComplexity has no property "maximum"; ignored`),
  matching the existing unknown-rule warning channel. Valid property
  overrides are unchanged (#123).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` false positives when a
  member declared on an embedded type is used through a promoted selection:
  promoted member paths now credit the declaring type, including nested
  embedding chains (#122).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` false positives on variables declared in `for ... range` loops: range statements now register loop iteration variables into the local type scope by resolving container element types from slices, arrays, maps, and channels, enabling member selections on iteration variables to resolve receiver types and record member uses (#121).
- Fixed `NPathComplexity` ignoring func-literal bodies declared in `if` and
  `switch` initializers, in `if` conditions, and in type-switch guards: closures
  in those positions now multiply their internal NPath execution paths into the
  enclosing statement's path product, and boolean operators in `if`/`switch`
  initializer assignments are counted as `npathFor` already counts them in loop
  clauses (#120).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` false positives when a type is returned by a same-package function declared in another file: package-level functions are now aggregated across all package files into `PackageFunctions` on `model.File` and attached before member selections are collected, allowing cross-file function calls to resolve their return types (#119).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` false positives on variables initialized from multi-return calls: function and method calls returning multiple values (such as `(*T, error)`) now have their result types mapped by index to LHS identifiers in short assignments and `var` specs, enabling member selections through those variables to resolve the target type (#118).

## [0.4.4] - 2026-09-11

### Changed
- Moved `IfStatementAssignment` from the default `go` ruleset to `opinionated`:
  plain assignments in if init statements (such as `if err = g(); err != nil`)
  are idiomatic in Go (#77).

### Fixed
- Fixed `LackOfCohesionOfMethods` (LCOM4) silently dropping methods that only
  touch promoted fields or call promoted methods on embedded structs: member
  selections through the receiver now resolve promoted fields and methods through
  embedded types within the package, participating in cohesion graph construction
  and keeping disjoint method components active (#112).
- Fixed `NPathComplexity` ignoring func-literal bodies in the enclosing function:
  statements and expressions containing closures now multiply the closure body's
  internal NPath execution paths into the enclosing function's path product,
  consistent with pdepend and matching `CyclomaticComplexity` (#111).
- Fixed `NPathComplexity` overcounting boolean operators in return statements by
  1: `returnStmtComplexity` seeded its sum with a base 1 before adding the
  boolean-operator count, inflating every return containing at least one `&&`/`||`
  (e.g. `return a && b` reported 2 where phpmd/pdepend reports 1). The sum now
  starts at 0 and a zero sum falls back to 1 for bare or operator-free returns,
  matching pdepend's `visitReturnStatement` (#110).

## [0.4.3] - 2026-09-10

### Added
- Guidance in `CLAUDE.md` (which root `AGENTS.md` symlinks to) capping local
  `mutago` runs at one worker (`GOMAXPROCS=1`, `--workers=1`), so reproducing
  the mutation gate does not saturate the shared development host. The mutation
  workflow stays the source for the package, timeout, coverage, and MSI
  arguments. No behavioural change (#101).

### Fixed
- Fixed file discovery ignoring directory symlink roots and reporting duplicate
  findings for symlink aliases: roots are resolved before walking and discovered
  files are deduplicated by physical path (#104).
- Fixed class-level rules and metrics ignoring methods declared on a type-alias
  receiver: `type alias = original` now attaches those methods to the aliased
  type, both within a file and across a package (#103).
- Fixed `UnusedPrivateField` falsely flagging unexported embedded fields used
  through promoted field or method selections by recording their embedding
  paths (#102).
- Fixed `ExitExpression` missing aliased `os.Exit` and `syscall.Exit` calls and
  falsely reporting same-named calls from unrelated packages by resolving
  qualified calls through their imported package paths (#95).
- Fixed recursive discovery skipping Go files whose basenames begin with `.` or
  `_` while keeping explicitly named hidden and underscore files analyzable (#94).
- Fixed `UnusedPrivateField` and `UnusedPrivateMethod` false negatives when
  unrelated types in the same package have same-named members: selections are
  now associated with their receiver or composite-literal type (#93).
- Fixed the `ignore-whitespace` effective-LOC scan treating comment markers inside string literals (raw or interpreted) as real comments: a literal containing `/*` put the scanner into block-comment mode and omitted the following code from the effective line count, causing `LongMethod`/`LongClass` false negatives. Comment recognition now uses the Go scanner (#92).
- Fixed `UnusedPrivateMethod` ignoring genuinely unused methods when only an incompatible interface method shares the name: the same-package-interface exemption now requires an identical method signature (parameter and result types), so a method whose signature matches no same-named interface method is still reported (#91).

## [0.4.2] - 2026-09-08

### Changed
- Parse errors now exit `3` (PHPMD `EXIT_ERROR`) instead of `1`. Exit `1` remains for tool failures (bad arguments, unknown format/ruleset, unreadable path). `--ignore-errors-on-exit` still falls through to the violation check (#75).

### Fixed
- Fixed the CLI silently accepting malformed option values: non-numeric `--minimumpriority`/`--maximumpriority` values (e.g. `abc`, `-1`) are now a usage error instead of disabling the filter, value-taking flags with no value (including a trailing flag or a following option token) are rejected, `--help`/`-h`/`--version` short-circuit wherever they appear, surplus positional arguments are rejected, a rule filter that selects zero rules warns on stderr, and `--verbose` names unmatched `--enable`/`--disable` entries (#78).
- Fixed empty or comma-only `paths` or `ruleset` arguments silently exiting 0 instead of reporting a usage error (#76).
- Fixed XML, Checkstyle, and HTML reports emitting XML 1.0-disallowed control characters or invalid UTF-8 from parse errors and violation fields (#74).
- Fixed `--exclude` with a `./` prefix failing to match files discovered by a directory walk, and report paths now use a cleaned form for both walked and explicitly listed files (#73).
- Fixed `UnusedLocalVariable` false positives when a named result is re-bound with `:=` and returned by a naked `return` (#69).
- Fixed custom ruleset single-rule overrides being dropped when the same rule was already imported by a whole-ruleset reference (#68).
- Fixed `UnusedPrivateMethod` false positives on unexported methods that satisfy a same-package interface (including through embedded interfaces) and are never selected by name (#70).
- Fixed `UnusedPrivateField` false positives for fields populated by positional local-struct literals, including struct values used as map keys or in equality comparisons (#71).
- Fixed `ConstructorWithNameAsEnclosingClass` false positives on the error-interface idiom `func (e *Error) Error() string` (#72).

## [0.4.1] - 2026-09-08

### Fixed
- Fixed single-rule references in ruleset XML aborting with an unknown rule error when filtered out by priority bounds (#55).
- Fixed CouplingBetweenObjects generic type handling: decompose bracketed type arguments, ignore built-in type arguments, count base generic types once across instantiations, and prevent package-prefix slicing from corrupting qualified type arguments (#56).
- Fixed NPath complexity undercounting for return statements with boolean expressions by setting base return path complexity to 1 (#57).
- Fixed `StructEmbeddingDepth` false positives when an embedded field references an external package type that matches the name of a local struct (#58).
- Fixed `IdenticalBranches` false positives on empty `if/else` statements (`if cond {} else {}`) (#60).
- Fixed `UncheckedTypeAssertion` false positives on safe comma-ok type assertions wrapped in parentheses (#59).

## [0.4.0] - 2026-09-07

### Added
- Added production and development Dockerfiles (`Dockerfile`, `dev.Dockerfile`) for running messgo and running tests in containerized environments (#54).

## [0.3.1] - 2026-09-03

### Fixed
- Fixed multi-file package analysis: aggregate package member selections across all files so `UnusedPrivateField` and `UnusedPrivateMethod` do not falsely flag members accessed in sibling files within the same package (#48).
- Fixed cross-file method attachment: attach methods declared in sibling files to their target struct so class-level rules (`TooManyMethods`, `CouplingBetweenObjects`, `ExcessiveClassComplexity`, `LackOfCohesionOfMethods`) see the complete class definition (#49).
- Fixed SARIF renderer error location schema violation: omit `region` on whole-file processing errors and point `$schema` to the canonical SchemaStore URI (`https://json.schemastore.org/sarif-2.1.0.json`) (#50).
- Fixed recursive file discovery: skip hidden directories and files starting with `.` or `_` (e.g. `.worktrees`, `.git`, `.claude`, `_tools`) unless explicitly requested as CLI arguments (#51).
- Fixed `UncheckedTypeAssertion` false negatives: require 2 LHS assignments for comma-ok forms so single assignments (`v := x.(T)`) are flagged.
- Fixed `NakedReturn` false positives: ignore bare returns within nested closures (`func() { return }`).
- Fixed `ShortMethodName` false positives on free functions and eliminated malformed `.Do()` diagnostic message.
- Fixed generic embedded structs with multiple type arguments (`*ast.IndexListExpr`) to prevent false positives in `UnusedPrivateField` and undercounting in `StructEmbeddingDepth`.
- Fixed custom ruleset XML resolution: added `opinionated` to `leafBuiltinRulesets` so rules like `<rule ref="UncheckedTypeAssertion" />` can be referenced by name.
- Fixed `NestingDepth` metric on labeled loops (`outer: for { ... }`) and block statements.
- Fixed `GlobalVariable` false positives: distinguish package-level variables from shadowed local variables and parameters.
- Fixed `IdenticalBranches` on switch cases: deduplicate multiple identical cases and ignore idiomatic empty cases.
- Fixed `DuplicatedArrayKey` to recognize negative literal keys (`*ast.UnaryExpr`).

## [0.3.0] - 2026-09-02

### Added
- Extended `TooManyMethods` to fire on interfaces (interface pollution) with a separate `maxifacemethods` threshold (default 10). `TooManyPublicMethods` and `ExcessivePublicCount` intentionally do not fire on interfaces.
- Added `NestingDepth` rule (codesize, `go` ruleset): flags functions whose deepest control-flow nesting exceeds `maxdepth` (default 5). The "arrow code" smell that cyclomatic and NPath complexity do not capture.
- Added `ExcessiveReturnCount` rule (codesize, `go` ruleset): flags functions returning more values than `maxresults` (default 3).
- Added `NakedReturn` rule (codesize, `go` ruleset): flags bare returns in long or complex functions with named results. Fires only when LOC ≥ `minloc` (default 50) OR CCN ≥ `minccn` (default 10).
- Added `CognitiveComplexity` rule (codesize, `go` ruleset): flags functions whose cognitive complexity (SonarSource algorithm) exceeds `reportLevel` (default 20). Penalises nesting, unlike cyclomatic complexity.
- Added `UncheckedTypeAssertion` rule (opinionated): flags type assertions without the comma-ok form that panic on failure.
- Added `IdenticalBranches` rule (opinionated): flags if/else and switch cases with textually identical bodies.
- Added `StructEmbeddingDepth` rule (opinionated): flags structs whose transitive embedding chain exceeds `maxdepth` (default 3).

### Changed
- Sharpened the project charter in `CONTEXT.md` to describe messgo as Go-native mess detection (PHPMD as lineage, not target) and added "mess sign" / "gap, filled" glossary terms supporting the gap-analysis research.

## [0.2.2] - 2026-08-27

### Changed
- Made nested ruleset expansion linear by caching loaded XML, deduplicating expansion contexts, and rejecting direct and indirect reference cycles.
- Cached file-wide selected-member lookups and binding-aware identifier reads so unused-code rules no longer rescan the AST for each candidate.
- Indexed whitespace-aware effective lines of code once per parsed file so LongMethod and LongClass range measurements are constant-time.

### Fixed
- Aligned the release workflow with the module's pinned Go 1.26.6 toolchain so release builds explicitly install the toolchain used for their artifacts.

## [0.2.1] - 2026-08-25

### Changed
- Removed the repository's secondary local task tracker and its agent hooks. GitHub Issues is now the only project issue tracker.
- Pinned the module to Go 1.26.6, which contains the standard-library XML decoder vulnerability fix.

### Fixed
- Expanded nested ruleset references so a team XML file that refs `go` actually loads those rules, resolves bare rule names, errors on unknown single-rule refs, and resolves relative file refs against the ruleset file.
- Accepted Go's `...` path wildcard so `messgo ./...` walks the module as documented.
- Grouped package analysis by directory and package name, including mixed relative/absolute paths, so external test packages no longer mutate production globals.
- Treated an empty `switch` as one NPath and ignored `//line` directives when counting effective lines of code.
- Honored `BooleanGetMethodName`'s documented `checkParameterizedMethods` default, skipped interface-method formal parameters, ignored the blank identifier in `ShortVariable`, and limited `EmptyCatchBlock` to `!= nil`.
- Counted only struct-literal keys as member uses, compared composite keys by constant value, and reported package-level duplicate keys.
- Modeled interface methods as methods, preserved array length and channel direction in type strings, skipped self-types in `CouplingBetweenObjects`, and counted named types inside maps.
- Emitted empty SARIF `rules`/`results` as arrays, escaped GitHub workflow commands, and surfaced parse errors in GitLab, Checkstyle, SARIF, and HTML reports.
- Compiled PHPMD slash-delimited regex properties such as `/^get/i`.
- Treated `delete` and `clear` as mutations of package-level maps.
- Pinned the release workflow to an exact Go patch version so rebuilding a matching draft cannot silently produce different binaries after a toolchain update.
- Ensured Homebrew publication runs when retrying an existing immutable release, even though the release build and smoke-test jobs are intentionally skipped.
- Removed the unavailable Homebrew install command from the README and pointed macOS users to the published release archives instead.
- Saturated NPath complexity arithmetic to prevent integer overflow from suppressing high-complexity findings.
- Applied `--ignore-tests`, suffix, and exclude filters consistently to explicitly named files.
- Kept function-literal locals out of enclosing-function analysis while preserving captured outer-variable reads.
- Stopped `CouplingBetweenObjects` from treating Go's built-in map, channel, and function types as external couplings.
- Propagated report writer errors instead of silently accepting truncated output.

## [0.2.0] - 2026-07-15

### Added
- Added automated Homebrew distribution for stable releases: reproducible Intel and Apple Silicon archives, four-cell macOS artifact verification, immutable GitHub release publication, and least-privilege dispatch to a tap-owned formula PR workflow.
- Added `brew install quality-gates/tap/messgo` and release-recovery documentation.

### Changed
- Made stable release tags the single version authority for CLI output and machine-readable reports. Local builds report `dev`; release builds inject the validated semantic version at link time.

## [0.1.10] - 2026-07-11

### Added
- Committed git hooks in `githooks/` mirroring the CI workflows locally: `pre-commit` runs `gofmt -s`, `go vet`, `gocyclo -over 15`, `ineffassign`, `go build`, `go test`, and messgo self-analysis (whole-tree, hard-fails on any finding or missing tool); `pre-push` runs diff-scoped mutation testing (`mutago --git-diff-lines` against `origin/main`, min covered-MSI 80%). `govulncheck` stays CI-only since it depends on external advisories, not the diff. Activation is a manual `git config core.hooksPath githooks`, now listed as a new "Definition of Ready" step in `CLAUDE.md`; the hooks are inert until a clone opts in. Added `CONTEXT.md` distinguishing "git hooks" (the mechanism) from "pre-commit"/"pre-push" (the git stages) and from the unrelated Python `pre-commit` framework.
- Agent skills configuration: `docs/agents/issue-tracker.md` (GitHub Issues) and `docs/agents/domain.md` (single-context `CONTEXT.md` + `docs/adr/` layout), linked from a new `## Agent skills` section in `CLAUDE.md`. No behavioural change.
- Installed the 21 [mattpocock/skills](https://github.com/mattpocock/skills) engineering/productivity skills under `.claude/skills/`, with MIT attribution recorded in `.claude/skills/ATTRIBUTION.md`. No behavioural change to messgo itself.
- `docs/agents/triage-labels.md`, mapping the `triage` skill's five canonical roles to this repo's label vocabulary (kept at defaults), linked from `CLAUDE.md`.

### Fixed
- Split `TestParseFunctionsAndMethods` (`internal/model/build_test.go`) into three focused tests (`TestParseFreeFunction`, `TestParseGreeterMethods`, `TestParseAllFuncsIncludesFunctionsAndMethods`) to bring cyclomatic complexity under the new pre-commit hook's `gocyclo -over 15` gate. Same assertions, same coverage.

### Changed
- Created the five triage labels on GitHub Issues (via seed issue #19, since closed); triage docs now state the labels are live rather than pending creation.
- Moved AST walking for `design`, `cleancode`, and `unusedcode` rules behind model-level query primitives. Rules now ask `model.File` / `model.Function` for package variables, statement patterns, duplicate literal keys, identifier reads, and receiver uses instead of importing `go/ast`; added direct model query tests for those behaviours.
- Moved threshold-style rules onto a shared declarative `ThresholdRule` skeleton with typed load-time configuration. Codesize/design threshold rules now declare property/default/boundary plus a metric function; property parsing, regex compilation, and list splitting happen when rulesets load instead of during artifact walks. Built-in XML keeps property names/descriptions but no longer duplicates defaults owned by rule declarations.
- Collapsed the rule engine's separate `MethodRule` and `FunctionRule` interfaces (and the `applyMethodRule` helper) into a single `FuncRule` with one `ApplyFunc(ctx, fn)` seam. The model already unifies free functions and methods as `*model.Function`, so the engine now iterates the unified function list once and rules that only care about methods guard on `fn.IsMethod()` inline. This removes 20+ identical `ApplyMethod`/`ApplyFunction` pass-through pairs across the rule packages. No behavioural change.

## [0.1.9] - 2026-06-10

### Added
- New `Design/LackOfCohesionOfMethods` rule (messgo-native, no PHPMD analog) computing the **LCOM4** cohesion metric per struct type: methods are linked when they use a common field or call one another through the receiver, and the metric is the number of disconnected method groups. A value above the `maximum` property (default 1) is reported — the type bundles unrelated responsibilities and could be split, one type per group. Methods that touch no state (pure helpers, interface stubs) and trivial getters/setters are excluded so plain data carriers and idiomatic Go helpers don't false-positive; a call to a getter counts as a use of the wrapped field. Included in the default `go` ruleset.

## [0.1.8] - 2026-06-05

### Added
- Unit tests for the previously untested `internal/model` parser, covering package/class/interface/field/embed extraction, free-function vs. method classification (receiver, receiver name, owning class, `AllFuncs`), interface method signatures, parse-error handling, and `exprString` type rendering. Raises the package from 0% to ~78% statement coverage. No production code changes.

## [0.1.7] - 2026-06-05

### Changed
- `RenderMessage` and `CompileRegex` now reuse package-level compiled regexps instead of recompiling on every call. `RenderMessage` runs once per reported violation, so this removes a per-violation regex compilation from the hot path. Behaviour is unchanged.

### Added
- Unit tests for the previously untested `internal/rule` package, covering `RenderMessage` placeholder substitution and number formatting, the typed `Properties` accessors (`Int`/`Float`/`Bool`/`String`), `CompileRegex`, and `SortViolations`.

## [0.1.6] - 2026-06-05

### Added
- `--enable` / `--only` and `--disable` CLI flags to run a subset of individual rules by name (comma-separated), filtered within the loaded ruleset(s). `--only` keeps just the listed rules; `--disable` drops them; the two can be combined (whitelist, then subtract). Example: `messgo ./... text codesize,design --only CyclomaticComplexity,GlobalVariable`.

## [0.1.5] - 2026-06-05

### Changed
- `Design/GlobalVariable` is now **mutation-aware** and reports far less noise. By default it flags only package-level variables that are actually mutated (reassigned, incremented/decremented, written through via `g.f`/`g[k]`, or address-taken); effectively-constant globals such as sentinel errors, compiled regexps, and lookup tables are no longer reported. The new `report-immutable` property (default `false`) re-enables flagging read-only package-level variables.

### Added
- Cross-file (package-wide) analysis: messgo now groups a package's files before running rules, so `Design/GlobalVariable` correctly classifies a variable declared in one file but mutated in another. Added `util.MutatedGlobalNames` and a `MutatedGlobals` field on `model.File` populated by the runner.

## [0.1.4] - 2026-06-05

### Added
- New `Design/GlobalVariable` rule (messgo-native, no PHPMD analog) that detects mutable package-level variables — global shared state that hurts testability and concurrency safety. It inspects only top-level declarations, so local variables are never flagged; constants and the blank identifier (`var _ = ...`) are ignored. Available via the `design` and `opinionated` rulesets; it is excluded from the default `go` ruleset because some package-level variables are idiomatic in Go (sentinel errors, compiled regexps, registries).

## [0.1.3] - 2026-06-05

### Added
- New opt-in `opinionated` ruleset that bundles the checks deliberately excluded from the default `go` ruleset for conflicting with idiomatic Go: `ElseExpression`, `BooleanArgumentFlag`, and `UnusedFormalParameter`. Run it explicitly (`messgo ./... text opinionated`, or `go,opinionated` to combine) for a stricter, more PHP-flavoured style.

### Changed
- The default `go` ruleset no longer enables `CleanCode/ElseExpression` (`else` is idiomatic in Go), `CleanCode/BooleanArgumentFlag` (boolean parameters are common in Go's standard library), or `UnusedCode/UnusedFormalParameter` (unused parameters are routinely required to satisfy interfaces and standard signatures such as `http.HandlerFunc`). These rules remain available via their original rulesets and the new `opinionated` ruleset.

## [0.1.2] - 2026-06-05

### Fixed
- Fixed duplicate violations when overlapping rulesets were requested (e.g. `go,codesize`, where the `go` ruleset already imports `codesize`). Rules are now deduplicated by name across rulesets, keeping the first occurrence, so each violation is reported once.

## [0.1.1] - 2026-06-05

### Fixed
- Corrected the embedded version string (reported by `--version` and in machine-readable output) from `1.0.0` to match the released tag.

## [0.1.0] - 2026-06-05

### Fixed
- Fixed loop variable detection for `RangeStmt` where range variables were not marked as loop counters (`IsLoop = false`), causing the `ShortVariable` rule to mistakenly flag short variables like `i` or `v` in range loops.
- Fixed unused local variable detection where range loop variables were never marked as writes inside `identReads`, causing them to be treated as reads and preventing the `UnusedLocalVariable` rule from flagging unused range loop variables.
- Refactored 9 code hotspots (including `CyclomaticComplexity`, `npathStmt`, `lineHasCode`, `build`, `exprString`, `For`, `identReads`, `addRef`, and `discover`) to reduce their Cyclomatic Complexity below the configured threshold of 10.

### Changed
- Restructured `README.md` into a clear, linear getting-started flow (build → run → read output → exit codes), using messgo's own CI self-analysis command as the introductory example.

### Added
- Documented `go install github.com/quality-gates/messgo/cmd/messgo@latest` as the recommended install method in `README.md`.
- Documented `.worktrees/` as the location for git worktrees (gitignored) in `CLAUDE.md`.
- GitHub Actions CI workflows for security checking (govulncheck), report card grade enforcement, mutation testing with mutago, and messgo self-analysis & testing.
- Updated self-analysis step in CI to explicitly run `codesize` ruleset, and updated mutation testing to enforce `min-covered-msi` of 80% on the `internal/metrics` package.
- Coverage-guided fuzz test (`FuzzAnalyze`) in `internal/rules/fuzz_test.go` to verify ruleset analysis stability under mutated source bytes.
- Symlinks `GEMINI.md` and `AGENTS.md` pointing to developer guide `CLAUDE.md`.

### Removed
- Removed the `PARITY.md` file as part of code quality cleanup.
