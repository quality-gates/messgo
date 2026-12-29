// Package opinionated implements Go-specific rules that are deliberately NOT
// part of the default `go` ruleset. They flag patterns that are sometimes a
// smell but are common enough in idiomatic Go that they would be noisy by
// default. See docs/adr/0001-go-mess-sign-backlog.md ranks 6-8.
package opinionated

import (
	"bytes"
	"go/ast"
	"go/printer"
	"go/token"
	"strings"

	"github.com/quality-gates/messgo/internal/model"
	"github.com/quality-gates/messgo/internal/model/controlflow"
	"github.com/quality-gates/messgo/internal/rule"
)

func init() {
	rule.Register("messgo\\Rule\\UncheckedTypeAssertion", newUncheckedTypeAssertion)
	rule.Register("messgo\\Rule\\IdenticalBranches", newIdenticalBranches)
	rule.Register("messgo\\Rule\\StructEmbeddingDepth", newStructEmbeddingDepth)
}

// ----- UncheckedTypeAssertion ---------------------------------------------

// UncheckedTypeAssertion flags type assertions used without the comma-ok form
// (v, ok := x.(T)), which panic on a failed assertion. The comma-ok form and
// type switches (switch v := x.(type)) are safe and not flagged. Go-specific
// (no PHPMD analog); mirrors revive's and staticcheck's unchecked-type-assertion
// checks. See docs/adr/0001-go-mess-sign-backlog.md rank 6.
type UncheckedTypeAssertion struct {
	*rule.Base
}

func newUncheckedTypeAssertion() rule.Rule {
	return &UncheckedTypeAssertion{Base: rule.NewBase()}
}

func (r *UncheckedTypeAssertion) ApplyFunc(c *rule.Context, fn *model.Function) {
	if fn.Body == nil {
		return
	}
	safe := collectSafeTypeAssertions(fn.Body)
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		ta, ok := n.(*ast.TypeAssertExpr)
		if !ok || ta.Type == nil || safe[ta] {
			return true
		}
		line := model.PhysicalSpan(fn.File, ta.Pos(), ta.Pos()).Line
		c.ReportFuncAt(fn, line, line, string(fn.NodeType()), fn.Name)
		return true
	})
}

// collectSafeTypeAssertions finds type assertions used in the comma-ok form
// (v, ok := x.(T) or var v, ok = x.(T)) so they can be excluded from the
// unchecked set.
func collectSafeTypeAssertions(body *ast.BlockStmt) map[*ast.TypeAssertExpr]bool {
	safe := map[*ast.TypeAssertExpr]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 2 {
				markSafeTypeAssert(safe, n.Rhs)
			}
		case *ast.ValueSpec:
			if len(n.Names) == 2 {
				markSafeTypeAssert(safe, n.Values)
			}
		}
		return true
	})
	return safe
}

// markSafeTypeAssert marks a type assertion as safe if it is the sole value in
// a comma-ok assignment (2 LHS, 1 RHS).
func markSafeTypeAssert(safe map[*ast.TypeAssertExpr]bool, vals []ast.Expr) {
	if len(vals) != 1 {
		return
	}
	ta, ok := unwrapParen(vals[0]).(*ast.TypeAssertExpr)
	if !ok || ta.Type == nil {
		return
	}
	safe[ta] = true
}

func unwrapParen(e ast.Expr) ast.Expr {
	for {
		paren, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = paren.X
	}
}

// ----- IdenticalBranches --------------------------------------------------

// IdenticalBranches flags if/else-if/else chains and (type) switch cases whose
// bodies are textually identical, which usually indicates copy-pasted logic that belongs in a single
// path. Go-specific (no PHPMD analog); mirrors revive's identical-branches and
// dupSquash. See docs/adr/0001-go-mess-sign-backlog.md rank 7.
type IdenticalBranches struct {
	*rule.Base
}

func newIdenticalBranches() rule.Rule {
	return &IdenticalBranches{Base: rule.NewBase()}
}

func (r *IdenticalBranches) ApplyFunc(c *rule.Context, fn *model.Function) {
	if fn.Body == nil {
		return
	}
	fset := c.File.Fset
	for _, chain := range controlflow.IfChains(fn.Body) {
		r.checkBranches(c, fn, ifChainBranches(chain), fset)
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SwitchStmt:
			r.checkBranches(c, fn, caseBranches(n.Body), fset)
		case *ast.TypeSwitchStmt:
			r.checkBranches(c, fn, caseBranches(n.Body), fset)
		}
		return true
	})
}

// branch is one arm of an if/else-if/else chain or a switch: the position to
// report at and the statements it runs.
type branch struct {
	pos  token.Pos
	body []ast.Stmt
}

// checkBranches reports every branch whose body repeats an earlier non-empty
// branch, once per duplicate.
func (r *IdenticalBranches) checkBranches(c *rule.Context, fn *model.Function, branches []branch, fset *token.FileSet) {
	if len(branches) < 2 {
		return
	}
	first := make(map[string]int, len(branches))
	duplicates := make([][]int, len(branches))
	for i := range branches {
		// An empty branch can match an earlier explicit semicolon, but
		// only a non-empty statement list can start a group.
		body := formatStmts(branches[i].body, fset)
		if j, ok := first[body]; ok {
			duplicates[j] = append(duplicates[j], i)
		} else if len(branches[i].body) > 0 {
			first[body] = i
		}
	}
	// Report duplicates in the order of their first matching branch.
	for _, group := range duplicates {
		for _, j := range group {
			line := model.PhysicalSpan(fn.File, branches[j].pos, branches[j].pos).Line
			c.ReportFuncAt(fn, line, line, string(fn.NodeType()), fn.Name)
		}
	}
}

// ifChainBranches lists the branches of an if/else-if/else chain in order.
func ifChainBranches(chain controlflow.IfChain) []branch {
	var branches []branch
	for _, cl := range chain.Clauses {
		branches = append(branches, branch{pos: cl.Body.Pos(), body: cl.Body.List})
	}
	if chain.Else != nil {
		branches = append(branches, branch{pos: chain.ElsePos, body: chain.Else.List})
	}
	return branches
}

func caseBranches(body *ast.BlockStmt) []branch {
	var branches []branch
	for _, s := range body.List {
		if cc, ok := s.(*ast.CaseClause); ok {
			branches = append(branches, branch{pos: cc.Pos(), body: cc.Body})
		}
	}
	return branches
}

func formatStmts(stmts []ast.Stmt, fset *token.FileSet) string {
	var buf bytes.Buffer
	for _, s := range stmts {
		printer.Fprint(&buf, fset, s)
	}
	return buf.String()
}

// ----- StructEmbeddingDepth ------------------------------------------------

// StructEmbeddingDepth flags structs whose transitive embedding chain exceeds a
// threshold (default 3). Deep embedding chains make it hard to understand which
// promoted fields and methods a type exposes. Cross-package embeddings are
// approximate (treated as depth-0 leaves, since the AST alone cannot resolve
// them); within-package chains are followed across files. Go-specific (no PHPMD
// analog, but the conceptual cousin of PHPMD's DepthOfInheritance). See
// docs/adr/0001-go-mess-sign-backlog.md rank 8.
type StructEmbeddingDepth struct {
	*rule.Base
	*rule.ClassThresholdRule
}

func newStructEmbeddingDepth() rule.Rule {
	r := &StructEmbeddingDepth{Base: rule.NewBase()}
	r.ClassThresholdRule = rule.NewClassThresholdRule(rule.ThresholdDeclaration{
		Property:    "maxdepth",
		Default:     3,
		Boundary:    rule.Above,
		ClassMetric: r.measure,
	})
	return r
}

func (r *StructEmbeddingDepth) measure(c *rule.Context, class *model.Class) (rule.ThresholdMeasurement, bool) {
	classes := c.File.PackageClasses
	if classes == nil {
		classes = c.File.Classes
	}
	byName := classIndex(classes)
	depth := embeddingDepth(class.Name, byName, map[string]bool{})
	return rule.ThresholdMeasurement{Value: depth, Args: []any{string(class.NodeType()), class.Name}}, true
}

func classIndex(classes []*model.Class) map[string]*model.Class {
	m := make(map[string]*model.Class, len(classes))
	for _, c := range classes {
		m[c.Name] = c
	}
	return m
}

// embeddingDepth computes the maximum transitive embedding chain length from
// name, following only within-package structs. visiting provides cycle protection.
func embeddingDepth(name string, byName map[string]*model.Class, visiting map[string]bool) int {
	if strings.Contains(name, ".") || visiting[name] {
		return 0
	}
	c, ok := byName[name]
	if !ok {
		return 0
	}
	visiting[name] = true
	defer delete(visiting, name)
	maxd := 0
	for _, embed := range c.Embeds {
		d := 1 + embeddingDepth(embed, byName, visiting)
		if d > maxd {
			maxd = d
		}
	}
	return maxd
}
