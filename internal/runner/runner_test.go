package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/quality-gates/messgo/internal/model"
	"github.com/quality-gates/messgo/internal/report"
	"github.com/quality-gates/messgo/internal/rule"
	"github.com/quality-gates/messgo/internal/ruleset"
)

func TestDiscoverSourcesIgnoreTestsSkipsExplicitTestFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture_test.go")
	if err := os.WriteFile(path, []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{path}})
	if err != nil || !reflect.DeepEqual(files, []string{path}) {
		t.Fatalf("included test files = %v, %v; want %q", files, err, path)
	}
	files, err = DiscoverSources(DiscoveryOptions{Paths: []string{path}, IgnoreTests: true})
	if err != nil || len(files) != 0 {
		t.Fatalf("ignored test files = %v, %v; want none", files, err)
	}
}

func TestImplicitInputReadsCrossFileNamedMapLiteralKey(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"types.go": `package p

var unrelated int

type names map[int]string
type record struct{ n int }
`,
		"worker.go": `package p

var n int

func Bump() { n = 1 }

func Label() names { return names{n: "x"} }

func MakeRecord() record { return record{n: 1} }
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatalf("load explicitness ruleset: %v", err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	var labelInputs int
	for _, violation := range rep.Violations {
		if violation.Rule.Name() != "ImplicitInput" {
			continue
		}
		switch violation.Function {
		case "Label":
			if !strings.Contains(violation.Description, "package variable n") {
				t.Fatalf("Label input described unexpected data: %+v", violation)
			}
			if filepath.Base(violation.File) != "worker.go" || violation.BeginLine != 7 {
				t.Fatalf("Label input location = %s:%d, want worker.go:7", violation.File, violation.BeginLine)
			}
			labelInputs++
		case "MakeRecord":
			t.Fatalf("struct field key was reported as an implicit input: %+v", violation)
		}
	}
	if labelInputs != 1 {
		t.Fatalf("got %d Label implicit inputs, want exactly one for package variable n", labelInputs)
	}
}

func TestExplicitnessTracksSharedStorageAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"state.go":  "package p\n\nvar values = []int{1}\nvar fixed = []int{1}\n",
		"writer.go": "package p\n\nfunc Change() { values[0] = 2 }\n",
		"reader.go": "package p\n\nfunc Read() int { return values[0] }\nfunc Quiet() int { return fixed[0] }\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, violation := range rep.Violations {
		if violation.BeginLine != 3 {
			t.Fatalf("effect location = %s:%d, want operation line 3", violation.File, violation.BeginLine)
		}
		got[violation.Function] = append(got[violation.Function], violation.Rule.Name())
	}
	want := map[string][]string{"Read": {"ImplicitInput"}, "Change": {"ImplicitOutput"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("effects = %v, want %v", got, want)
	}
}

func TestExplicitnessKeepsCopiedCrossFileStructFieldPrivate(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"state.go": `package p
type Holder struct { Count int; Items []int }
var shared = Holder{Items: []int{1}}
`,
		"use.go": `package p
func Copy() {
 value := shared
 value.Count++
 value.Items[0]++
}
`,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, violation := range rep.Violations {
		got[violation.Rule.Name()] = violation.BeginLine
	}
	want := map[string]int{"ImplicitInput": 3, "ImplicitOutput": 5}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Copy effects = %v, want %v", got, want)
	}
}

func TestExplicitnessTracksCopiedArrayAndSliceFieldsAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"state.go": `package p
type Holder struct { Counts [2]int; Items []int }
var original = &Holder{Items: []int{1}}
var shared = *original
var array = [1]Holder{{Items: []int{1}}}
var selected = array[0]
`,
		"use.go": `package p
func Parameter(h Holder) {
 h.Counts[0]++
 h.Items[0]++
}
func Copy() {
 value := shared
 value.Counts[0]++
 value.Items[0]++
}
func CopySelected() {
 value := selected
 value.Counts[0]++
 value.Items[0]++
}
`,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]int{}
	for _, violation := range rep.Violations {
		if got[violation.Function] == nil {
			got[violation.Function] = map[string]int{}
		}
		got[violation.Function][violation.Rule.Name()] = violation.BeginLine
	}
	want := map[string]map[string]int{
		"Parameter":    {"ImplicitOutput": 4},
		"Copy":         {"ImplicitInput": 7, "ImplicitOutput": 9},
		"CopySelected": {"ImplicitInput": 12, "ImplicitOutput": 14},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("effects = %v, want %v", got, want)
	}
}

func TestImplicitInputReadsCrossFileGenericAndAliasedMapLiteralKeys(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"types.go": `package p

type M[K comparable, V any] map[K]V
type Named map[string]string
type record struct{ n string }
`,
		"aliases.go": `package p

type Alias = Named
type Chain = Alias
type Inst = M[string, string]
type Wrapped Named
type RecordAlias = record
`,
		"worker.go": `package p

var n = "a"

func Bump() { n = "b" }

func Generic() { _ = M[string, string]{n: "x"} }

func Aliased() { _ = Chain{n: "x"} }

func Instance() { _ = Inst{n: "x"} }

func Defined() { _ = Wrapped{n: "x"} }

func Fields() { _ = RecordAlias{n: "x"} }
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatalf("load explicitness ruleset: %v", err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := map[string]int{}
	for _, violation := range rep.Violations {
		if violation.Rule.Name() == "ImplicitInput" && strings.Contains(violation.Description, "package variable n") {
			got[violation.Function]++
		}
	}
	want := map[string]int{"Generic": 1, "Aliased": 1, "Instance": 1, "Defined": 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ImplicitInput reads of n per function = %v, want %v", got, want)
	}
}

func TestShouldIncludeFileAppliesAllFileFilters(t *testing.T) {
	cases := []struct {
		name string
		path string
		opts Options
		want bool
	}{
		{name: "matching suffix", path: "source.go", opts: Options{Suffixes: []string{".go"}}, want: true},
		{name: "wrong suffix", path: "source.txt", opts: Options{Suffixes: []string{".go"}}, want: false},
		{name: "test file included", path: "source_test.go", opts: Options{Suffixes: []string{".go"}}, want: true},
		{name: "test file ignored", path: "source_test.go", opts: Options{Suffixes: []string{".go"}, IgnoreTests: true}, want: false},
		{name: "excluded path", path: "skip/source.go", opts: Options{Suffixes: []string{".go"}, Exclude: []string{"", "skip"}}, want: false},
		{name: "dot-prefix exclude against cleaned path", path: "proj/gen/g.go", opts: Options{Suffixes: []string{".go"}, Exclude: []string{"./proj/gen"}}, want: false},
		{name: "cleaned exclude against dotted path", path: "./proj/gen/g.go", opts: Options{Suffixes: []string{".go"}, Exclude: []string{"proj/gen"}}, want: false},
		{name: "dot-prefix exclude misses sibling", path: "proj/ok/o.go", opts: Options{Suffixes: []string{".go"}, Exclude: []string{"./proj/gen"}}, want: true},
		{name: "empty exclude does not match", path: "source.go", opts: Options{Suffixes: []string{".go"}, Exclude: []string{""}}, want: true},
		{name: "unclean path still matches cleaned exclude", path: "proj/./gen/g.go", opts: Options{Suffixes: []string{".go"}, Exclude: []string{"proj/gen"}}, want: false},
		{name: "ruleset glob excludes gen", path: "proj/gen/g.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("*/gen/*")}, want: false},
		{name: "ruleset glob keeps sibling", path: "proj/ok/o.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("*/gen/*")}, want: true},
		{name: "ruleset globstar fixture", path: "pkg/fixture/x.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("*fixture*")}, want: false},
		{name: "empty ruleset pattern does not match", path: "source.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("")}, want: true},
		{name: "nil ruleset in list is skipped", path: "proj/ok/o.go", opts: Options{Suffixes: []string{".go"}, RuleSets: []*rule.RuleSet{nil, {ExcludePatterns: []string{"*/gen/*"}}}}, want: true},
		{name: "nil ruleset does not stop later patterns", path: "proj/gen/g.go", opts: Options{Suffixes: []string{".go"}, RuleSets: []*rule.RuleSet{nil, {ExcludePatterns: []string{"*/gen/*"}}}}, want: false},
		{name: "whitespace pattern still matches", path: "proj/gen/g.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("  */gen/*  ")}, want: false},
		{name: "backslash path matches glob", path: `proj\gen\g.go`, opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("*/gen/*")}, want: false},
		{name: "suffix glob gen/*", path: "proj/gen/g.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("gen/*")}, want: false},
		{name: "leading-slash glob on relative gen", path: "gen/g.go", opts: Options{Suffixes: []string{".go"}, RuleSets: excludePatternSets("*/gen/*")}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.path)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("package p\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			var patterns []string
			for _, set := range tc.opts.RuleSets {
				if set != nil {
					patterns = append(patterns, set.ExcludePatterns...)
				}
			}
			files, err := DiscoverSources(DiscoveryOptions{Paths: []string{path}, Suffixes: tc.opts.Suffixes, Exclude: tc.opts.Exclude, ExcludePatterns: patterns, IgnoreTests: tc.opts.IgnoreTests})
			if err != nil || (len(files) == 1) != tc.want {
				t.Fatalf("DiscoverSources(%q) = %v, %v; want included %v", path, files, err, tc.want)
			}
		})
	}
}

func excludePatternSets(patterns ...string) []*rule.RuleSet {
	return []*rule.RuleSet{{ExcludePatterns: patterns}}
}

func TestMatchesIgnorePattern(t *testing.T) {
	cases := []struct {
		path, pattern string
		want          bool
	}{
		{path: "proj/gen/g.go", pattern: "*/gen/*", want: true},
		{path: "proj/ok/o.go", pattern: "*/gen/*", want: false},
		{path: "proj/gen/g.go", pattern: "gen/*", want: true},
		{path: "gen/g.go", pattern: "*/gen/*", want: true},
		{path: "/proj/gen/g.go", pattern: "gen/*", want: true},
		{path: "/proj/gen/g.go", pattern: "*/gen/*", want: true},
		{path: `proj\gen\g.go`, pattern: "*/gen/*", want: true},
		{path: "proj/gen/g.go", pattern: "  */gen/*  ", want: true},
		{path: "proj/gen/g.go", pattern: "*/GEN/*", want: true},
		{path: "pkg/fixture/x.go", pattern: "*fixture*", want: true},
		{path: "source.go", pattern: "", want: false},
		{path: "source.go", pattern: "   ", want: false},
		{path: "foo/proj/gen/g.go", pattern: "proj/gen/*", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.path+"~"+tc.pattern, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), strings.TrimPrefix(tc.path, "/"))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("package p\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			files, err := DiscoverSources(DiscoveryOptions{Paths: []string{path}, ExcludePatterns: []string{tc.pattern}})
			if err != nil || (len(files) == 0) != tc.want {
				t.Fatalf("DiscoverSources(%q, %q) = %v, %v; want excluded %v", path, tc.pattern, files, err, tc.want)
			}
		})
	}
}

func TestMatchesIgnorePatternViaAbsoluteDir(t *testing.T) {
	dir := t.TempDir()
	gen := filepath.Join(dir, "gen")
	if err := os.Mkdir(gen, 0o755); err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(gen); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.WriteFile("g.go", []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		pattern string
		want    int
	}{{"*/gen/*", 0}, {"*/ok/*", 1}} {
		files, err := DiscoverSources(DiscoveryOptions{Paths: []string{"g.go"}, ExcludePatterns: []string{tc.pattern}})
		if err != nil || len(files) != tc.want {
			t.Fatalf("DiscoverSources(%q) = %v, %v; want %d files", tc.pattern, files, err, tc.want)
		}
	}
}

func TestRunFiltersDiscoveredFiles(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"included.go": "package fixture\nfunc broken( {\n",
		"ignored.txt": "not Go source\n",
		"excluded.go": "package fixture\nfunc broken( {\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	rep, err := Run(Options{Paths: []string{dir}, Exclude: []string{"excluded.go"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Errors) != 1 || filepath.Base(rep.Errors[0].File) != "included.go" {
		t.Fatalf("Run errors = %+v, want only included.go parse error", rep.Errors)
	}
}

func TestDiscoverAcceptsGoWildcard(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.go"), []byte("package p\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{filepath.Join(dir, "...")}, Suffixes: []string{".go"}})
	if err != nil {
		t.Fatalf("discover ... failed: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("advertised ... path found no files")
	}
}

func TestExternalTestPackageDoesNotMutateProductionGlobal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package p\nvar shared = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main_test.go"), []byte("package p_test\nvar shared = 1\nfunc mutate() { shared++ }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sets, err := (&ruleset.Loader{Enable: []string{"GlobalVariable"}}).Load("design")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range rep.Violations {
		if v.Rule.Name() == "GlobalVariable" && strings.HasSuffix(v.File, "main.go") {
			t.Fatalf("production shared reported mutable because p_test.shared is mutated")
		}
	}
}

func TestMixedRelAbsPathsSharePackage(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.go")
	b := filepath.Join(dir, "b.go")
	if err := os.WriteFile(a, []byte("package p\nvar shared = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("package p\nfunc mutate() { shared++ }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	absB, err := filepath.Abs(b)
	if err != nil {
		t.Fatal(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	sets, err := (&ruleset.Loader{Enable: []string{"GlobalVariable"}}).Load("design")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{"a.go", absB}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range rep.Violations {
		if v.Rule.Name() == "GlobalVariable" {
			found = true
		}
	}
	if !found {
		t.Fatal("mixed relative/absolute paths hid a cross-file global mutation")
	}
}

func TestRunResolvesPromotedMembersAcrossPackageFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"embedded.go": `package p

type Embedded struct {
	field int
}

func (e Embedded) Helper() int { return e.field }
`,
		"host.go": `package p

type Host struct {
	Embedded
	other int
}

func (h Host) A() int { return h.other + 1 }
func (h Host) B() int { return h.Helper() }
func (h Host) C() int { return h.field * 2 }
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	sets, err := (&ruleset.Loader{Enable: []string{"LackOfCohesionOfMethods"}}).Load("design")
	if err != nil {
		t.Fatalf("load design ruleset: %v", err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, v := range rep.Violations {
		if v.Rule.Name() == "LackOfCohesionOfMethods" && v.Args[0].(string) == "Host" {
			if got := v.Args[1].(int); got != 3 {
				t.Fatalf("Host LCOM4 = %d, want 3", got)
			}
			return
		}
	}
	t.Fatal("LackOfCohesionOfMethods did not report Host")
}

func TestDirectoryDiscoverySkipsHiddenAndUnderscoreDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".worktrees", "feature"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "_tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".worktrees", "feature", "code.go"), []byte("package feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_tools", "code.go"), []byte("package tools\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "code.go"), []byte("package pkg\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}, Suffixes: []string{".go"}})
	if err != nil {
		t.Fatalf("discover failed: %v", err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "code.go" || !strings.Contains(files[0], "pkg") {
		t.Fatalf("discover returned unexpected files: %v, want only pkg/code.go", files)
	}

	// Explicit path to hidden directory root should still be scanned
	explicitFiles, err := DiscoverSources(DiscoveryOptions{Paths: []string{filepath.Join(dir, ".worktrees")}, Suffixes: []string{".go"}})
	if err != nil {
		t.Fatalf("explicit discover failed: %v", err)
	}
	if len(explicitFiles) != 1 {
		t.Fatalf("explicit discover of hidden directory failed: %v", explicitFiles)
	}
}

func TestDirectoryDiscoverySkipsTestdataDirectory(t *testing.T) {
	dir := t.TempDir()
	for path, content := range map[string]string{
		filepath.Join(dir, "testdata", "fixture.go"):    "package fixture\n",
		filepath.Join(dir, "testdata", "sub", "sub.go"): "package sub\n",
		filepath.Join(dir, "pkg", "code.go"):            "package pkg\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("RecursiveSkipsTestdata", func(t *testing.T) {
		files, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}, Suffixes: []string{".go"}})
		if err != nil {
			t.Fatalf("discover failed: %v", err)
		}
		if len(files) != 1 || filepath.Base(files[0]) != "code.go" || !strings.Contains(files[0], "pkg") {
			t.Fatalf("discover returned unexpected files: %v, want only pkg/code.go", files)
		}
	})

	t.Run("ExplicitFileAnalyzed", func(t *testing.T) {
		explicitFile, err := DiscoverSources(DiscoveryOptions{Paths: []string{filepath.Join(dir, "testdata", "fixture.go")}, Suffixes: []string{".go"}})
		if err != nil {
			t.Fatalf("explicit discover file failed: %v", err)
		}
		if len(explicitFile) != 1 || filepath.Base(explicitFile[0]) != "fixture.go" {
			t.Fatalf("explicit discover file failed: %v", explicitFile)
		}
	})

	t.Run("ExplicitDirectoryAnalyzed", func(t *testing.T) {
		explicitDir, err := DiscoverSources(DiscoveryOptions{Paths: []string{filepath.Join(dir, "testdata")}, Suffixes: []string{".go"}})
		if err != nil {
			t.Fatalf("explicit discover directory failed: %v", err)
		}
		if len(explicitDir) != 2 {
			t.Fatalf("explicit discover directory failed: %v, want 2 files", explicitDir)
		}
	})

	t.Run("WildcardPathAnalyzed", func(t *testing.T) {
		wildcardDir, err := DiscoverSources(DiscoveryOptions{Paths: []string{filepath.Join(dir, "testdata", "...")}, Suffixes: []string{".go"}})
		if err != nil {
			t.Fatalf("wildcard discover failed: %v", err)
		}
		if len(wildcardDir) != 2 {
			t.Fatalf("wildcard discover failed: %v, want 2 files", wildcardDir)
		}
	})
}

func TestDirectoryDiscoverySkipsHiddenAndUnderscoreFiles(t *testing.T) {
	dir := t.TempDir()
	src := "package fixture\ntype hidden struct {\n\tunused int\n}\n"
	for _, name := range []string{"visible.go", ".ignored.go", "_ignored.go"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	recursive, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}})
	want := []string{filepath.Join(canonicalDir(t, dir), "visible.go")}
	if err != nil || !reflect.DeepEqual(recursive, want) {
		t.Fatalf("recursive sources = %v, %v; want %v", recursive, err, want)
	}

	for _, name := range []string{".ignored.go", "_ignored.go"} {
		path := filepath.Join(dir, name)
		explicit, err := DiscoverSources(DiscoveryOptions{Paths: []string{path}})
		if err != nil || !reflect.DeepEqual(explicit, []string{path}) {
			t.Fatalf("explicit sources = %v, %v; want %q", explicit, err, path)
		}
	}
}

func TestAttachPackageMethods(t *testing.T) {
	f1, err := model.ParseSource("a.go", []byte("package p\ntype S struct{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	f2, err := model.ParseSource("b.go", []byte("package p\nfunc (s *S) M() {}\nfunc Free() {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := f1.Classes[0]
	annotatePackages([]*model.File{f1, f2})
	var fnMethod, fnFree *model.Function
	for _, fn := range f2.AllFuncs {
		if fn.Name == "M" {
			fnMethod = fn
		} else if fn.Name == "Free" {
			fnFree = fn
		}
	}
	if fnMethod == nil || fnMethod.Class != c {
		t.Fatalf("fnMethod.Class = %v, want %v", fnMethod.Class, c)
	}
	if fnFree == nil || fnFree.Class != nil {
		t.Fatalf("fnFree.Class = %v, want nil", fnFree.Class)
	}
	if len(c.Methods) != 1 || c.Methods[0] != fnMethod {
		t.Fatalf("c.Methods = %v, want [fnMethod]", c.Methods)
	}
}

func TestCrossFileMethodAttachmentForClassRules(t *testing.T) {
	dir := t.TempDir()
	structCode := "package service\ntype Service struct{}\n"
	var methodCode strings.Builder
	methodCode.WriteString("package service\n")
	for i := 1; i <= 26; i++ {
		methodCode.WriteString(strings.ReplaceAll("func (s *Service) M{X}() {}\n", "{X}", string(rune('A'+(i%26)))))
	}
	// Write with unique names
	var methodCodeUnique strings.Builder
	methodCodeUnique.WriteString("package service\n")
	for i := 1; i <= 26; i++ {
		methodCodeUnique.WriteString(strings.Repeat(" ", 0))
		methodCodeUnique.WriteString("func (s *Service) Method" + string(rune('A'+i-1)) + "() {}\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(structCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "methods.go"), []byte(methodCodeUnique.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	sets, err := (&ruleset.Loader{Enable: []string{"TooManyMethods"}}).Load("codesize")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Violations) != 1 {
		t.Fatalf("TooManyMethods across files reported %d violations, want 1", len(rep.Violations))
	}
	if rep.Violations[0].Class != "Service" {
		t.Fatalf("TooManyMethods violation on class %s, want Service", rep.Violations[0].Class)
	}
}

func TestCrossFileMemberSelectedPreventsUnusedWarning(t *testing.T) {
	dir := t.TempDir()
	modelCode := `package account
type Account struct {
	balance int
	unusedField int
}
func (a *Account) calculateInterest() {}
func (a *Account) unusedMethod() {}
`
	serviceCode := `package account
func Audit(a *Account) {
	println(a.balance)
	a.calculateInterest()
}
`
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte(modelCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(serviceCode), 0o644); err != nil {
		t.Fatal(err)
	}

	sets, err := (&ruleset.Loader{Enable: []string{"UnusedPrivateField", "UnusedPrivateMethod"}}).Load("unusedcode")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Violations) != 2 {
		t.Fatalf("got %d violations, want exactly 2 (unusedField and unusedMethod)", len(rep.Violations))
	}
	for _, v := range rep.Violations {
		if strings.Contains(v.Description, "balance") || strings.Contains(v.Description, "calculateInterest") {
			t.Fatalf("falsely reported cross-file used member: %s", v.Description)
		}
	}
}

func TestCrossFileMemberSelectionScopesUnrelatedTypes(t *testing.T) {
	dir := t.TempDir()
	declarations := `package account

type S struct {
	secret int
}

type T struct {
	secret int
}

func (S) do() {}
func (T) do() {}
`
	uses := `package account

var _ = T{secret: 1}

func use(t T) {
	t.do()
}
`
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte(declarations), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(uses), 0o644); err != nil {
		t.Fatal(err)
	}

	sets, err := (&ruleset.Loader{Enable: []string{"UnusedPrivateField", "UnusedPrivateMethod"}}).Load("unusedcode")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Violations) != 2 {
		t.Fatalf("got %d violations, want S.secret and S.do: %+v", len(rep.Violations), rep.Violations)
	}
	var fieldFound, methodFound bool
	for _, violation := range rep.Violations {
		switch violation.Rule.Name() {
		case "UnusedPrivateField":
			fieldFound = violation.BeginLine == 4
		case "UnusedPrivateMethod":
			methodFound = violation.Class == "S" && violation.Method == "do"
		}
	}
	if !fieldFound || !methodFound {
		t.Fatalf("violations = %+v, want only S.secret and S.do", rep.Violations)
	}
}

func TestCrossFileUnkeyedLiteralPreventsUnusedFieldWarning(t *testing.T) {
	dir := t.TempDir()
	modelCode := `package account
type key struct {
	typ string
	ptr any
}
`
	serviceCode := `package account
func Seen(seen map[key]bool, typ string, ptr any) bool {
	k := key{typ, ptr}
	if seen[k] {
		return true
	}
	seen[k] = true
	return false
}
`
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte(modelCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(serviceCode), 0o644); err != nil {
		t.Fatal(err)
	}

	sets, err := (&ruleset.Loader{Enable: []string{"UnusedPrivateField"}}).Load("unusedcode")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Violations) != 0 {
		t.Fatalf("violations = %+v, want none: key fields are populated by a sibling-file positional literal", rep.Violations)
	}
}

func TestCrossFileInterfaceSatisfiesMethodFromSiblingFile(t *testing.T) {
	dir := t.TempDir()
	// The interface is declared in the file analyzed after the implementation,
	// so a first-file-only aggregation would miss it.
	modelCode := `package account

type Ledger struct{}

func (l *Ledger) reconcile() {}
`
	ifaceCode := `package account

type Book interface {
	reconcile()
}
`
	if err := os.WriteFile(filepath.Join(dir, "model.go"), []byte(modelCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "service.go"), []byte(ifaceCode), 0o644); err != nil {
		t.Fatal(err)
	}

	sets, err := (&ruleset.Loader{Enable: []string{"UnusedPrivateMethod"}}).Load("unusedcode")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Violations) != 0 {
		t.Fatalf("violations = %+v, want none: reconcile() satisfies Book declared in a sibling file", rep.Violations)
	}
}

func runPackageUnusedCode(t *testing.T, files map[string]string, ruleNames ...string) []*rule.Violation {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sets, err := (&ruleset.Loader{Enable: ruleNames}).Load("unusedcode")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	return rep.Violations
}

func TestCrossFileNonStructMethodExpressionsPreventUnusedMethodFalsePositive(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"types.go": `package p

type StatusCode int
func (s StatusCode) selectedByConversion() {}
func (s StatusCode) selectedByMethodExpression() {}
`,
		"use.go": `package p
func use() {
	StatusCode(1).selectedByConversion()
	StatusCode.selectedByMethodExpression(StatusCode(1))
}
`,
	}, "UnusedPrivateMethod")
	if len(violations) != 0 {
		t.Fatalf("violations = %+v, want none: sibling-file conversions and method expressions select the methods", violations)
	}
}

func TestCrossFileFunctionReturnTypePreventsUnusedMemberFalsePositive(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"a.go": `package p
type worker struct { field int }
func (w *worker) work() {}
func newWorker() *worker { return &worker{} }
`,
		"b.go": `package p
func Run() {
	w := newWorker()
	w.work()
	_ = w.field
}
`,
	}, "UnusedPrivateField", "UnusedPrivateMethod")
	if len(violations) != 0 {
		t.Fatalf("violations = %+v, want none", violations)
	}
}

func TestCrossFileStructValueReturnTypePreventsUnusedMemberFalsePositive(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"a.go": `package p
type S struct { count int }
func (s S) process() {}
func NewS() S { return S{} }
`,
		"b.go": `package p
func F2() int {
	s := NewS()
	s.process()
	return s.count
}
`,
	}, "UnusedPrivateField", "UnusedPrivateMethod")
	if len(violations) != 0 {
		t.Fatalf("violations = %+v, want none", violations)
	}
}

func TestCrossFileMultiReturnFunctionPreventsUnusedMemberFalsePositive(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"a.go": `package p
type worker struct { field int }
func (w *worker) work() {}
func newWorker() (*worker, error) { return &worker{}, nil }
`,
		"b.go": `package p
func Run() error {
	w, err := newWorker()
	if err != nil {
		return err
	}
	w.work()
	_ = w.field
	return nil
}
`,
	}, "UnusedPrivateField", "UnusedPrivateMethod")
	if len(violations) != 0 {
		t.Fatalf("violations = %+v, want none", violations)
	}
}

func TestCrossFileInterfaceReturnTypePreventsUnusedMemberFalsePositive(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"a.go": `package p
type worker struct { field int }
func (w *worker) work() {}
type creator interface {
	Create() (*worker, error)
}
`,
		"b.go": `package p
func Run(c creator) error {
	w, err := c.Create()
	if err != nil {
		return err
	}
	w.work()
	_ = w.field
	return nil
}
`,
	}, "UnusedPrivateField", "UnusedPrivateMethod")
	if len(violations) != 0 {
		t.Fatalf("violations = %+v, want none", violations)
	}
}

func TestCrossFileFunctionReturnTypeStillFlagsGenuinelyUnusedMembers(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"a.go": `package p
type worker struct {
	usedField   int
	unusedField int
}
func (w *worker) usedWork() {}
func (w *worker) unusedWork() {}
func newWorker() *worker { return &worker{} }
`,
		"b.go": `package p
func Run() {
	w := newWorker()
	w.usedWork()
	_ = w.usedField
}
`,
	}, "UnusedPrivateField", "UnusedPrivateMethod")
	if len(violations) != 2 {
		t.Fatalf("got %d violations, want 2: %+v", len(violations), violations)
	}
	var fieldFound, methodFound bool
	for _, v := range violations {
		if v.Rule.Name() == "UnusedPrivateField" && v.BeginLine == 4 {
			fieldFound = true
		}
		if v.Rule.Name() == "UnusedPrivateMethod" && v.Method == "unusedWork" {
			methodFound = true
		}
	}
	if !fieldFound || !methodFound {
		t.Fatalf("violations = %+v, want unusedField and unusedWork", violations)
	}
}

func TestDiscoverExcludeNormalizesDotPrefix(t *testing.T) {
	chdirExcludeFixture(t)
	want := []string{filepath.FromSlash("proj/ok/o.go")}
	cases := []struct {
		name    string
		paths   []string
		exclude []string
	}{
		{name: "walk + dotted exclude", paths: []string{"proj"}, exclude: []string{"./proj/gen"}},
		{name: "walk + plain exclude", paths: []string{"proj"}, exclude: []string{"proj/gen"}},
		{name: "explicit dotted list + dotted exclude", paths: []string{"./proj/gen/g.go", "./proj/ok/o.go"}, exclude: []string{"./proj/gen"}},
		{name: "explicit dotted list + plain exclude", paths: []string{"./proj/gen/g.go", "./proj/ok/o.go"}, exclude: []string{"proj/gen"}},
		{name: "pattern expansion + dotted exclude", paths: []string{"./proj/..."}, exclude: []string{"./proj/gen"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files, err := DiscoverSources(DiscoveryOptions{Paths: tc.paths, Suffixes: []string{".go"}, Exclude: tc.exclude})
			if err != nil {
				t.Fatalf("discover: %v", err)
			}
			if !sameStrings(files, want) {
				t.Fatalf("discover = %v, want %v", files, want)
			}
		})
	}
}

func TestDiscoverReportsCleanedPaths(t *testing.T) {
	chdirExcludeFixture(t)
	want := []string{filepath.FromSlash("proj/gen/g.go"), filepath.FromSlash("proj/ok/o.go")}
	walked, err := DiscoverSources(DiscoveryOptions{Paths: []string{"proj"}, Suffixes: []string{".go"}})
	if err != nil {
		t.Fatalf("walk discover: %v", err)
	}
	explicit, err := DiscoverSources(DiscoveryOptions{Paths: []string{"./proj/gen/g.go", "./proj/ok/o.go"}, Suffixes: []string{".go"}})
	if err != nil {
		t.Fatalf("explicit discover: %v", err)
	}
	if !sameStrings(walked, want) {
		t.Fatalf("walked = %v, want %v", walked, want)
	}
	if !sameStrings(explicit, want) {
		t.Fatalf("explicit = %v, want %v", explicit, want)
	}
}

func TestDiscoverSourcesFollowsSymlinkRootsAndDeduplicatesAliases(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "fixture.go")
	if err := os.WriteFile(file, []byte("package p\nfunc f(a, b, c, d, e, f2, g, h, i, j, k int) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "symlink-root")
	if err := os.Symlink(dir, root); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias.go")
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	linkedParent := filepath.Join(t.TempDir(), "linked-parent")
	if err := os.Symlink(filepath.Dir(dir), linkedParent); err != nil {
		t.Fatal(err)
	}
	linkedDir := filepath.Join(linkedParent, filepath.Base(dir))
	linkedFile := filepath.Join(linkedDir, "fixture.go")
	canonicalFile := filepath.Join(canonicalDir(t, dir), "fixture.go")
	cases := []struct {
		name  string
		paths []string
		want  string
	}{
		{name: "target directory", paths: []string{dir}, want: canonicalFile},
		{name: "symlink root", paths: []string{root}, want: canonicalFile},
		{name: "target plus symlink alias", paths: []string{file, alias}, want: file},
		{name: "directory under symlinked parent", paths: []string{linkedDir}, want: canonicalFile},
		{name: "file under symlinked parent", paths: []string{linkedFile, file}, want: linkedFile},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files, err := DiscoverSources(DiscoveryOptions{Paths: tc.paths})
			if err != nil || !reflect.DeepEqual(files, []string{tc.want}) {
				t.Fatalf("DiscoverSources = %v, %v; want %q", files, err, tc.want)
			}
		})
	}
}

func TestDiscoverExcludeMatchingNothing(t *testing.T) {
	chdirExcludeFixture(t)
	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{"proj"}, Suffixes: []string{".go"}, Exclude: []string{"./no/such"}})
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("discover = %v, want 2 files", files)
	}
}

func chdirExcludeFixture(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, rel := range []string{"proj/gen/g.go", "proj/ok/o.go"} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package X\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
}

func sameStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestAttachPackageMethodsResolvesCrossFileTypeAlias(t *testing.T) {
	f1, err := model.ParseSource("a.go", []byte("package p\ntype original struct{}\n"))
	if err != nil {
		t.Fatal(err)
	}
	f2, err := model.ParseSource("b.go", []byte("package p\ntype alias = original\nfunc (alias) m() {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	c := f1.Classes[0]
	annotatePackages([]*model.File{f1, f2})
	if len(c.Methods) != 1 || c.Methods[0].Name != "m" {
		t.Fatalf("original.Methods = %v, want [m]", c.Methods)
	}
	if c.Methods[0].Class != c {
		t.Fatalf("m.Class = %v, want original", c.Methods[0].Class)
	}
}

func otherGOOS() string {
	if runtime.GOOS == "windows" {
		return "linux"
	}
	return "windows"
}

func otherGOARCH() string {
	if runtime.GOARCH == "amd64" {
		return "arm64"
	}
	return "amd64"
}

func writeSources(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
}

func unusedMethodSets(t *testing.T) []*rule.RuleSet {
	t.Helper()
	sets, err := (&ruleset.Loader{Enable: []string{"UnusedPrivateMethod"}}).Load("unusedcode")
	if err != nil {
		t.Fatalf("load ruleset: %v", err)
	}
	return sets
}

func violationFiles(rep *report.Report) []string {
	var names []string
	for _, v := range rep.Violations {
		names = append(names, filepath.Base(v.File))
	}
	return names
}

func TestDirectoryDiscoverySkipsFilesExcludedByBuildConstraints(t *testing.T) {
	dir := t.TempDir()
	other := otherGOOS()
	otherArch := otherGOARCH()
	unused := "package p\n\ntype t struct{}\n\nfunc (t) unusedPriv() {}\n"
	writeSources(t, dir, map[string]string{
		"a.go":                        "package p\n\nfunc Used() {}\n",
		"ignored.go":                  "//go:build ignore\n\n" + unused,
		"tagged.go":                   "//go:build " + other + "\n\n" + unused,
		"tagged_arch.go":              "//go:build " + otherArch + "\n\n" + unused,
		"negated.go":                  "//go:build !" + runtime.GOOS + "\n\n" + unused,
		"suffix_" + other + ".go":     unused,
		"suffix_" + otherArch + ".go": unused,
	})

	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}})
	want := []string{filepath.Join(canonicalDir(t, dir), "a.go")}
	if err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("DiscoverSources = %v, %v; want %v", files, err, want)
	}
}

func TestDirectoryDiscoveryKeepsFilesMatchingBuildContext(t *testing.T) {
	dir := t.TempDir()
	unused := "package p\n\ntype t struct{}\n\nfunc (t) unusedPriv() {}\n"
	name := "active_" + runtime.GOOS + ".go"
	writeSources(t, dir, map[string]string{
		"a.go": "package p\n\nfunc Used() {}\n",
		name:   "//go:build " + runtime.GOOS + "\n\n" + unused,
	})

	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}})
	canonical := canonicalDir(t, dir)
	want := []string{filepath.Join(canonical, "a.go"), filepath.Join(canonical, name)}
	if err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("DiscoverSources = %v, %v; want %v", files, err, want)
	}
}

func TestDirectoryDiscoveryKeepsFilesMatchingGOARCHContext(t *testing.T) {
	dir := t.TempDir()
	unused := "package p\n\ntype t struct{}\n\nfunc (t) unusedPriv() {}\n"
	name := "active_" + runtime.GOARCH + ".go"
	writeSources(t, dir, map[string]string{
		"a.go": "package p\n\nfunc Used() {}\n",
		name:   "//go:build " + runtime.GOARCH + "\n\n" + unused,
	})

	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}})
	canonical := canonicalDir(t, dir)
	want := []string{filepath.Join(canonical, "a.go"), filepath.Join(canonical, name)}
	if err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("DiscoverSources = %v, %v; want %v", files, err, want)
	}
}

func TestInactiveFileDoesNotHideUnusedMemberInActiveFile(t *testing.T) {
	dir := t.TempDir()
	writeSources(t, dir, map[string]string{
		"model.go": "package p\n\ntype T struct{}\n\nfunc (T) helper() {}\n",
		"use.go":   "//go:build ignore\n\npackage p\n\nfunc Use(t T) { t.helper() }\n",
	})

	rep, err := Run(Options{Paths: []string{dir}, RuleSets: unusedMethodSets(t)})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := violationFiles(rep); len(got) != 1 || got[0] != "model.go" {
		t.Fatalf("violations = %v, want helper reported in model.go", got)
	}
}

func TestExplicitFileInputIgnoresBuildConstraints(t *testing.T) {
	dir := t.TempDir()
	unused := "package p\n\ntype t struct{}\n\nfunc (t) unusedPriv() {}\n"
	names := []string{"ignored.go", "suffix_" + otherGOOS() + ".go"}
	writeSources(t, dir, map[string]string{
		names[0]: "//go:build ignore\n\n" + unused,
		names[1]: unused,
	})

	for _, name := range names {
		path := filepath.Join(dir, name)
		files, err := DiscoverSources(DiscoveryOptions{Paths: []string{path}})
		if err != nil || !reflect.DeepEqual(files, []string{path}) {
			t.Fatalf("explicit %s = %v, %v; want %q", name, files, err, path)
		}
	}
}

func TestDirectoryDiscoveryAppliesBuildContextOnlyToGoFiles(t *testing.T) {
	dir := t.TempDir()
	name := "fixture_" + otherGOOS() + ".tpl"
	writeSources(t, dir, map[string]string{
		name: "package p\n\ntype t struct{}\n\nfunc (t) unusedPriv() {}\n",
	})

	files, err := DiscoverSources(DiscoveryOptions{Paths: []string{dir}, Suffixes: []string{".tpl"}})
	want := []string{filepath.Join(canonicalDir(t, dir), name)}
	if err != nil || !reflect.DeepEqual(files, want) {
		t.Fatalf("DiscoverSources = %v, %v; want %v", files, err, want)
	}
}

func TestDirectoryDiscoveryReportsUnreadableGoFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file permissions cannot make the file unreadable")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "locked.go")
	if err := os.WriteFile(path, []byte("package p\n"), 0o000); err != nil {
		t.Fatalf("write locked.go: %v", err)
	}

	rep, err := Run(Options{Paths: []string{dir}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Errors) != 1 || filepath.Base(rep.Errors[0].File) != "locked.go" {
		t.Fatalf("Run errors = %+v, want locked.go read error", rep.Errors)
	}
}

// TestExplicitnessCallChainCompletesWithinBudget is a performance regression
// guard for the per-root effect-graph rebuild. A chain of 150 functions
// each calling the previous one must stay within a small multiple of the
// same-sized independent functions. The previous implementation rebuilt
// a graph per function per rule and needed more than twice the budget.
func TestExplicitnessCallChainCompletesWithinBudget(t *testing.T) {
	const n = 150
	chain := callChainSource(n, true)
	indep := callChainSource(n, false)
	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatal(err)
	}
	run := func(src string) (*report.Report, time.Duration) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
		if err != nil {
			t.Fatal(err)
		}
		return rep, time.Since(start)
	}
	// Take the minimum of three runs so cold caches and load spikes do
	// not decide the ratio.
	mind := func(src string) (*report.Report, time.Duration) {
		var rep *report.Report
		best := time.Duration(1 << 62)
		for range 3 {
			var elapsed time.Duration
			rep, elapsed = run(src)
			if elapsed < best {
				best = elapsed
			}
		}
		return rep, best
	}
	indepRep, indepTime := mind(indep)
	if len(indepRep.Violations) != n {
		t.Fatalf("independent: got %d violations, want %d", len(indepRep.Violations), n)
	}
	chainRep, chainTime := mind(chain)
	if len(chainRep.Violations) != n {
		t.Fatalf("chain: got %d violations, want %d", len(chainRep.Violations), n)
	}
	if chainTime > 100*indepTime {
		t.Fatalf("chain took %v, independent took %v: ratio exceeds 100x budget", chainTime, indepTime)
	}
}

func callChainSource(n int, chain bool) string {
	var src strings.Builder
	src.WriteString("package p\nimport \"fmt\"\nfunc F0(v int) { fmt.Println(v) }\n")
	for i := 1; i < n; i++ {
		if chain {
			fmt.Fprintf(&src, "func F%d(v int) { F%d(v) }\n", i, i-1)
		} else {
			fmt.Fprintf(&src, "func F%d(v int) { fmt.Println(v) }\n", i)
		}
	}
	return src.String()
}

func TestExplicitnessPromotedGenericAliasAcrossFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"worker.go": "package p\ntype Worker[T any] struct{}\nfunc (*Worker[T]) Run(s []int) { s[0] = 1 }\n",
		"alias.go":  "package p\ntype Alias[T any] = Worker[T]\ntype Other[T any] = Alias[T]\n",
		"use.go":    "package p\ntype Root struct { *Other[int] }\nfunc use(r Root, s []int) { r.Run(s) }\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sets, err := (&ruleset.Loader{}).Load("explicitness")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Paths: []string{dir}, RuleSets: sets})
	if err != nil {
		t.Fatal(err)
	}
	var outputs int
	for _, v := range rep.Violations {
		if v.Function != "use" {
			continue
		}
		if v.Rule.Name() == "UnknownEffect" {
			t.Errorf("unexpected unknown effect: %+v", v)
		}
		if v.Rule.Name() == "ImplicitOutput" && strings.Contains(v.Description, "write through parameter s") {
			outputs++
		}
	}
	if outputs != 1 {
		t.Errorf("got %d caller slice writes, want 1; violations: %+v", outputs, rep.Violations)
	}
}

func TestCrossFileNestedInterfaceSatisfiesMethod(t *testing.T) {
	violations := runPackageUnusedCode(t, map[string]string{
		"types.go": "package p\n\ntype Res struct{}\n\nfunc (Res) flush() {}\n",
		"use.go":   "package p\n\nfunc Run(v any) {\n\tif f, ok := v.(interface{ flush() }); ok {\n\t\tf.flush()\n\t}\n}\n",
	}, "UnusedPrivateMethod")
	if len(violations) != 0 {
		t.Fatalf("violations = %+v, want none: nested interface in sibling file satisfies flush()", violations)
	}
}
