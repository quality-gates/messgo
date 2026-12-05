// Package rules_test runs each built-in ruleset against crafted Go fixtures and
// asserts the exact set of rules that fire, with their lines. This is the
// automated counterpart to the manual phpmd parity checks: it pins down the
// behavior of every rule analog.
package rules_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/quality-gates/messgo/internal/model"
	"github.com/quality-gates/messgo/internal/rule"
	"github.com/quality-gates/messgo/internal/ruleset"
)

type hit struct {
	rule string
	line int
}

func analyze(t *testing.T, src, rulesetID string) []hit {
	t.Helper()
	f, err := model.ParseSource("fixture.go", []byte("package fixture\n"+src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	loader := &ruleset.Loader{}
	sets, err := loader.Load(rulesetID)
	if err != nil {
		t.Fatalf("load ruleset %s: %v", rulesetID, err)
	}
	vs := rule.Analyze(f, sets)
	var hits []hit
	for _, v := range vs {
		// Subtract the synthetic "package fixture\n" prepended line.
		hits = append(hits, hit{v.Rule.Name(), v.BeginLine - 1})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].line != hits[j].line {
			return hits[i].line < hits[j].line
		}
		return hits[i].rule < hits[j].rule
	})
	return hits
}

func has(hits []hit, name string) bool {
	for _, h := range hits {
		if h.rule == name {
			return true
		}
	}
	return false
}

func mustHave(t *testing.T, hits []hit, names ...string) {
	t.Helper()
	for _, n := range names {
		if !has(hits, n) {
			t.Errorf("expected rule %q to fire; got %v", n, hits)
		}
	}
}

func mustNotHave(t *testing.T, hits []hit, names ...string) {
	t.Helper()
	for _, n := range names {
		if has(hits, n) {
			t.Errorf("did not expect rule %q to fire; got %v", n, hits)
		}
	}
}

func countRule(hits []hit, name string) int {
	count := 0
	for _, h := range hits {
		if h.rule == name {
			count++
		}
	}
	return count
}

func mustHaveCount(t *testing.T, hits []hit, name string, expected int) {
	t.Helper()
	mustHave(t, hits, name)
	if got := countRule(hits, name); got != expected {
		t.Errorf("expected %d hits for rule %q; got %d", expected, name, got)
	}
}

func TestCodeSize(t *testing.T) {
	src := `
func manyParams(a, b, c, d, e, f, g, h, i, j, k int) {}

type Big struct {
	A, B, C, D, E, F, G, H int
	I, J, K, L, M, N, O, P int
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "ExcessiveParameterList", "TooManyFields")
}

func TestInterfaceSizeFiresTooManyMethods(t *testing.T) {
	// An interface with more than 10 methods fires TooManyMethods (the
	// interface-size defect fix: the rule now implements ApplyInterface).
	// TooManyPublicMethods and ExcessivePublicCount short-circuit on
	// interfaces — their measures collapse to method count and would
	// duplicate the single smell.
	src := `
type Fat interface {
	Method01()
	Method02()
	Method03()
	Method04()
	Method05()
	Method06()
	Method07()
	Method08()
	Method09()
	Method10()
	Method11()
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "TooManyMethods")
	mustNotHave(t, hits, "TooManyPublicMethods", "ExcessivePublicCount")
}

func TestInterfaceSizeUnderThresholdDoesNotFire(t *testing.T) {
	src := `
type Lean interface {
	Method01()
	Method02()
	Method03()
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "TooManyMethods")
}

func TestInterfaceSizeThresholdConfigurable(t *testing.T) {
	// The interface threshold is configurable via the maxifacemethods
	// property and defaults to 10; lowering it to 2 makes a 3-method
	// interface fire.
	src := `
type Trio interface {
	A()
	B()
	C()
}
`
	f, err := model.ParseSource("fixture.go", []byte("package fixture\n"+src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	loader := &ruleset.Loader{}
	sets, err := loader.Load("codesize")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, r := range sets[0].Rules {
		if r.Name() == "TooManyMethods" {
			cfg, ok := r.(rule.Configurable)
			if !ok {
				t.Fatalf("TooManyMethods is not Configurable")
			}
			if err := cfg.Configure(rule.Properties{"maxifacemethods": "2"}); err != nil {
				t.Fatalf("configure: %v", err)
			}
		}
	}
	vs := rule.Analyze(f, sets)
	var found bool
	for _, v := range vs {
		if v.Rule.Name() == "TooManyMethods" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected TooManyMethods to fire with maxifacemethods=2; it did not")
	}
}

func TestNestingDepthFiresOnDeepControlFlow(t *testing.T) {
	// Six levels of nested if: depth 6 > default threshold 5.
	src := `
func arrow(a, b, c, d, e, f bool) {
	if a {
		if b {
			if c {
				if d {
					if e {
						if f {
							return
						}
					}
				}
			}
		}
	}
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "NestingDepth")
}

func TestNestingDepthFiresOnDeepControlFlowInFunctionLiteral(t *testing.T) {
	// The same six levels, written inside a deferred closure.
	src := `
func arrow(a, b, c, d, e, f bool) {
	defer func() {
		if a {
			if b {
				if c {
					if d {
						if e {
							if f {
								return
							}
						}
					}
				}
			}
		}
	}()
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "NestingDepth")
}

func TestNestingDepthDoesNotFireOnShallowFlow(t *testing.T) {
	src := `
func shallow(a, b bool) {
	if a {
		if b {
			return
		}
	}
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "NestingDepth")
}

func TestFunctionResultCountFiresOnManyReturns(t *testing.T) {
	// Four return values > default threshold 3.
	src := `
func many() (int, int, int, int) {
	return 1, 2, 3, 4
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "ExcessiveReturnCount")
}

func TestFunctionResultCountDoesNotFireOnFewReturns(t *testing.T) {
	src := `
func few() (int, error) {
	return 0, nil
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "ExcessiveReturnCount")
}

func TestNakedReturnFiresOnComplexNamedResultFunc(t *testing.T) {
	// Named results + naked return + CCN ≥ 10 (10 ifs → CCN 11).
	src := `
func complex() (a, b, c, d, e, f, g, h, i, j, k int) {
	if a > 0 { b++ }
	if b > 0 { c++ }
	if c > 0 { d++ }
	if d > 0 { e++ }
	if e > 0 { f++ }
	if f > 0 { g++ }
	if g > 0 { h++ }
	if h > 0 { i++ }
	if i > 0 { j++ }
	if j > 0 { k++ }
	return
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "NakedReturn")
}

func TestNakedReturnDoesNotFireOnShortNamedResultFunc(t *testing.T) {
	src := `
func simple() (a, b int) {
	a, b = 1, 2
	return
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "NakedReturn")
}

func TestNakedReturnDoesNotFireOnExplicitReturn(t *testing.T) {
	// High CCN but explicit return values — not a naked return.
	src := `
func explicit() (a, b, c, d, e, f, g, h, i, j, k int) {
	if a > 0 { b++ }
	if b > 0 { c++ }
	if c > 0 { d++ }
	if d > 0 { e++ }
	if e > 0 { f++ }
	if f > 0 { g++ }
	if g > 0 { h++ }
	if h > 0 { i++ }
	if i > 0 { j++ }
	if j > 0 { k++ }
	return a, b, c, d, e, f, g, h, i, j, k
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "NakedReturn")
}

func TestNakedReturnIgnoresVoidFuncWithBareReturn(t *testing.T) {
	// High CCN but no named results — bare return is not the naked-return smell.
	src := `
func voidComplex() {
	a := 1
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	if a > 0 { a++ }
	return
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "NakedReturn")
}

func TestCognitiveComplexityFiresOnDeepNesting(t *testing.T) {
	// Six nested ifs: cognitive complexity = 1+2+3+4+5+6 = 21 (>= default 20),
	// but CCN = 7 (< 10) — so CognitiveComplexity fires but CyclomaticComplexity
	// does not. This is the key difference: cognitive complexity penalises nesting.
	src := `
func deepNest(a, b, c, d, e, f bool) {
	if a {
		if b {
			if c {
				if d {
					if e {
						if f {
							return
						}
					}
				}
			}
		}
	}
}
`
	hits := analyze(t, src, "codesize")
	mustHave(t, hits, "CognitiveComplexity")
	mustNotHave(t, hits, "CyclomaticComplexity")
}

// Regression for quality-gates/messgo#144: showMethodsComplexity=false must
// suppress per-method CyclomaticComplexity violations instead of being
// silently ignored.
func TestCyclomaticComplexityShowMethodsComplexityOverride(t *testing.T) {
	src := `
func complexFunc(x int) {
	if x > 0 {
		println(x)
	}
}
`
	for _, tc := range []struct {
		showMethodsComplexity string
		wantViolation         bool
	}{
		{showMethodsComplexity: "true", wantViolation: true},
		{showMethodsComplexity: "false", wantViolation: false},
	} {
		t.Run("showMethodsComplexity="+tc.showMethodsComplexity, func(t *testing.T) {
			hits := analyzeControversialRule(t, src, "codesize/CyclomaticComplexity", fmt.Sprintf(`
      <property name="reportLevel" value="2"/>
      <property name="showMethodsComplexity" value="%s"/>
`, tc.showMethodsComplexity))
			if got := has(hits, "CyclomaticComplexity"); got != tc.wantViolation {
				t.Fatalf("CyclomaticComplexity violation = %t, want %t; hits = %v", got, tc.wantViolation, hits)
			}
		})
	}
}

func TestCognitiveComplexityDoesNotFireOnSimpleFunc(t *testing.T) {
	src := `
func simple(a bool) {
	if a {
		return
	}
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "CognitiveComplexity")
}

func TestCognitiveComplexityThresholdConfigurable(t *testing.T) {
	// Cognitive complexity of this function is 3 (if=1, nested if=2).
	// Lowering the threshold to 2 makes it fire.
	src := `
func mild(a, b bool) {
	if a {
		if b {
			return
		}
	}
}
`
	f, err := model.ParseSource("fixture.go", []byte("package fixture\n"+src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	loader := &ruleset.Loader{}
	sets, err := loader.Load("codesize")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, r := range sets[0].Rules {
		if r.Name() == "CognitiveComplexity" {
			cfg, ok := r.(rule.Configurable)
			if !ok {
				t.Fatalf("CognitiveComplexity is not Configurable")
			}
			if err := cfg.Configure(rule.Properties{"reportLevel": "2"}); err != nil {
				t.Fatalf("configure: %v", err)
			}
		}
	}
	vs := rule.Analyze(f, sets)
	var found bool
	for _, v := range vs {
		if v.Rule.Name() == "CognitiveComplexity" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected CognitiveComplexity to fire with reportLevel=2; it did not")
	}
}

func TestUncheckedTypeAssertionFiresOnBareAssertion(t *testing.T) {
	src := `
func assert(x any) int {
	return x.(int)
}
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "UncheckedTypeAssertion")
}

func TestUncheckedTypeAssertionDoesNotFireOnCommaOK(t *testing.T) {
	src := `
func assert(x any) (int, bool) {
	v, ok := x.(int)
	return v, ok
}
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "UncheckedTypeAssertion")
}

func TestUncheckedTypeAssertionDoesNotFireOnParenthesizedCommaOK(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "short declaration",
			src: `
func assert(x any) (int, bool) {
	v, ok := (x.(int))
	return v, ok
}
`,
		},
		{
			name: "nested parentheses",
			src: `
func assert(x any) (int, bool) {
	v, ok := ((x.(int)))
	return v, ok
}
`,
		},
		{
			name: "var declaration",
			src: `
func assert(x any) (int, bool) {
	var v, ok = (x.(int))
	return v, ok
}
`,
		},
		{
			name: "if init statement",
			src: `
func assert(x any) bool {
	if v, ok := (x.(int)); ok {
		return v > 0
	}
	return false
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := analyze(t, tc.src, "opinionated")
			mustNotHave(t, hits, "UncheckedTypeAssertion")
		})
	}
}

func TestUncheckedTypeAssertionFiresOnParenthesizedUncheckedAssertion(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "parenthesized return",
			src: `
func assert(x any) int {
	return (x.(int))
}
`,
		},
		{
			name: "parenthesized assignment",
			src: `
func assert(x any) {
	v := (x.(int))
	println(v)
}
`,
		},
		{
			name: "nested parenthesized assignment",
			src: `
func assert(x any) {
	v := ((x.(int)))
	println(v)
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hits := analyze(t, tc.src, "opinionated")
			mustHave(t, hits, "UncheckedTypeAssertion")
		})
	}
}

func TestUncheckedTypeAssertionDoesNotFireOnTypeSwitch(t *testing.T) {
	src := `
func classify(x any) string {
	switch v := x.(type) {
	case int:
		return "int"
	default:
		return "other"
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "UncheckedTypeAssertion")
}

func TestIdenticalBranchesFiresOnIfElse(t *testing.T) {
	src := `
func branch(cond bool) {
	if cond {
		doX()
		doY()
	} else {
		doX()
		doY()
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "IdenticalBranches")
}

func TestIdenticalBranchesDoesNotFireOnDifferentBodies(t *testing.T) {
	src := `
func branch(cond bool) {
	if cond {
		doX()
	} else {
		doY()
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "IdenticalBranches")
}

func TestIdenticalBranchesFiresOnSwitchCases(t *testing.T) {
	src := `
func branch(n int) {
	switch n {
	case 1:
		handle()
	case 2:
		handle()
	default:
		other()
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "IdenticalBranches")
}

func TestStructEmbeddingDepthFiresOnDeepChain(t *testing.T) {
	src := `
type A struct{}
type B struct{ A }
type C struct{ B }
type D struct{ C }
type E struct{ D }
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "StructEmbeddingDepth")
}

func TestStructEmbeddingDepthDoesNotFireOnShallowChain(t *testing.T) {
	src := `
type A struct{}
type B struct{ A }
type C struct{ B }
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "StructEmbeddingDepth")
}

func TestStructEmbeddingDepthDoesNotTraverseLocalStructOnCrossPackageEmbedding(t *testing.T) {
	src := `
import (
	"sync"
	"other/pkg"
)

type Mutex struct {
	A
}
type A struct {
	B
}
type B struct {
	C
}
type C struct{}

type SafeCounter struct {
	sync.Mutex
}

type SafeCounterPtr struct {
	*sync.Mutex
}

type SafeGeneric struct {
	pkg.Mutex[int]
}

type SafeGenericPtr struct {
	*pkg.Mutex[int, string]
}

type DeepLocal struct {
	Mutex
}
`
	hits := analyze(t, src, "opinionated")
	var structEmbeddingHits []hit
	for _, h := range hits {
		if h.rule == "StructEmbeddingDepth" {
			structEmbeddingHits = append(structEmbeddingHits, h)
		}
	}
	if len(structEmbeddingHits) != 1 {
		t.Fatalf("expected exactly 1 StructEmbeddingDepth hit (on DeepLocal), got %d: %+v", len(structEmbeddingHits), structEmbeddingHits)
	}
}

func TestStructEmbeddingDepthCrossPackageMultiFile(t *testing.T) {
	file1Src := `package fixture
type Mutex struct {
	A
}
type A struct {
	B
}
type B struct {
	C
}
type C struct{}
`
	file2Src := `package fixture
import "sync"
type SafeCounter struct {
	sync.Mutex
}
type DeepLocal struct {
	Mutex
}
`
	f1, err := model.ParseSource("a.go", []byte(file1Src))
	if err != nil {
		t.Fatalf("parse a.go: %v", err)
	}
	f2, err := model.ParseSource("b.go", []byte(file2Src))
	if err != nil {
		t.Fatalf("parse b.go: %v", err)
	}
	pkgClasses := append([]*model.Class{}, f1.Classes...)
	pkgClasses = append(pkgClasses, f2.Classes...)
	f1.PackageClasses = pkgClasses
	f2.PackageClasses = pkgClasses

	loader := &ruleset.Loader{}
	sets, err := loader.Load("opinionated")
	if err != nil {
		t.Fatalf("load ruleset: %v", err)
	}

	vs2 := rule.Analyze(f2, sets)
	var hits2 []string
	for _, v := range vs2 {
		if v.Rule.Name() == "StructEmbeddingDepth" {
			hits2 = append(hits2, v.Description)
		}
	}
	if len(hits2) != 1 {
		t.Fatalf("expected 1 StructEmbeddingDepth hit on DeepLocal in b.go, got %d: %v", len(hits2), hits2)
	}
	if !strings.Contains(hits2[0], "DeepLocal") {
		t.Errorf("expected violation to mention DeepLocal, got %s", hits2[0])
	}
}

func TestNaming(t *testing.T) {
	src := `
const my_constant = 5

type Fo struct{ x int }

func (f *Fo) a(b int) int { return b }

func getActive() bool { return true }
`
	hits := analyze(t, src, "naming")
	mustHave(t, hits,
		"ConstantNamingConventions",
		"ShortClassName",
		"ShortVariable",
		"ShortMethodName",
		"BooleanGetMethodName",
	)
}

func TestNamingRangeLoop(t *testing.T) {
	src := `
func loop() {
	for i := range []int{1, 2} {
		_ = i
	}
}
`
	hits := analyze(t, src, "naming")
	mustNotHave(t, hits, "ShortVariable")
}

func TestConstructorWithNameAsEnclosingClassErrorIdiom(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want bool
	}{
		{
			name: "Error.Error() string pointer receiver",
			src: `
type Error struct{ Msg string }
func (e *Error) Error() string { return e.Msg }
`,
			want: false,
		},
		{
			name: "Error.Error() string value receiver",
			src: `
type Error struct{ Msg string }
func (e Error) Error() string { return e.Msg }
`,
			want: false,
		},
		{
			name: "same-name method on type not named Error",
			src: `
type Widget struct{}
func (w *Widget) Widget() string { return "" }
`,
			want: true,
		},
		{
			name: "String.String() is not exempted",
			src: `
type String struct{}
func (s *String) String() string { return "" }
`,
			want: true,
		},
		{
			name: "Error.Error() with extra result",
			src: `
type Error struct{ Msg string }
func (e *Error) Error() (string, error) { return e.Msg, nil }
`,
			want: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := analyze(t, tt.src, "naming")
			if tt.want {
				mustHave(t, hits, "ConstructorWithNameAsEnclosingClass")
			} else {
				mustNotHave(t, hits, "ConstructorWithNameAsEnclosingClass")
			}
		})
	}
}

func TestUnusedCode(t *testing.T) {
	src := `
type widget struct {
	used   int
	unused int
}

func (w *widget) read() int { return w.used }

func (w *widget) dead() int { return 1 }

func compute(a int, spare int) int {
	writeOnly := 0
	writeOnly = 5
	return a
}
`
	hits := analyze(t, src, "unusedcode")
	mustHave(t, hits,
		"UnusedPrivateField",
		"UnusedPrivateMethod",
		"UnusedFormalParameter",
		"UnusedLocalVariable",
	)
	// `used` field is referenced, so it must not be flagged.
	for _, h := range hits {
		if h.rule == "UnusedPrivateField" && h.line == 3 {
			t.Errorf("used field wrongly flagged: %v", hits)
		}
	}
}

func TestUnusedVariableRulesPreserveBindingAndDeclarationForms(t *testing.T) {
	src := `
func inspect(unusedParam, capturedParam int, values []int) {
	read, writeOnly := 1, 2
	_ = read
	writeOnly = 3
	for usedKey, unusedValue := range values {
		_ = usedKey
	}
	captured := 1
	closure := func() {
		unusedParam := 1
		_ = unusedParam
		_ = capturedParam
		_ = captured
	}
	_ = closure
}
`
	hits := analyze(t, src, "unusedcode")
	mustHave(t, hits, "UnusedFormalParameter", "UnusedLocalVariable")
	want := []hit{
		{rule: "UnusedFormalParameter", line: 2},
		{rule: "UnusedLocalVariable", line: 3},
		{rule: "UnusedLocalVariable", line: 6},
	}
	if !slices.Equal(hits, want) {
		t.Fatalf("unused-variable hits = %v, want %v", hits, want)
	}
}

func TestUnusedMemberRulesPreserveFileWideSelectionForms(t *testing.T) {
	src := `
const mapKey = "key"

type widget struct {
	selected int
	literal  int
	mapKey   int
	unused   int
}

func (w *widget) selectedMethod() {}
func (w *widget) unusedMethod()   {}

func inspect(w widget) {
	_ = w.selected
	w.selectedMethod()
	_ = widget{literal: 1}
	_ = map[string]int{mapKey: 1}
}
`
	hits := analyze(t, src, "unusedcode")
	mustHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	want := []hit{
		{rule: "UnusedPrivateField", line: 7},
		{rule: "UnusedPrivateField", line: 8},
		{rule: "UnusedPrivateMethod", line: 12},
	}
	if !slices.Equal(hits, want) {
		t.Fatalf("unused-member hits = %v, want %v", hits, want)
	}
}

func TestUnusedPrivateFieldTracksUnkeyedStructLiterals(t *testing.T) {
	tests := []struct {
		name      string
		source    string
		wantCount int
	}{
		{
			name: "map key",
			source: `
type key struct {
	typ string
	ptr any
}

func seen(seen map[key]bool, typ string, ptr any) bool {
	k := key{typ, ptr}
	if seen[k] {
		return true
	}
	seen[k] = true
	return false
}
`,
			wantCount: 0,
		},
		{
			name: "struct equality",
			source: `
type pair struct {
	left  int
	right int
}

func equal(a, b pair) bool {
	return a == b
}

var _ = equal(pair{1, 2}, pair{3, 4})
`,
			wantCount: 0,
		},
		{
			name: "fewer elements",
			source: `
type short struct {
	first  int
	second int
	third  int
}

var _ = short{1}
`,
			wantCount: 0,
		},
		{
			name: "generic struct",
			source: `
type pair[T any] struct {
	first  T
	second T
}

var _ = pair[int]{1, 2}
`,
			wantCount: 0,
		},
		{
			name: "non struct literals",
			source: `
type holder struct {
	private int
}

var _ = []int{1}
var _ = [1]int{1}
var _ = map[int]int{1: 2}
`,
			wantCount: 1,
		},
		{
			name: "external struct literal",
			source: `
import "image"

type Point struct {
	private int
}

var _ = image.Point{1, 2}
`,
			wantCount: 1,
		},
		{
			name: "genuinely unused field",
			source: `
type state struct {
	used   int
	unused int
}

var _ = state{used: 1}
`,
			wantCount: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := analyze(t, tt.source, "unusedcode")
			var gotCount int
			for _, hit := range hits {
				if hit.rule == "UnusedPrivateField" {
					gotCount++
				}
			}
			if gotCount != tt.wantCount {
				t.Fatalf("UnusedPrivateField count = %d, want %d; hits = %v", gotCount, tt.wantCount, hits)
			}
		})
	}
}

func TestUnusedRangeLoopVariable(t *testing.T) {
	src := `
func loop() {
	for i, v := range []int{1, 2} {
	}
}
`
	hits := analyze(t, src, "unusedcode")
	mustHave(t, hits, "UnusedLocalVariable")
}

func TestUnusedLocalVariableAllowUnusedForeachVariables(t *testing.T) {
	src := `package p

func f(items []int) {
	for i := range items {
	}
}
`
	f, err := model.ParseSource("repro.go", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	rulesetPath := filepath.Join(t.TempDir(), "rules.xml")
	rulesetXML := `<?xml version="1.0"?>
<ruleset name="test">
  <rule ref="unusedcode/UnusedLocalVariable">
    <properties>
      <property name="allow-unused-foreach-variables" value="true"/>
    </properties>
  </rule>
</ruleset>`
	if err := os.WriteFile(rulesetPath, []byte(rulesetXML), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	sets, err := (&ruleset.Loader{}).Load(rulesetPath)
	if err != nil {
		t.Fatalf("load ruleset: %v", err)
	}
	if violations := rule.Analyze(f, sets); len(violations) != 0 {
		t.Fatalf("allow-unused-foreach-variables should suppress unused range variables, got %d", len(violations))
	}
}

func TestUnusedLocalVariableNamedResultRedeclaration(t *testing.T) {
	src := `
func pair() (int, error) { return 1, nil }

func f() (n int) {
	n, err := pair()
	if err != nil {
		return 0
	}
	return
}
`
	hits := analyze(t, src, "unusedcode")
	mustNotHave(t, hits, "UnusedLocalVariable")
}

func TestUnusedLocalVariableReportsFreshLocal(t *testing.T) {
	src := `
func f() {
	unused := 1
}
`
	hits := analyze(t, src, "unusedcode")
	mustHave(t, hits, "UnusedLocalVariable")
	want := []hit{{rule: "UnusedLocalVariable", line: 3}}
	if !slices.Equal(hits, want) {
		t.Fatalf("unused-local hits = %v, want %v", hits, want)
	}
}

func TestUnusedLocalVariableMixedRedeclarationLine(t *testing.T) {
	src := `
func f() (n int) {
	n, unused := 1, 2
	return
}
`
	hits := analyze(t, src, "unusedcode")
	mustHave(t, hits, "UnusedLocalVariable")
	want := []hit{{rule: "UnusedLocalVariable", line: 3}}
	if !slices.Equal(hits, want) {
		t.Fatalf("unused-local hits = %v, want %v", hits, want)
	}
}

func TestUnusedLocalVariablePureRedeclaration(t *testing.T) {
	src := `
func f() {
	n := 0
	n, err := 1, error(nil)
	_ = err
	_ = n
}
`
	hits := analyze(t, src, "unusedcode")
	mustNotHave(t, hits, "UnusedLocalVariable")
}

func TestUnusedLocalVariableStdlibRedeclarationShape(t *testing.T) {
	src := `
func token() (r rune) {
	r, width := rune('a'), 1
	_ = width
	return
}
`
	hits := analyze(t, src, "unusedcode")
	mustNotHave(t, hits, "UnusedLocalVariable")
}

func TestBooleanGetMethodNameSkipsParameterizedByDefault(t *testing.T) {
	hits := analyze(t, `
func getReady(force bool) bool { return force }
`, "naming")
	mustNotHave(t, hits, "BooleanGetMethodName")
}

func TestBooleanGetMethodNameFlagsParameterizedWhenEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rs.xml")
	xml := `<ruleset name="t">
  <rule ref="naming/BooleanGetMethodName">
    <properties><property name="checkParameterizedMethods" value="true"/></properties>
  </rule>
</ruleset>`
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	hits := analyze(t, `
func getReady(force bool) bool { return force }
`, path)
	mustHave(t, hits, "BooleanGetMethodName")
}

func TestUnusedFormalParameterSkipsInterfaceMethods(t *testing.T) {
	hits := analyze(t, `
type I interface {
	Do(value int)
}
`, "unusedcode")
	mustNotHave(t, hits, "UnusedFormalParameter")
}

func TestShortVariableIgnoresBlank(t *testing.T) {
	hits := analyze(t, `
func consume(_ int) {}
`, "naming")
	mustNotHave(t, hits, "ShortVariable")
}

// Name lengths count characters, not UTF-8 bytes (#256).
func TestNamingLengthCountsCharactersNotBytes(t *testing.T) {
	hits := analyze(t, `
func Rechnen(überÄnderungsgrößen int) int {
	名前 := 2
	return 名前 + überÄnderungsgrößen
}
`, "naming")
	mustNotHave(t, hits, "LongVariable")
	mustHaveCount(t, hits, "ShortVariable", 1)

	hits = analyze(t, "type 型型 struct{}\n", "naming")
	mustHave(t, hits, "ShortClassName")

	hits = analyze(t, "type T"+strings.Repeat("Ä", 39)+" struct{}\n", "naming")
	mustNotHave(t, hits, "LongClassName")

	hits = analyze(t, "type Thing struct{}\n\nfunc (Thing) 名前() {}\n", "naming")
	mustHave(t, hits, "ShortMethodName")
}

func TestEmptyCatchBlockIgnoresEqualityNilCheck(t *testing.T) {
	hits := analyze(t, `
func f(pointer *int) {
	if pointer == nil {}
}
`, "design")
	mustNotHave(t, hits, "EmptyCatchBlock")
}

func TestDuplicatedArrayKeyReportsPackageLevel(t *testing.T) {
	hits := analyze(t, `
var values = map[string]int{
	"x": 1,
	"x": 2,
}
`, "cleancode")
	mustHave(t, hits, "DuplicatedArrayKey")
}

func TestDuplicatedArrayKeyReportsTypeConversionKeys(t *testing.T) {
	hits := analyze(t, `
import "time"

type StatusCode int

var durations = map[time.Duration]string{
	time.Duration(1): "one",
	time.Duration(1): "duplicate one",
}

var codes = map[StatusCode]string{
	StatusCode(200): "ok",
	StatusCode(200): "duplicate ok",
}
`, "cleancode")
	mustHaveCount(t, hits, "DuplicatedArrayKey", 2)
}

func TestDuplicatedArrayKeyUsesConstantValue(t *testing.T) {
	hits := analyze(t, `
func f() {
	_ = map[int]int{1: 1, 01: 2}
}
`, "cleancode")
	mustHave(t, hits, "DuplicatedArrayKey")
}

func TestGlobalVariableFlagsDelete(t *testing.T) {
	hits := analyze(t, `
var cache = map[string]int{"x": 1}
func reset() { delete(cache, "x") }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsClear(t *testing.T) {
	hits := analyze(t, `
var cache = map[string]int{"x": 1}
func reset() { clear(cache) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsCopy(t *testing.T) {
	hits := analyze(t, `
var buf = make([]byte, 4)
func fill(src []byte) { copy(buf, src) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsCopyIntoArraySlice(t *testing.T) {
	hits := analyze(t, `
var arr [4]byte
func fill(src []byte) { copy(arr[:], src) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsInPlaceSortOfSubslice(t *testing.T) {
	hits := analyze(t, `
import "sort"
var list = []int{3, 2, 1}
func order() { sort.Ints(list[1:]) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsChannelSend(t *testing.T) {
	hits := analyze(t, `
var work = make(chan int, 10)
func produce() { work <- 1 }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsChannelClose(t *testing.T) {
	hits := analyze(t, `
var done = make(chan struct{})
func finish() { close(done) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsInPlaceSort(t *testing.T) {
	hits := analyze(t, `
import s "sort"
var list = []int{2, 1}
func order() { s.Ints(list) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableFlagsInPlaceSliceDelete(t *testing.T) {
	hits := analyze(t, `
import "slices"
var list = []int{1, 2, 3, 4}
func drop() { _ = slices.Delete(list, 1, 2) }
`, "design")
	mustHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableIgnoresSortOfCopy(t *testing.T) {
	hits := analyze(t, `
import "slices"
var list = []int{2, 1}
func sorted() []int { return slices.Sorted(slices.Values(list)) }
`, "design")
	mustNotHave(t, hits, "GlobalVariable")
}

func TestGlobalVariableIgnoresReadOnlyCall(t *testing.T) {
	hits := analyze(t, `
var cache = map[string]int{"x": 1}
func peek() { println(len(cache)) }
`, "design")
	mustNotHave(t, hits, "GlobalVariable")
}

func TestUnusedFormalParameterRespectsClosureShadowing(t *testing.T) {
	src := `
func outer(x int) {
	func() {
		x := 1
		_ = x
	}()
}
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "UnusedFormalParameter")
}

func TestDesign(t *testing.T) {
	src := `
import "os"

func process(items []int) {
	for i := 0; i < len(items); i++ {
		println("debug", i)
	}
	os.Exit(1)
loop:
	goto loop
}
`
	hits := analyze(t, src, "design")
	mustHave(t, hits,
		"GotoStatement",
		"CountInLoopExpression",
		"DevelopmentCodeFragment",
		"ExitExpression",
	)
}

func TestDevelopmentCodeFragmentMatchesAliasedImports(t *testing.T) {
	rulesetPath := filepath.Join(t.TempDir(), "development.xml")
	rulesetXML := []byte(`<ruleset name="development">
  <rule ref="design/DevelopmentCodeFragment">
    <properties><property name="unwanted-functions" value="fmt.Println"/></properties>
  </rule>
</ruleset>
`)
	if err := os.WriteFile(rulesetPath, rulesetXML, 0o600); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	hits := analyze(t, `
import (
	"fmt"
	myfmt "fmt"
)

func A() { fmt.Println("x") }
func B() { myfmt.Println("y") }
`, rulesetPath)
	mustHave(t, hits, "DevelopmentCodeFragment")
	want := []hit{
		{rule: "DevelopmentCodeFragment", line: 7},
		{rule: "DevelopmentCodeFragment", line: 8},
	}
	if !slices.Equal(hits, want) {
		t.Fatalf("development-code hits = %v, want %v", hits, want)
	}
}

func TestCouplingBetweenObjectsIgnoresBuiltinMapType(t *testing.T) {
	rulesetPath := filepath.Join(t.TempDir(), "coupling.xml")
	rulesetXML := []byte(`<ruleset name="coupling">
  <rule ref="design/CouplingBetweenObjects">
    <properties><property name="maximum" value="1"/></properties>
  </rule>
</ruleset>
`)
	if err := os.WriteFile(rulesetPath, rulesetXML, 0o600); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	hits := analyze(t, `
type Box struct {
	values map[string]int
}
`, rulesetPath)
	mustNotHave(t, hits, "CouplingBetweenObjects")
}

func TestCouplingBetweenObjectsGenericTypes(t *testing.T) {
	rulesetPath := filepath.Join(t.TempDir(), "coupling.xml")
	rulesetXML := []byte(`<ruleset name="coupling">
  <rule ref="design/CouplingBetweenObjects">
    <properties><property name="maximum" value="3"/></properties>
  </rule>
</ruleset>
`)
	if err := os.WriteFile(rulesetPath, rulesetXML, 0o600); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	// Coupling is 2 (List and Entry). Builtin type arguments (int, string) are ignored.
	// Threshold is 3, so CouplingBetweenObjects must not fire.
	hits := analyze(t, `
type Entry struct{}
type List[T any] struct{}
type Cache struct {
	items List[pkg.Entry]
	ints  List[int]
	strs  List[string]
}
`, rulesetPath)
	mustNotHave(t, hits, "CouplingBetweenObjects")

	// When threshold is 2, CouplingBetweenObjects must fire.
	rulesetXML2 := []byte(`<ruleset name="coupling">
  <rule ref="design/CouplingBetweenObjects">
    <properties><property name="maximum" value="2"/></properties>
  </rule>
</ruleset>
`)
	if err := os.WriteFile(rulesetPath, rulesetXML2, 0o600); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}
	hits = analyze(t, `
type Entry struct{}
type List[T any] struct{}
type Cache struct {
	items List[pkg.Entry]
	ints  List[int]
	strs  List[string]
}
`, rulesetPath)
	mustHave(t, hits, "CouplingBetweenObjects")
}

// globalVarFixture exercises every classification the GlobalVariable rule must
// make. The mutated vars are written in different ways (reassign, ++, element
// write, address-of); the const-like vars are only ever read; constants, the
// blank identifier, locals, params and shadowing must never be flagged.
const globalVarFixture = `
var counter = 0
var registry = map[string]int{}
var current *node
var sink int

var ErrThing = mkErr()
var table = []int{1, 2, 3}

const MaxRetries = 3

const (
	alpha = 1
	beta  = 2
)

var _ = setup()

func work(n int) int {
	counter++
	registry["k"] = n
	current = nil
	p := &sink
	local := table[0]
	_ = p
	return local + counter
}

type node struct{}

func mkErr() error { return nil }
func setup() int   { return 0 }
`

// flaggedGlobals runs the GlobalVariable rule over the fixture with the given
// ruleset and returns the set of variable names it reports.
func flaggedGlobals(t *testing.T, rulesetID string) map[string]bool {
	t.Helper()
	f, err := model.ParseSource("fixture.go", []byte("package fixture\n"+globalVarFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	sets, err := (&ruleset.Loader{}).Load(rulesetID)
	if err != nil {
		t.Fatalf("load %q: %v", rulesetID, err)
	}
	got := map[string]bool{}
	for _, v := range rule.Analyze(f, sets) {
		if v.Rule.Name() == "GlobalVariable" {
			got[v.Args[0].(string)] = true
		}
	}
	return got
}

// neverFlagged are declarations that must not be reported under any setting:
// constants, the blank identifier, locals, and a parameter.
var neverFlagged = []string{"MaxRetries", "alpha", "beta", "_", "local", "p", "n"}

// TestGlobalVariableDefaultFlagsOnlyMutated verifies the default behavior:
// only package-level variables that are actually mutated are reported, so
// effectively-constant globals (sentinel errors, lookup tables) stay quiet.
func TestGlobalVariableDefaultFlagsOnlyMutated(t *testing.T) {
	got := flaggedGlobals(t, "design")

	// Mutated in various ways: reassigned, ++, element write, address taken.
	wantMutated := []string{"counter", "registry", "current", "sink"}
	for _, w := range wantMutated {
		if !got[w] {
			t.Errorf("expected mutated global %q to be flagged; got %v", w, got)
		}
	}
	// Read-only globals must stay silent by default.
	for _, immutable := range []string{"ErrThing", "table"} {
		if got[immutable] {
			t.Errorf("read-only global %q should not be flagged by default; got %v", immutable, got)
		}
	}
	for _, bad := range neverFlagged {
		if got[bad] {
			t.Errorf("non-global %q wrongly flagged; got %v", bad, got)
		}
	}
	if len(got) != len(wantMutated) {
		t.Errorf("flagged %d globals, want %d: %v", len(got), len(wantMutated), got)
	}
}

// TestGlobalVariableReportImmutable verifies that report-immutable=true also
// surfaces read-only package-level variables, while still never flagging
// constants, the blank identifier, or locals.
func TestGlobalVariableReportImmutable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ruleset.xml")
	xml := `<?xml version="1.0"?>
<ruleset name="t">
  <rule ref="design/GlobalVariable">
    <properties><property name="report-immutable" value="true"/></properties>
  </rule>
</ruleset>`
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	got := flaggedGlobals(t, path)

	wantAll := []string{"counter", "registry", "current", "sink", "ErrThing", "table"}
	for _, w := range wantAll {
		if !got[w] {
			t.Errorf("with report-immutable, expected %q to be flagged; got %v", w, got)
		}
	}
	for _, bad := range neverFlagged {
		if got[bad] {
			t.Errorf("non-global %q wrongly flagged; got %v", bad, got)
		}
	}
	if len(got) != len(wantAll) {
		t.Errorf("flagged %d globals, want %d: %v", len(got), len(wantAll), got)
	}
}

// lcomViolations runs the given ruleset over a fixture and returns the
// LackOfCohesionOfMethods violations, keyed by class name with the reported
// LCOM4 value, so tests assert on behavior (which classes fire, with what
// value) rather than line numbers.
func lcomViolations(t *testing.T, src, rulesetID string) map[string]int {
	t.Helper()
	f, err := model.ParseSource("fixture.go", []byte("package fixture\n"+src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	sets, err := (&ruleset.Loader{}).Load(rulesetID)
	if err != nil {
		t.Fatalf("load %q: %v", rulesetID, err)
	}
	got := map[string]int{}
	for _, v := range rule.Analyze(f, sets) {
		if v.Rule.Name() == "LackOfCohesionOfMethods" {
			got[v.Args[0].(string)] = v.Args[1].(int)
		}
	}
	return got
}

// lcomDisjointFixture is the canonical LCOM4 violation: two clusters of
// methods that each work on their own field and never touch the other's.
const lcomDisjointFixture = `
type server struct {
	conns map[string]int
	stats map[string]int
}

func (s *server) accept(addr string) { s.conns[addr] = 1 }

func (s *server) closeAll() int {
	total := 0
	for range s.conns {
		total++
	}
	return total
}

func (s *server) record(k string) { s.stats[k]++ }

func (s *server) snapshot() int {
	n := 0
	for _, v := range s.stats {
		n += v
	}
	return n
}
`

func TestLackOfCohesionFlagsDisjointMethodGroups(t *testing.T) {
	got := lcomViolations(t, lcomDisjointFixture, "design")
	if got["server"] != 2 {
		t.Errorf("expected server to be flagged with LCOM4 = 2; got %v", got)
	}
	// The rule is part of the default go ruleset too.
	hits := analyze(t, lcomDisjointFixture, "go")
	mustHave(t, hits, "LackOfCohesionOfMethods")
}

// TestLackOfCohesionCohesiveClass verifies the no-fire cases: a class whose
// disjoint field groups are bridged by a method using both, a class bridged by
// an intra-class call, and a class with a single communicating method.
func TestLackOfCohesionCohesiveClass(t *testing.T) {
	src := lcomDisjointFixture + `
func (s *server) report() int { return len(s.conns) + s.snapshot() }

type queue struct {
	items []int
	limit int
}

func (q *queue) push(v int) {
	q.items = append(q.items, v)
}

func (q *queue) full() bool { return len(q.items) >= q.limit }

func (q *queue) setLimit(l int) { q.limit = l + 0 }

type single struct{ x int }

func (s *single) double() int { return s.x * 2 }
`
	hits := analyze(t, src, "design")
	mustNotHave(t, hits, "LackOfCohesionOfMethods")
}

// TestLackOfCohesionIgnoresDataCarriers verifies that trivial getters/setters
// and stateless helpers are not counted: a plain data carrier must not score
// LCOM4 = number of fields.
func TestLackOfCohesionIgnoresDataCarriers(t *testing.T) {
	src := `
type config struct {
	host string
	port int
	tls  bool
}

func (c *config) Host() string     { return c.host }
func (c *config) SetHost(h string) { c.host = h }
func (c *config) Port() int        { return c.port }
func (c *config) SetPort(p int)    { c.port = p }
func (c *config) TLS() bool        { return c.tls }
func (c *config) fresh() *config   { return &config{} }
`
	hits := analyze(t, src, "design")
	mustNotHave(t, hits, "LackOfCohesionOfMethods")
}

// TestLackOfCohesionAccessorCallCountsAsFieldUse: a method reaching a field
// only through that field's getter still joins the field's group, so the
// class below is one connected component, not two.
func TestLackOfCohesionAccessorCallCountsAsFieldUse(t *testing.T) {
	src := `
type meter struct {
	count int
	limit int
}

func (m *meter) Count() int { return m.count }

func (m *meter) bump(n int) { m.count += n }

func (m *meter) over() bool { return m.Count() > m.limit }

func (m *meter) widen(l int) { m.limit = l * 2 }
`
	hits := analyze(t, src, "design")
	mustNotHave(t, hits, "LackOfCohesionOfMethods")
}

// TestLackOfCohesionMaximumProperty verifies the threshold is configurable:
// with maximum=2 the two-group fixture is acceptable.
func TestLackOfCohesionMaximumProperty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ruleset.xml")
	xml := `<?xml version="1.0"?>
<ruleset name="t">
  <rule ref="design/LackOfCohesionOfMethods">
    <properties><property name="maximum" value="2"/></properties>
  </rule>
</ruleset>`
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}
	got := lcomViolations(t, lcomDisjointFixture, path)
	if len(got) != 0 {
		t.Errorf("with maximum=2, expected no violations; got %v", got)
	}
}

func TestLackOfCohesionPromotedMembers(t *testing.T) {
	const promotedFieldSrc = `
type E struct{ inner int }

type D struct {
	E
	a int
}

func (d D) Alpha() int {
	x := d.a
	return x + 1
}

func (d D) Prom() int {
	z := d.inner
	return z * 2
}
`
	dir := t.TempDir()
	path := filepath.Join(dir, "ruleset.xml")
	xml := `<?xml version="1.0"?>
<ruleset name="t">
  <rule ref="design/LackOfCohesionOfMethods">
    <properties><property name="maximum" value="0"/></properties>
  </rule>
</ruleset>`
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}
	got := lcomViolations(t, promotedFieldSrc, path)
	if got["D"] != 2 {
		t.Errorf("promoted field: expected D to have LCOM4 = 2; got %d (all: %v)", got["D"], got)
	}

	const promotedMethodSrc = `
type E struct{}
func (e E) Helper() int { return 1 }

type D struct {
	E
	a, c int
}

func (d D) Alpha() int { x := d.a; return x + 1 }
func (d D) Beta() int  { h := d.Helper(); return h }
func (d D) Gamma() int { y := d.c; return y * 2 }
`
	got2 := lcomViolations(t, promotedMethodSrc, "design")
	if got2["D"] != 3 {
		t.Errorf("promoted method: expected D to have LCOM4 = 3; got %d (all: %v)", got2["D"], got2)
	}

	const promotedAccessorSrc = `
type E struct{ inner int }

type D struct {
	E
	a int
}

func (d D) Inner() int { return d.inner }
func (d D) Alpha() int { return d.a }
`
	got3 := lcomViolations(t, promotedAccessorSrc, path)
	if got3["D"] != 1 {
		t.Errorf("promoted accessor: expected D to have LCOM4 = 1; got %d (all: %v)", got3["D"], got3)
	}

	const sharedPromotedSrc = `
type E struct{ inner int }
func (e E) Helper() int { return 1 }

type D struct {
	E
}

func (d D) M1() int { return d.inner }
func (d D) M2() int { return d.inner + 1 }
func (d D) C1() int { return d.Helper() }
func (d D) C2() int { return d.Helper() * 2 }
`
	got4 := lcomViolations(t, sharedPromotedSrc, path)
	if got4["D"] != 2 {
		t.Errorf("shared promoted members: expected D to have LCOM4 = 2; got %d (all: %v)", got4["D"], got4)
	}
}

func TestLackOfCohesionPromotedMembersCrossFile(t *testing.T) {
	const file1Src = `package sample
type Embedded struct {
	field int
}
func (e Embedded) Helper() int { return e.field }
`
	const file2Src = `package sample
type Host struct {
	Embedded
	other int
}
func (h Host) A() int { return h.other + 1 }
func (h Host) B() int { return h.Helper() }
func (h Host) C() int { return h.field * 2 }
`
	f1, err := model.ParseSource("a.go", []byte(file1Src))
	if err != nil {
		t.Fatalf("parse a.go: %v", err)
	}
	f2, err := model.ParseSource("b.go", []byte(file2Src))
	if err != nil {
		t.Fatalf("parse b.go: %v", err)
	}
	pkgClasses := append([]*model.Class{}, f1.Classes...)
	pkgClasses = append(pkgClasses, f2.Classes...)
	f1.PackageClasses = pkgClasses
	f2.PackageClasses = pkgClasses

	sets, err := (&ruleset.Loader{}).Load("design")
	if err != nil {
		t.Fatalf("load design ruleset: %v", err)
	}
	var gotHostLCOM4 int
	for _, v := range rule.Analyze(f2, sets) {
		if v.Rule.Name() == "LackOfCohesionOfMethods" && v.Args[0].(string) == "Host" {
			gotHostLCOM4 = v.Args[1].(int)
		}
	}
	// A uses {other}, B calls {Helper}, C uses {field}. All 3 disjoint -> LCOM4 = 3.
	if gotHostLCOM4 != 3 {
		t.Errorf("cross-file: expected Host to have LCOM4 = 3; got %d", gotHostLCOM4)
	}
}

func TestCleanCode(t *testing.T) {
	src := `
func process(enable bool) {
	x := 0
	if x = compute(); x > 0 {
		doThing()
	} else {
		doOther()
	}
	m := map[string]int{"a": 1, "a": 2}
	_ = m
}

func compute() int { return 1 }
func doThing()     {}
func doOther()     {}
`
	hits := analyze(t, src, "cleancode")
	mustHave(t, hits,
		"BooleanArgumentFlag",
		"IfStatementAssignment",
		"ElseExpression",
		"DuplicatedArrayKey",
	)
}

func TestBooleanArgumentFlagIgnorePattern(t *testing.T) {
	src := `
type S struct{}

func (s *S) SetEnabled(flag bool) {}
`
	hits := analyzeControversialRule(t, src, "cleancode/BooleanArgumentFlag", `<property name="ignorepattern" value="^Set.*"/>`)
	mustNotHave(t, hits, "BooleanArgumentFlag")
}

func TestControversial(t *testing.T) {
	src := `
type bad_name struct {
	first_field int
}

func snake_method(under_score int) {}
`
	hits := analyze(t, src, "controversial")
	mustHave(t, hits,
		"CamelCaseClassName",
		"CamelCasePropertyName",
		"CamelCaseMethodName",
		"CamelCaseParameterName",
	)
}

func TestControversialAllowUnderscore(t *testing.T) {
	src := `package fixture

type T struct{}

func (t *T) _privateMethod() {}
`
	f, err := model.ParseSource("fixture.go", []byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	rulesetPath := filepath.Join(t.TempDir(), "rules.xml")
	rulesetXML := `<?xml version="1.0"?>
<ruleset name="test">
  <rule ref="controversial/CamelCaseMethodName">
    <properties>
      <property name="allow-underscore" value="true"/>
    </properties>
  </rule>
</ruleset>`
	if err := os.WriteFile(rulesetPath, []byte(rulesetXML), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	sets, err := (&ruleset.Loader{}).Load(rulesetPath)
	if err != nil {
		t.Fatalf("load ruleset: %v", err)
	}
	if len(sets) != 1 || len(sets[0].Rules) != 1 {
		t.Fatalf("expected one configured rule, got %d sets", len(sets))
	}
	if _, ok := sets[0].Rules[0].(rule.Configurable); !ok {
		t.Fatal("CamelCaseMethodName should implement rule.Configurable")
	}
	if violations := rule.Analyze(f, sets); len(violations) != 0 {
		t.Fatalf("allow-underscore should suppress the method violation, got %d", len(violations))
	}
}

func analyzeControversialRule(t *testing.T, src, ref, properties string) []hit {
	t.Helper()
	f, err := model.ParseSource("fixture.go", []byte("package fixture\n"+src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	rulesetPath := filepath.Join(t.TempDir(), "rules.xml")
	rulesetXML := fmt.Sprintf(`<?xml version="1.0"?>
<ruleset name="test">
  <rule ref="%s">
    <properties>%s</properties>
  </rule>
</ruleset>`, ref, properties)
	if err := os.WriteFile(rulesetPath, []byte(rulesetXML), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}

	sets, err := (&ruleset.Loader{}).Load(rulesetPath)
	if err != nil {
		t.Fatalf("load ruleset: %v", err)
	}
	var hits []hit
	for _, v := range rule.Analyze(f, sets) {
		hits = append(hits, hit{v.Rule.Name(), v.BeginLine - 1})
	}
	return hits
}

func TestControversialAllowUnderscoreOnAllRules(t *testing.T) {
	tests := []struct {
		name string
		ref  string
		src  string
	}{
		{
			name: "method",
			ref:  "controversial/CamelCaseMethodName",
			src:  "type T struct{}\n\nfunc (t *T) _privateMethod() {}",
		},
		{
			name: "property",
			ref:  "controversial/CamelCasePropertyName",
			src:  "type T struct { _privateField int }",
		},
		{
			name: "parameter",
			ref:  "controversial/CamelCaseParameterName",
			src:  "func process(_parameterName int) {}",
		},
		{
			name: "variable",
			ref:  "controversial/CamelCaseVariableName",
			src:  "func process() { _localName := 1; _ = _localName }",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := analyzeControversialRule(t, tt.src, tt.ref, `<property name="allow-underscore" value="true"/>`)
			if has(hits, strings.TrimPrefix(tt.ref, "controversial/")) {
				t.Fatalf("allow-underscore should suppress the %s violation, got %v", tt.name, hits)
			}
		})
	}
}

func TestControversialUnderscoreOptionsKeepOtherNamesInvalid(t *testing.T) {
	tests := []struct {
		name string
		ref  string
		src  string
	}{
		{
			name: "internal underscore",
			ref:  "controversial/CamelCaseMethodName",
			src:  "func private_method() {}",
		},
		{
			name: "multiple leading underscores",
			ref:  "controversial/CamelCaseVariableName",
			src:  "func process() { __localName := 1; _ = __localName }",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := analyzeControversialRule(t, tt.src, tt.ref, `<property name="allow-underscore" value="true"/>`)
			if !has(hits, strings.TrimPrefix(tt.ref, "controversial/")) {
				t.Fatalf("allow-underscore should not suppress %s, got %v", tt.name, hits)
			}
		})
	}
}

func TestControversialAllowUnderscoreTest(t *testing.T) {
	tests := []struct {
		name          string
		ref           string
		src           string
		wantViolation bool
	}{
		{
			name: "method",
			ref:  "controversial/CamelCaseMethodName",
			src:  "type T struct{}\n\nfunc (t *T) Test_Feature() {}",
		},
		{
			name: "property",
			ref:  "controversial/CamelCasePropertyName",
			src:  "type T struct { Test_Feature int }",
		},
		{
			name:          "ordinary method remains invalid",
			ref:           "controversial/CamelCaseMethodName",
			src:           "func private_method() {}",
			wantViolation: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits := analyzeControversialRule(t, tt.src, tt.ref, `<property name="allow-underscore-test" value="true"/>`)
			gotViolation := has(hits, strings.TrimPrefix(tt.ref, "controversial/"))
			if gotViolation != tt.wantViolation {
				t.Fatalf("allow-underscore-test violation = %t, want %t; hits = %v", gotViolation, tt.wantViolation, hits)
			}
		})
	}
}

func TestCleanCodeNoFalsePositives(t *testing.T) {
	// Idiomatic Go that should be clean under cleancode.
	src := `
func ok(items []int) int {
	total := 0
	for _, v := range items {
		total += v
	}
	if total > 0 {
		return total
	}
	return 0
}
`
	hits := analyze(t, src, "cleancode")
	mustNotHave(t, hits,
		"BooleanArgumentFlag",
		"IfStatementAssignment",
		"ElseExpression",
		"DuplicatedArrayKey",
	)
}

func TestLongMethodIgnoreWhitespaceOverride(t *testing.T) {
	src := `
func spaced() {
	// explanation

	value := 1
	_ = value
}
`
	for _, tc := range []struct {
		ignoreWhitespace bool
		wantViolation    bool
	}{
		{ignoreWhitespace: false, wantViolation: true},
		{ignoreWhitespace: true, wantViolation: false},
	} {
		t.Run(fmt.Sprintf("ignore-whitespace=%t", tc.ignoreWhitespace), func(t *testing.T) {
			hits := analyze(t, src, codesizeRuleset(t, "LongMethod", 6, tc.ignoreWhitespace))
			if got := has(hits, "LongMethod"); got != tc.wantViolation {
				t.Fatalf("LongMethod violation = %t, want %t; hits = %v", got, tc.wantViolation, hits)
			}
		})
	}
}

// Regression for quality-gates/messgo#92: a comment marker inside a raw string
// must not put the effective-LOC scan into block-comment mode. The marker and
// control sources differ only in the string's contents, so both must exceed
// the same effective-LOC threshold.
func TestLongMethodIgnoreWhitespaceCountsStringLiteralLines(t *testing.T) {
	src := `
func f() {
	_ = ` + "`/*\nraw content\n`" + `
	x := 1
	_ = x
}
`
	hits := analyze(t, src, codesizeRuleset(t, "LongMethod", 3, true))
	if got := has(hits, "LongMethod"); !got {
		t.Fatalf("LongMethod violation = false, want true; hits = %v", hits)
	}
}

func TestLongClassIgnoreWhitespaceOverride(t *testing.T) {
	src := `
type widget struct {
	// explanation

	value int
}

func (w widget) method() {
	// explanation

	_ = w.value
}
`
	for _, tc := range []struct {
		ignoreWhitespace bool
		wantViolation    bool
	}{
		{ignoreWhitespace: false, wantViolation: true},
		{ignoreWhitespace: true, wantViolation: false},
	} {
		t.Run(fmt.Sprintf("ignore-whitespace=%t", tc.ignoreWhitespace), func(t *testing.T) {
			hits := analyze(t, src, codesizeRuleset(t, "LongClass", 8, tc.ignoreWhitespace))
			if got := has(hits, "LongClass"); got != tc.wantViolation {
				t.Fatalf("LongClass violation = %t, want %t; hits = %v", got, tc.wantViolation, hits)
			}
		})
	}
}

func TestLengthRulesIgnoreCommentLinesWithCRLF(t *testing.T) {
	tests := []struct {
		name          string
		rule          string
		src           string
		wantViolation bool
	}{
		{
			name: "method with comment only",
			rule: "LongMethod",
			src:  "func f() {\n/* head\ntail */\n}\n",
		},
		{
			name:          "method with code after comment",
			rule:          "LongMethod",
			src:           "func f() {\n/* head\ntail */ println(1)\n}\n",
			wantViolation: true,
		},
		{
			name: "class with comment only",
			rule: "LongClass",
			src:  "type widget struct {\n/* head\ntail */\n}\n",
		},
		{
			name:          "class with field after comment",
			rule:          "LongClass",
			src:           "type widget struct {\n/* head\ntail */ field int\n}\n",
			wantViolation: true,
		},
		{
			name: "line comment with carriage return",
			rule: "LongMethod",
			src:  "func f() {\n// head\rcomment\n}\n",
		},
		{
			name: "block comment with carriage return inside apparent terminator",
			rule: "LongMethod",
			src:  "func f() {\n/* head *\r/ not closed\ntail */\n}\n",
		},
	}
	for _, tc := range tests {
		for _, ending := range []struct {
			name string
			text string
		}{{"LF", "\n"}, {"CRLF", "\r\n"}} {
			t.Run(tc.name+"/"+ending.name, func(t *testing.T) {
				src := strings.ReplaceAll(tc.src, "\n", ending.text)
				hits := analyze(t, src, codesizeRuleset(t, tc.rule, 3, true))
				if got := has(hits, tc.rule); got != tc.wantViolation {
					t.Fatalf("%s violation = %t, want %t; hits = %v", tc.rule, got, tc.wantViolation, hits)
				}
			})
		}
	}
}

func codesizeRuleset(t *testing.T, ruleName string, minimum int, ignoreWhitespace bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ruleset.xml")
	xml := fmt.Sprintf(`<ruleset name="test">
  <rule name="%s" class="PHPMD\Rule\Design\%s">
    <properties>
      <property name="minimum" value="%d"/>
      <property name="ignore-whitespace" value="%t"/>
    </properties>
  </rule>
</ruleset>
`, ruleName, ruleName, minimum, ignoreWhitespace)
	if err := os.WriteFile(path, []byte(xml), 0o644); err != nil {
		t.Fatalf("write ruleset: %v", err)
	}
	return path
}

func TestUncheckedTypeAssertionFiresOnAssignment(t *testing.T) {
	src := `
func assert(x any) {
	v := x.(int)
	println(v)
}
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "UncheckedTypeAssertion")
}

func TestNakedReturnIgnoresBareReturnInsideClosure(t *testing.T) {
	src := `
func complexFunc() (result int, err error) {
	x := 0
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	if x > 0 { x++ }
	helper := func() {
		return
	}
	helper()
	return x, nil
}
`
	hits := analyze(t, src, "codesize")
	mustNotHave(t, hits, "NakedReturn")
}

func TestNPathComplexityFiresWithFuncLiterals(t *testing.T) {
	// outer has NPath 6 (with closure NPath 3), threshold 5 -> fires.
	src := `
func outer(n int) int {
	s := 0
	if n > 0 {
		s = 1
	}
	f := func(x int) int {
		if x > 1 {
			if x > 2 {
				return 3
			}
			return 2
		}
		return 1
	}
	return s + f(n)
}
`
	ruleset := codesizeRuleset(t, "NpathComplexity", 5, false)
	hits := analyze(t, src, ruleset)
	mustHave(t, hits, "NpathComplexity")
}

func TestNPathComplexityFiresForClosureInIfInitializer(t *testing.T) {
	// Issue 120: the closure in the if initializer carries 2 paths and the
	// if itself 2, so f has NPath 4 -> fires at threshold 3.
	src := `
func f(cond bool) {
	if fn := func(a bool) {
		if a {
		}
	}; cond {
		_ = fn
	}
}
`
	ruleset := codesizeRuleset(t, "NpathComplexity", 3, false)
	hits := analyze(t, src, ruleset)
	mustHave(t, hits, "NpathComplexity")
}

func TestNPathComplexityDoesNotFireBelowThresholdWithFuncLiterals(t *testing.T) {
	// outer has NPath 6, threshold 7 -> does not fire.
	src := `
func outer(n int) int {
	s := 0
	if n > 0 {
		s = 1
	}
	f := func(x int) int {
		if x > 1 {
			if x > 2 {
				return 3
			}
			return 2
		}
		return 1
	}
	return s + f(n)
}
`
	ruleset := codesizeRuleset(t, "NpathComplexity", 7, false)
	hits := analyze(t, src, ruleset)
	mustNotHave(t, hits, "NpathComplexity")
}

func TestShortMethodNameIgnoresFreeFunctions(t *testing.T) {
	hits := analyze(t, `func Do() {}`, "naming")
	mustNotHave(t, hits, "ShortMethodName")
}

func TestShortMethodNameFiresOnParenthesizedReceiver(t *testing.T) {
	hits := analyze(t, "type Widget struct{}\nfunc (w (*Widget)) M() {}\n", "naming")
	mustHave(t, hits, "ShortMethodName")
}

func TestShortClassNameFiresOnParenthesizedTypeSpec(t *testing.T) {
	for _, src := range []string{
		"type S (struct {\n\tA int\n})\n",
		"type I (interface {\n\tM()\n})\n",
		"type S ((struct{}))\n",
	} {
		mustHave(t, analyze(t, src, "naming"), "ShortClassName")
	}
}

func TestUnusedPrivateFieldGenericMultiParam(t *testing.T) {
	src := `
type pair[A, B any] struct {
	First  A
	Second B
}

type Container struct {
	pair[int, string]
}

func (c *Container) Test() {
	println(c.pair.First)
}
`
	hits := analyze(t, src, "unusedcode")
	mustNotHave(t, hits, "UnusedPrivateField")
}

func TestStructEmbeddingDepthGenericMultiParam(t *testing.T) {
	src := `
type Root struct{}
type Base[A, B any] struct{ Root }
type Level1 struct{ Base[int, string] }
type Level2 struct{ Level1 }
type Level3 struct{ Level2 }
`
	hits := analyze(t, src, "opinionated")
	mustHave(t, hits, "StructEmbeddingDepth")
}

func TestGlobalVariableIgnoresShadowedLocalMutation(t *testing.T) {
	src := `
var s = "read-only constant"

func helper(s int) int {
	s = s + 1
	return s
}
`
	hits := analyze(t, src, "design")
	mustNotHave(t, hits, "GlobalVariable")
}

func TestIdenticalBranchesDeduplicatesSwitchCases(t *testing.T) {
	src := `
func f(x int) {
	switch x {
	case 1:
		println("same")
	case 2:
		println("same")
	case 3:
		println("same")
	}
}
`
	hits := analyze(t, src, "opinionated")
	count := 0
	for _, h := range hits {
		if h.rule == "IdenticalBranches" {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("IdenticalBranches hits = %d, want 2", count)
	}
}

func TestIdenticalBranchesIgnoresEmptyCases(t *testing.T) {
	src := `
func f(x int) {
	switch x {
	case 1:
	case 2:
	case 3:
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "IdenticalBranches")
}

func TestIdenticalBranchesIgnoresEmptyIfElse(t *testing.T) {
	src := `
func f(x int) {
	if x > 0 {
	} else {
	}
}

func fEmptyIf(x int) {
	if x > 0 {
	} else {
		println("else")
	}
}

func fEmptyElse(x int) {
	if x > 0 {
		println("if")
	} else {
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "IdenticalBranches")
}

func identicalBranchesLines(hits []hit) []int {
	var lines []int
	for _, h := range hits {
		if h.rule == "IdenticalBranches" {
			lines = append(lines, h.line)
		}
	}
	return lines
}

func TestIdenticalBranchesFiresOnElseIfChain(t *testing.T) {
	src := `
func f(a, b, c bool) {
	if a {
		println("same")
	} else if b {
		println("other")
	} else if c {
		println("same")
	} else {
		println("other")
	}
}
`
	hits := analyze(t, src, "opinionated")
	got := identicalBranchesLines(hits)
	want := []int{7, 9}
	if !slices.Equal(got, want) {
		t.Fatalf("IdenticalBranches lines = %v, want %v", got, want)
	}
}

func TestIdenticalBranchesDoesNotFireOnDistinctElseIfChain(t *testing.T) {
	src := `
func f(a, b bool) {
	if a {
		println("a")
	} else if b {
		println("b")
	} else {
		println("c")
	}
}
`
	hits := analyze(t, src, "opinionated")
	mustNotHave(t, hits, "IdenticalBranches")
}

func TestIdenticalBranchesFiresOnTypeSwitchCases(t *testing.T) {
	src := `
func f(v any) {
	switch v.(type) {
	case int:
		println("same")
	case string:
		println("same")
	case bool:
		println("different")
	}
}
`
	hits := analyze(t, src, "opinionated")
	got := identicalBranchesLines(hits)
	want := []int{6}
	if !slices.Equal(got, want) {
		t.Fatalf("IdenticalBranches lines = %v, want %v", got, want)
	}
}

func TestDuplicatedArrayKeyNegativeKeys(t *testing.T) {
	src := `
func f() {
	_ = map[int]string{
		-1: "a",
		-1: "b",
	}
}
`
	hits := analyze(t, src, "cleancode")
	mustHave(t, hits, "DuplicatedArrayKey")
}

func TestDuplicatedArrayKeyPackageQualifiedKeys(t *testing.T) {
	src := `import "net/http"

var statuses = map[int]string{
	http.StatusOK: "OK",
	http.StatusOK: "Duplicate OK",
}
`
	hits := analyze(t, src, "cleancode")
	mustHaveCount(t, hits, "DuplicatedArrayKey", 1)
}

func TestExitExpressionResolvesImportedPackages(t *testing.T) {
	tests := []struct {
		name      string
		src       string
		wantLines []int
	}{
		{
			name: "aliased os",
			src: `import o "os"

func stop() {
	o.Exit(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "aliased syscall",
			src: `import s "syscall"

func stop() {
	s.Exit(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "unaliased os",
			src: `import "os"

func stop() {
	os.Exit(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "unaliased syscall",
			src: `import "syscall"

func stop() {
	syscall.Exit(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "wrong package named os",
			src: `import os "github.com/acme/os"

func stop() {
	os.Exit(1)
}`,
		},
		{
			name: "wrong package named syscall",
			src: `import syscall "github.com/acme/syscall"

func stop() {
	syscall.Exit(1)
}`,
		},
		{
			name: "shadowed import",
			src: `import "os"

type target struct{}

func (target) Exit(int) {}

func stop(os target) {
	os.Exit(1)
}`,
		},
		{
			name: "same package function",
			src: `func Exit(int) {}

func stop() {
	Exit(1)
}`,
		},
		{
			name: "method",
			src: `type target struct{}

func (target) Exit(int) {}

func stop(target target) {
	target.Exit(1)
}`,
		},
		{
			name: "dot-imported os",
			src: `import . "os"

func stop() {
	Exit(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "dot-imported syscall",
			src: `import . "syscall"

func stop() {
	Exit(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "parenthesized dot-imported os",
			src: `import . "os"

func stop() {
	(Exit)(1)
}`,
			wantLines: []int{4},
		},
		{
			name: "multiple dot imports with os",
			src: `import (
	. "fmt"
	. "os"
)

func stop() {
	Println("bye")
	Exit(1)
}`,
			wantLines: []int{8},
		},
		{
			name: "dot-imported wrong package",
			src: `import . "github.com/acme/os"

func stop() {
	Exit(1)
}`,
		},
		{
			name: "dot-imported os shadowed by parameter",
			src: `import . "os"

func stop(Exit func(int)) {
	Exit(1)
}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hits := analyze(t, tc.src, "design")
			var gotLines []int
			for _, h := range hits {
				if h.rule == "ExitExpression" {
					gotLines = append(gotLines, h.line)
				}
			}
			if !slices.Equal(gotLines, tc.wantLines) {
				t.Fatalf("ExitExpression lines = %v, want %v; all hits = %v", gotLines, tc.wantLines, hits)
			}
		})
	}
}

func TestIfStatementAssignmentRulesetMembership(t *testing.T) {
	src := `
func g() error { return nil }

func f() (err error) {
	if err = g(); err != nil {
		return err
	}
	return
}
`
	t.Run("default go ruleset excludes IfStatementAssignment", func(t *testing.T) {
		hits := analyze(t, src, "go")
		mustNotHave(t, hits, "IfStatementAssignment")
	})

	t.Run("opinionated ruleset includes IfStatementAssignment", func(t *testing.T) {
		hits := analyze(t, src, "opinionated")
		mustHaveCount(t, hits, "IfStatementAssignment", 1)
	})

	t.Run("cleancode ruleset includes IfStatementAssignment", func(t *testing.T) {
		hits := analyze(t, src, "cleancode")
		mustHaveCount(t, hits, "IfStatementAssignment", 1)
	})

	t.Run("go and opinionated combined yields exactly one instance", func(t *testing.T) {
		hits := analyze(t, src, "go,opinionated")
		mustHaveCount(t, hits, "IfStatementAssignment", 1)
	})
}

func TestUnusedPrivateMemberMultiReturnCall(t *testing.T) {
	t.Run("function returning multi-value", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func newWorker() (*worker, error) {
	return &worker{}, nil
}

func Run() error {
	w, err := newWorker()
	if err != nil {
		return err
	}
	w.work()
	println(w.field)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("method returning multi-value", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

type factory struct{}

func (f *factory) Create() (*worker, error) {
	return &worker{}, nil
}

func Run(f *factory) error {
	w, err := f.Create()
	if err != nil {
		return err
	}
	w.work()
	println(w.field)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("interface method returning multi-value", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

type workerCreator interface {
	Create() (*worker, error)
}

func Run(c workerCreator) error {
	w, err := c.Create()
	if err != nil {
		return err
	}
	w.work()
	println(w.field)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("promoted method returning multi-value", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

type baseCreator struct{}

func (baseCreator) Create() (*worker, error) {
	return &worker{}, nil
}

type compositeCreator struct {
	baseCreator
}

func Run(c compositeCreator) error {
	w, err := c.Create()
	if err != nil {
		return err
	}
	w.work()
	println(w.field)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("var declaration with multi-return call", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func newWorker() (*worker, error) {
	return &worker{}, nil
}

func Run() error {
	var w, err = newWorker()
	if err != nil {
		return err
	}
	w.work()
	println(w.field)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("second position assignment and blank identifier", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func newWorker() (error, *worker) {
	return nil, &worker{}
}

func Run() error {
	_, w := newWorker()
	w.work()
	println(w.field)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("genuinely unused members still flagged with multi-return call", func(t *testing.T) {
		src := `
type worker struct {
	usedField   int
	unusedField int
}

func (w *worker) usedWork() {}
func (w *worker) unusedWork() {}

func newWorker() (*worker, error) {
	return &worker{}, nil
}

func Run() error {
	w, err := newWorker()
	if err != nil {
		return err
	}
	w.usedWork()
	println(w.usedField)
	return nil
}
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
		for _, h := range hits {
			if h.rule == "UnusedPrivateField" && h.line != 4 {
				t.Fatalf("unexpected UnusedPrivateField hit on line %d; hits = %v", h.line, hits)
			}
			if h.rule == "UnusedPrivateMethod" && h.line != 8 {
				t.Fatalf("unexpected UnusedPrivateMethod hit on line %d; hits = %v", h.line, hits)
			}
		}
	})
}

func TestUnusedPrivateMemberThroughGenericInstantiations(t *testing.T) {
	t.Run("generic function call result", func(t *testing.T) {
		src := `
type Ttt struct {
	data int
}
func (t Ttt) helper() {}
func Id[T any](v T) T { return v }
func Run(t Ttt) { Id(t).helper(); println(Id(t).data) }
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("generic struct field and method result", func(t *testing.T) {
		src := `
type Ttt struct {
	data int
}
func (t Ttt) helper() {}
type Box[T any] struct {
	V T
}
func (b Box[T]) Get() T { return b.V }
func Run(b Box[Ttt]) { println(b.V.data); b.Get().helper(); println(b.Get().data) }
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("slice map and channel through generic call", func(t *testing.T) {
		src := `
type Ttt struct {
	data int
}
func (t Ttt) helper() {}
func Id[T any](v T) T { return v }
func Run(ts []Ttt, m map[string]Ttt, cs chan Ttt) {
	x := Id(ts)
	println(x[0].data)
	y := Id(m)
	println(y["k"].data)
	for v := range Id(cs) { v.helper() }
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("explicit type arguments and generic struct literal", func(t *testing.T) {
		src := `
type Ttt struct {
	data int
}
func (t Ttt) helper() {}
func Id[T any](v T) T { return v }
type Box[T any] struct {
	V T
}
func Run(t Ttt) { _ = Id[Ttt](t); b := Box[Ttt]{V: t}; b.V.helper(); println(b.V.data) }
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("genuinely unused members still flagged", func(t *testing.T) {
		src := `
type Ttt struct {
	used   int
	unused int
}
func (t Ttt) usedHelper() {}
func (t Ttt) unusedHelper() {}
func Id[T any](v T) T { return v }
func Run(t Ttt) { Id(t).usedHelper(); println(Id(t).used) }
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
		for _, h := range hits {
			if h.rule == "UnusedPrivateField" && h.line != 4 {
				t.Fatalf("unexpected UnusedPrivateField hit on line %d; hits = %v", h.line, hits)
			}
			if h.rule == "UnusedPrivateMethod" && h.line != 7 {
				t.Fatalf("unexpected UnusedPrivateMethod hit on line %d; hits = %v", h.line, hits)
			}
		}
	})

	t.Run("no credit for unrelated type with same member name", func(t *testing.T) {
		src := `
type Ttt struct {
	data int
}
type Other struct {
	data int
}
func Id[T any](v T) T { return v }
func Run(o Other) { println(Id(o).data) }
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateField")
		for _, h := range hits {
			if h.rule == "UnusedPrivateField" && h.line != 3 {
				t.Fatalf("unexpected UnusedPrivateField hit on line %d; hits = %v", h.line, hits)
			}
		}
	})
}

func TestUnusedPrivateMethodOnNonStructNamedTypes(t *testing.T) {
	src := `
type StatusCode int
func (s StatusCode) unusedHelper() {}
type HandlerFunc func() error
func (h HandlerFunc) unusedMethod() {}
type StringSet map[string]struct{}
func (s StringSet) unusedMapMethod() {}
type IDList []string
func (ids IDList) unusedSliceMethod() {}
`
	hits := analyze(t, src, "unusedcode")
	mustHaveCount(t, hits, "UnusedPrivateMethod", 4)

	wantLines := map[int]bool{3: true, 5: true, 7: true, 9: true}
	for _, h := range hits {
		if h.rule != "UnusedPrivateMethod" {
			continue
		}
		if !wantLines[h.line] {
			t.Errorf("unexpected UnusedPrivateMethod hit on line %d; hits = %v", h.line, hits)
		}
		delete(wantLines, h.line)
	}
	if len(wantLines) != 0 {
		t.Errorf("missing UnusedPrivateMethod hits on lines %v; hits = %v", wantLines, hits)
	}
}

func TestUnusedPrivateMethodUsedOnNonStructNamedType(t *testing.T) {
	src := `
type StatusCode int
func (s StatusCode) selectedByValue() {}
func (s StatusCode) selectedByConversion() {}
func (s StatusCode) selectedByMethodExpression() {}
func use(s StatusCode) {
	s.selectedByValue()
	StatusCode(1).selectedByConversion()
	StatusCode.selectedByMethodExpression(s)
}
`
	hits := analyze(t, src, "unusedcode")
	mustNotHave(t, hits, "UnusedPrivateMethod")
}

func TestUnusedPrivateMethodMethodExpression(t *testing.T) {
	cases := map[string]string{
		"value receiver": `
type worker struct{}

func (w worker) work() {}

func Run() {
	worker.work(worker{})
}
`,
		"pointer receiver": `
type worker struct{}

func (w *worker) work() {}

func Run() {
	f := (*worker).work
	f(&worker{})
}
`,
		"generic receiver": `
type worker[T any] struct{}

func (w worker[T]) work() {}

func Run() {
	worker[int].work(worker[int]{})
}
`,
		"promoted through embedding": `
type worker struct{}

func (w worker) work() {}

type outer struct {
	worker
}

func Run() {
	outer.work(outer{})
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			hits := analyze(t, src, "unusedcode")
			mustNotHave(t, hits, "UnusedPrivateMethod")
		})
	}

	t.Run("unreferenced method still flagged", func(t *testing.T) {
		src := `
type worker struct{}

func (w worker) work() {}
func (w worker) idle() {}

func Run() {
	worker.work(worker{})
}
`
		hits := analyze(t, src, "unusedcode")
		mustHaveCount(t, hits, "UnusedPrivateMethod", 1)
	})
}

func TestUnusedPrivateMemberRangeLoop(t *testing.T) {
	t.Run("slice parameter iteration", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func Run(workers []*worker) {
	for _, w := range workers {
		w.work()
		println(w.field)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("slice with index iteration", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func Run(workers []*worker) {
	for i, w := range workers {
		println(i)
		w.work()
		println(w.field)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("slice expression iteration", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func Run(workers []*worker) {
	for _, w := range workers[1:] {
		w.work()
		println(w.field)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("map iteration value", func(t *testing.T) {
		src := `
type val struct {
	vField int
}
func (v *val) valWork() {}

func Run(m map[string]*val) {
	for _, v := range m {
		v.valWork()
		println(v.vField)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("map key iteration", func(t *testing.T) {
		src := `
type tracker struct {
	count int
}

func (t *tracker) helper() int { return 1 }

func Run(m map[tracker]string) {
	for t := range m {
		_ = t.helper()
		_ = t.count
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("map key and value iteration", func(t *testing.T) {
		src := `
type key struct {
	kField int
}

func (k key) kWork() {}

type val struct {
	vField int
}

func (v val) vWork() {}

func Run(m map[key]val) {
	for k, v := range m {
		k.kWork()
		_ = k.kField
		v.vWork()
		_ = v.vField
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("channel iteration", func(t *testing.T) {
		src := `
type worker struct {
	field int
}

func (w *worker) work() {}

func Run(ch chan *worker) {
	for w := range ch {
		w.work()
		println(w.field)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
	})

	t.Run("still reports unused members on struct when other members used in loop", func(t *testing.T) {
		src := `
type worker struct {
	unusedField int
	usedField   int
}

func (w *worker) unusedWork() {}
func (w *worker) usedWork()   {}

func Run(workers []*worker) {
	for _, w := range workers {
		w.usedWork()
		println(w.usedField)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
		for _, h := range hits {
			if h.rule == "UnusedPrivateField" && h.line != 3 {
				t.Fatalf("unexpected UnusedPrivateField hit on line %d; hits = %v", h.line, hits)
			}
			if h.rule == "UnusedPrivateMethod" && h.line != 7 {
				t.Fatalf("unexpected UnusedPrivateMethod hit on line %d; hits = %v", h.line, hits)
			}
		}
	})
}

func TestUnusedPrivateFieldOmittedCompositeLiteralElementType(t *testing.T) {
	t.Run("slice literal with omitted type", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

func GetPeople() []person {
	return []person{
		{name: "Alice", age: 30},
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("slice literal with unkeyed omitted elements", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

var _ = []person{
	{"Alice", 30},
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("slice of pointers with omitted elements", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

var _ = []*person{
	{name: "Alice", age: 30},
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("map with omitted value literal type", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

var _ = map[string]person{
	"p1": {name: "Alice", age: 30},
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("map with omitted key literal type", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

var _ = map[person]string{
	{name: "Alice", age: 30}: "p1",
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("nested slice with omitted element types", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

var _ = [][]person{
	{{name: "Alice", age: 30}},
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("defined slice type with omitted elements", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

type people []person

var _ = people{
	{name: "Alice", age: 30},
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("array with index and omitted elements", func(t *testing.T) {
		src := `
type person struct {
	name string
	age  int
}

var _ = [2]person{
	1: {name: "Alice", age: 30},
}
`
		hits := analyze(t, src, "unusedcode")
		mustNotHave(t, hits, "UnusedPrivateField")
	})

	t.Run("still reports genuinely unused private field in slice literal", func(t *testing.T) {
		src := `
type person struct {
	name   string
	unused int
}

var _ = []person{
	{name: "Alice"},
}
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateField")
		for _, h := range hits {
			if h.rule == "UnusedPrivateField" && h.line != 4 {
				t.Fatalf("unexpected UnusedPrivateField on line %d; hits = %v", h.line, hits)
			}
		}
	})
}

func TestUnusedPrivateMethodNonTopLevelInterfaces(t *testing.T) {
	cases := map[string]string{
		"type assertion": `
type res struct{}
func (res) flush() {}
func Run(v any) {
	if f, ok := v.(interface{ flush() }); ok {
		f.flush()
	}
}
`,
		"type switch": `
type res struct{}
func (res) flush() {}
func Run(v any) {
	switch f := v.(type) {
	case interface{ flush() }:
		f.flush()
	}
}
`,
		"generic constraint": `
type node struct{}
func (node) reset() {}
func resetAll[T interface{ reset() }](xs ...T) {
	for _, x := range xs {
		x.reset()
	}
}
func Run() { resetAll(node{}) }
`,
		"composite literal element": `
type leaf struct{}
func (leaf) visit() {}
func Run() {
	for _, v := range []interface{ visit() }{leaf{}} {
		v.visit()
	}
}
`,
		"struct field": `
type res struct{}
func (res) flush() {}
type holder struct {
	f interface{ flush() }
}
func Run() {
	h := holder{f: res{}}
	h.f.flush()
}
`,
		"function-local named interface": `
type res struct{}
func (res) flush() {}
func Run() {
	type flusher interface{ flush() }
	var f flusher = res{}
	f.flush()
}
`,
		"var declaration": `
type res struct{}
func (res) flush() {}
var f interface{ flush() } = res{}
func Run() { f.flush() }
`,
		"function parameter": `
type res struct{}
func (res) flush() {}
func Run(f interface{ flush() }) { f.flush() }
`,
		"map value": `
type res struct{}
func (res) flush() {}
func Run() {
	m := map[string]interface{ flush() }{"k": res{}}
	m["k"].flush()
}
`,
		"parenthesized assertion": `
type res struct{}
func (res) flush() {}
func Run(v any) {
	if f, ok := v.((interface{ flush() })); ok {
		f.flush()
	}
}
`,
		"embedded named interface": `
type res struct{}
func (res) flush() {}
type base interface{ flush() }
func Run() {
	var f interface{ base } = res{}
	f.flush()
}
`,
		"top-level control": `
type res struct{}
func (res) flush() {}
type flusher interface{ flush() }
func Run() {
	var f flusher = res{}
	f.flush()
}
`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			hits := analyze(t, src, "unusedcode")
			mustNotHave(t, hits, "UnusedPrivateMethod")
		})
	}

	t.Run("genuinely unused still flagged", func(t *testing.T) {
		src := `
type res struct{}
func (res) flush() {}
func Run() {}
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateMethod")
	})

	t.Run("signature-incompatible interface method still flagged", func(t *testing.T) {
		src := `
type res struct{}
func (res) flush() {}
func Run(v any) {
	if f, ok := v.(interface{ flush(int) }); ok {
		f.flush(1)
	}
}
`
		hits := analyze(t, src, "unusedcode")
		mustHave(t, hits, "UnusedPrivateMethod")
	})

	t.Run("anonymous interface is not a named interface artifact", func(t *testing.T) {
		src := `
type res struct{}
func (res) flush() {}
func Run(v any) {
	if f, ok := v.(interface{ flush() }); ok {
		f.flush()
	}
}
`
		hits := analyze(t, src, "controversial")
		mustNotHave(t, hits, "CamelCaseClassName")
		hits = analyze(t, src, "naming")
		mustNotHave(t, hits, "ShortClassName")
	})
}

func TestUnusedPrivateMemberThroughPointerConversions(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"direct selection", `
type view struct{ code int }
type wire struct{ code int }
func Run() { println((*view)(&wire{}).code, wire{}.code) }
`},
		{"method on assigned result", `
type view struct{}
func (*view) show() {}
type wire struct{}
func Run() {
	v := (*view)(&wire{})
	v.show()
}
`},
		{"nil operand", `
type view struct{ code int }
func Run() {
	v := (*view)(nil)
	println(v.code)
}
`},
		{"defined-type operand", `
type view struct{ code int }
type wire view
func Run() {
	var w wire
	v := (*view)(&w)
	println(v.code)
}
`},
		{"package variable", `
type view struct{ code int }
var shared = (*view)(nil)
func Run() { println(shared.code) }
`},
		{"alias target", `
type view struct{ code int }
type seen = view
func Run() { println((*seen)(nil).code) }
`},
		{"generic target", `
type item struct{ code int }
type box[T any] struct{ value T }
func Run() { println((*box[item])(nil).value.code) }
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits := analyze(t, tc.src, "unusedcode")
			mustNotHave(t, hits, "UnusedPrivateField", "UnusedPrivateMethod")
		})
	}

	t.Run("only the target member is used", func(t *testing.T) {
		src := `
type view struct{ code, dead int }
type wire struct{ code int }
func (*view) unused() {}
func Run() {
	v := (*view)(&wire{})
	println(v.code)
}
`
		hits := analyze(t, src, "unusedcode")
		want := []hit{{"UnusedPrivateField", 2}, {"UnusedPrivateField", 3}, {"UnusedPrivateMethod", 4}}
		if !slices.Equal(hits, want) {
			t.Fatalf("hits = %v, want %v", hits, want)
		}
	})
}

func TestExplicitnessResolvesCallsThroughPointerConversions(t *testing.T) {
	src := `
var count int
type view struct{}
func (*view) bump() int { count++; return count }
func Run() int { return (*view)(nil).bump() }
`
	hits := analyze(t, src, "explicitness")
	if !slices.Contains(hits, hit{"ImplicitInput", 5}) {
		t.Fatalf("expected ImplicitInput on the caller; got %v", hits)
	}
}
