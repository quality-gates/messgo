package opinionated

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/quality-gates/messgo/internal/model"
	"github.com/quality-gates/messgo/internal/rule"
)

func analyzeSource(t *testing.T, r rule.Rule, src string) []*rule.Violation {
	t.Helper()
	f, err := model.ParseSource("sample.go", []byte(src))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sets := []*rule.RuleSet{{Rules: []rule.Rule{r}}}
	return rule.Analyze(f, sets)
}

func TestStructEmbeddingDepthThresholdReportsThroughAnalyze(t *testing.T) {
	f, err := model.ParseSource("embedding.go", []byte(`package sample

type Base struct{}
type Middle struct { Base }
type Outer struct { Middle }
`))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	r := newStructEmbeddingDepth()
	if err := r.(rule.Configurable).Configure(rule.Properties{"maxdepth": "1"}); err != nil {
		t.Fatalf("Configure: %v", err)
	}

	violations := rule.Analyze(f, []*rule.RuleSet{{Rules: []rule.Rule{r}}})
	if len(violations) != 1 || violations[0].Args[1] != "Outer" {
		t.Fatalf("StructEmbeddingDepth violations = %+v, want one for Outer", violations)
	}
}

func TestIdenticalBranchesEmptyIfElse(t *testing.T) {
	r := newIdenticalBranches()
	src := `package sample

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
	violations := analyzeSource(t, r, src)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations for empty branches, got %d", len(violations))
	}
}

func TestIdenticalBranchesNonEmptyIfElse(t *testing.T) {
	r := newIdenticalBranches()
	src := `package sample

func f(x int) {
	if x > 0 {
		println("same")
	} else {
		println("same")
	}
}
`
	violations := analyzeSource(t, r, src)
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation for identical if/else, got %d", len(violations))
	}
}

func TestIdenticalBranchesDifferentIfElse(t *testing.T) {
	r := newIdenticalBranches()
	src := `package sample

func f(x int) {
	if x > 0 {
		println("one")
	} else {
		println("two")
	}
}
`
	violations := analyzeSource(t, r, src)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations for different if/else, got %d", len(violations))
	}
}

func TestIdenticalBranchesSwitch(t *testing.T) {
	r := newIdenticalBranches()
	src := `package sample

func f(x int) {
	switch x {
	case 1:
	case 2:
	}
}
`
	violations := analyzeSource(t, r, src)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations for empty switch cases, got %d", len(violations))
	}
}

func violationLines(vs []*rule.Violation) []int {
	var lines []int
	for _, v := range vs {
		lines = append(lines, v.BeginLine)
	}
	return lines
}

func assertIdenticalBranchesLines(t *testing.T, src string, want ...int) {
	t.Helper()
	got := violationLines(analyzeSource(t, newIdenticalBranches(), src))
	if !slices.Equal(got, want) {
		t.Fatalf("IdenticalBranches lines = %v, want %v", got, want)
	}
}

func TestIdenticalBranchesElseIfChainWithElse(t *testing.T) {
	assertIdenticalBranchesLines(t, `package sample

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
`, 8, 10)
}

func TestIdenticalBranchesElseIfChainReportsEachDuplicateOnce(t *testing.T) {
	assertIdenticalBranchesLines(t, `package sample

func f(a, b bool) {
	if a {
		println("same")
	} else if b {
		println("same")
	} else {
		println("same")
	}
}
`, 6, 8)
}

func TestIdenticalBranchesElseIfChainSkipsEmptyBranches(t *testing.T) {
	assertIdenticalBranchesLines(t, `package sample

func f(a, b, c bool) {
	if a {
	} else if b {
	} else if c {
		println("same")
	} else if a == b {
		println("same")
	}
}
`, 8)
}

func TestIdenticalBranchesNestedIfInsideBranch(t *testing.T) {
	assertIdenticalBranchesLines(t, `package sample

func f(a, b bool) {
	if a {
		if b {
			println("inner")
		} else {
			println("inner")
		}
	} else {
		println("outer")
	}
}
`, 7)
}

func TestIdenticalBranchesSwitchReportsEachDuplicateOnce(t *testing.T) {
	// The default matches case 0, so it is reported before cases 2 and 3.
	// Case -1 starts no group. The explicit empty statement in case 4 does.
	assertIdenticalBranchesLines(t, `package sample

func f(x int) {
	switch x {
	case -1:
	case 0:
		println("other")
	case 1:
		println("same")
	case 2:
		println("same")
	case 3:
		println("same")
	case 4: ;
	case 5:
	default:
		println("other")
	}
}
`, 16, 10, 12, 15)
}

func TestIdenticalBranchesDistinctSwitchAllocations(t *testing.T) {
	allocs := func(arms int) float64 {
		var src strings.Builder
		src.WriteString("package sample\nfunc f(x int) int {\nswitch x {\n")
		for i := range arms {
			fmt.Fprintf(&src, "case %d: return %d\n", i, i)
		}
		src.WriteString("default: return -1\n}\n}\n")
		return testing.AllocsPerRun(3, func() {
			assertIdenticalBranchesLines(t, src.String())
		})
	}
	// Allow room above the expected 4x growth. Pairwise formatting needs about 16x.
	if small, large := allocs(32), allocs(128); large > 8*small {
		t.Fatalf("allocations for 32 and 128 cases: %.0f and %.0f", small, large)
	}
}

func TestIdenticalBranchesTypeSwitch(t *testing.T) {
	assertIdenticalBranchesLines(t, `package sample

func f(v any) {
	switch v.(type) {
	case int:
		println("same")
	case string:
		println("other")
	default:
		println("same")
	}
}
`, 9)
}

func TestUncheckedTypeAssertionParenthesizedCommaOK(t *testing.T) {
	r := newUncheckedTypeAssertion()
	src := `package sample

func f(x any) {
	v, ok := (x.(int))
	_ = v
	_ = ok
}

func fNested(x any) {
	v, ok := ((x.(int)))
	_ = v
	_ = ok
}

func fVar(x any) {
	var v, ok = (x.(int))
	_ = v
	_ = ok
}

func fIf(x any) {
	if v, ok := (x.(int)); ok {
		_ = v
	}
}
`
	violations := analyzeSource(t, r, src)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations, got %d", len(violations))
	}
}

func TestUncheckedTypeAssertionParenthesizedUnchecked(t *testing.T) {
	r := newUncheckedTypeAssertion()
	src := `package sample

func f(x any) {
	v := (x.(int))
	_ = v
}

func fNested(x any) {
	v := ((x.(int)))
	_ = v
}
`
	violations := analyzeSource(t, r, src)
	if len(violations) != 2 {
		t.Fatalf("expected 2 violations, got %d", len(violations))
	}
}
