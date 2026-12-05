// Package model wraps the Go standard-library AST into phpmd-style code
// artifacts (Class, Interface, Method, Function, Field, Parameter). Rules are
// written against these artifacts, mirroring how PHPMD rules operate on
// pdepend's ASTClass / ASTMethod / ASTFunction nodes.
package model

import (
	"go/ast"
	"go/token"
	"maps"
	"regexp"
	"sync"

	"github.com/quality-gates/messgo/internal/metrics"
	"github.com/quality-gates/messgo/internal/util"
)

// NodeType identifies the kind of artifact, used for rule message rendering
// (the PHPMD "{0}" placeholder is typically the artifact type: "class",
// "method", "function", "interface").
type NodeType string

const (
	TypeClass     NodeType = "class"
	TypeInterface NodeType = "interface"
	TypeTrait     NodeType = "trait"
	TypeMethod    NodeType = "method"
	TypeFunction  NodeType = "function"
)

// MemberKey identifies a selected field or method by its owning named type.
// Type is normalized to the receiver/literal type name without a pointer.
type MemberKey struct {
	Type string
	Name string
}

// File is a parsed Go source file plus all artifacts discovered within it.
type File struct {
	Path       string
	Fset       *token.FileSet
	Syntax     *ast.File
	Src        []byte
	Package    string
	Classes    []*Class
	Interfaces []*Interface
	// NestedInterfaces holds interface types that are not top-level named
	// type declarations: anonymous interfaces in assertions, type switches,
	// constraints, composite literals, struct fields and signatures, and
	// function-local named interfaces. They are kept out of Interfaces so
	// named-interface rules (size, naming) do not fire on unnamed types;
	// InterfaceMethodSatisfied still considers them.
	NestedInterfaces []*Interface
	Functions        []*Function
	// AllFuncs includes both free functions and methods, in source order.
	AllFuncs []*Function
	// Constants includes package-level and function-scoped constants, in
	// source order, skipping the blank identifier.
	Constants []Constant

	PackageScope

	analysis fileAnalysisCache
}

// PackageScope holds package-wide artifacts and analysis data aggregated across
// all files in the package by the runner.
type PackageScope struct {
	// MutatedGlobals holds the package-level variable names that are mutated
	// anywhere in this file's package. It is populated by the runner once all
	// of a package's files are parsed, enabling cross-file analysis. It is nil
	// when a file is analyzed in isolation (rules then fall back to single-file
	// analysis).
	MutatedGlobals map[string]bool
	// SharedGlobals holds the package-level variable names whose contents
	// can change while a function runs: mutated, exported, or aliased
	// variables (see util.SharedGlobalNames). The runner populates it. When
	// nil, rules fall back to this file alone.
	SharedGlobals map[string]bool
	// PackageGlobalSharings retains the value semantics of package variables
	// across files, including structs with reference-bearing fields.
	PackageGlobalSharings map[string]util.Sharing
	// PackageGlobalTypes preserves types inferred from package initializers.
	PackageGlobalTypes map[string]ast.Expr
	// PackageClasses holds all structs from every file in this file's package.
	// It is populated by the runner after parsing, enabling cross-file embedding
	// analysis. When nil (file analyzed in isolation), rules fall back to
	// this file's own Classes.
	PackageClasses []*Class
	// PackageInterfaces holds all interface types from every file in this
	// file's package. It is populated by the runner after parsing, enabling
	// cross-file interface-satisfaction analysis. When nil (file analyzed in
	// isolation), rules fall back to this file's own Interfaces.
	PackageInterfaces []*Interface
	// PackageNestedInterfaces holds all non-top-level interface types from
	// every file in this file's package. It is populated by the runner after
	// parsing, enabling cross-file interface-satisfaction analysis for
	// anonymous and function-local interfaces. When nil (file analyzed in
	// isolation), rules fall back to this file's own NestedInterfaces.
	PackageNestedInterfaces []*Interface
	// PackageTypeIndex is the lazily built type-name index shared by files in
	// this package. It is populated by the runner after parsing. When nil, the
	// file builds an isolated index from its own package scope.
	PackageTypeIndex *PackageTypeIndex
	// PackageMapTypes holds names of map types declared across this file's
	// package. The runner populates it after parsing so rules can recognize
	// named map literals whose declarations are in another file.
	PackageMapTypes map[string]bool
	// PackageTypeDefs holds named type declarations across this file's package.
	// It enables member-use resolution for conversions and method expressions
	// whose type is declared in another file.
	PackageTypeDefs map[string]ast.Expr
	// PackageTypeAliases maps local alias names to their named targets.
	PackageTypeAliases map[string]string
	// PackageFunctions holds all package-level free functions from every file
	// in this file's package. It is populated by the runner after parsing,
	// enabling cross-file call return-type resolution. When nil (file analyzed
	// in isolation), rules fall back to this file's own free functions.
	PackageFunctions []*Function
	// PackageMemberSelections holds type-qualified member selections across
	// every file in this file's package. It is populated by the runner after
	// parsing, enabling cross-file unused member analysis without collisions
	// between unrelated types.
	PackageMemberSelections map[MemberKey]bool
}

type fileAnalysisCache struct {
	selectedMemberUsesOnce sync.Once
	selectedMemberUses     map[MemberKey]bool
	packageTypeIndexOnce   sync.Once
	packageTypeIndex       *PackageTypeIndex
	ifaceMethodsOnce       sync.Once
	ifaceMethodSigs        map[string][]*Function
	effectiveLOCOnce       sync.Once
	effectiveLOC           *metrics.EffectiveLOCIndex
}

// MemberSelectedForType reports whether name is selected on typeName anywhere
// in this file (or in this file's package when package selections are set).
func (f *File) MemberSelectedForType(typeName, name string) bool {
	key := MemberKey{Type: typeName, Name: name}
	if f.PackageMemberSelections != nil {
		return f.PackageMemberSelections[key]
	}
	f.collectSelectedMemberUses()
	return f.analysis.selectedMemberUses[key]
}

// SelectedMemberUses returns type-qualified member selections for a file.
func SelectedMemberUses(f *File) map[MemberKey]bool {
	f.collectSelectedMemberUses()
	return maps.Clone(f.analysis.selectedMemberUses)
}

func (f *File) collectSelectedMemberUses() {
	f.analysis.selectedMemberUsesOnce.Do(func() {
		f.analysis.selectedMemberUses = collectSelectedMemberUses(f)
	})
}

func (f *File) collectInterfaceMethods() {
	f.analysis.ifaceMethodsOnce.Do(func() {
		f.analysis.ifaceMethodSigs = interfaceMethodSigs(f.allInterfaces())
	})
}

// allInterfaces returns the named and nested interfaces visible to this
// file: the package-wide sets when the runner populated them, otherwise
// this file's own.
func (f *File) allInterfaces() []*Interface {
	ifaces := f.Interfaces
	if f.PackageInterfaces != nil {
		ifaces = f.PackageInterfaces
	}
	nested := f.NestedInterfaces
	if f.PackageNestedInterfaces != nil {
		nested = f.PackageNestedInterfaces
	}
	all := make([]*Interface, 0, len(ifaces)+len(nested))
	all = append(all, ifaces...)
	all = append(all, nested...)
	return all
}

type interfaceSigCollector struct {
	byName  map[string]*Interface
	visited map[*Interface]bool
	sigs    map[string][]*Function
}

func interfaceMethodSigs(ifaces []*Interface) map[string][]*Function {
	c := &interfaceSigCollector{
		byName:  make(map[string]*Interface, len(ifaces)),
		visited: map[*Interface]bool{},
		sigs:    map[string][]*Function{},
	}
	c.indexNames(ifaces)
	for _, i := range ifaces {
		c.visit(i)
	}
	return c.sigs
}

func (c *interfaceSigCollector) indexNames(ifaces []*Interface) {
	for _, i := range ifaces {
		if i.Name != "" {
			c.byName[i.Name] = i
		}
	}
}

func (c *interfaceSigCollector) visit(i *Interface) {
	if c.visited[i] {
		return
	}
	c.visited[i] = true
	for _, m := range i.Methods {
		c.sigs[m.Name] = append(c.sigs[m.Name], m)
	}
	for _, e := range i.Embeds {
		if emb := c.byName[e]; emb != nil {
			c.visit(emb)
		}
	}
}

// InterfaceMethodSatisfied reports whether fn (a concrete method) matches a
// same-named method declared by some interface — top-level named or nested
// (anonymous, function-local, constraint, field, and similar forms) — in
// this file's package (or this file if analyzed in isolation), i.e. the
// method could satisfy that interface's method set. Matching requires
// identical parameter and result types, in order; a method whose signature
// differs from every same-named interface method satisfies nothing.
// Computed at most once per file.
func (f *File) InterfaceMethodSatisfied(fn *Function) bool {
	f.collectInterfaceMethods()
	for _, im := range f.analysis.ifaceMethodSigs[fn.Name] {
		if sameSignature(im, fn) {
			return true
		}
	}
	return false
}

func sameSignature(a, b *Function) bool {
	if len(a.Params) != len(b.Params) || len(a.Results) != len(b.Results) {
		return false
	}
	for i := range a.Params {
		if !sameType(a.Params[i].Type, b.Params[i].Type) {
			return false
		}
	}
	for i := range a.Results {
		if !sameType(a.Results[i].Type, b.Results[i].Type) {
			return false
		}
	}
	return true
}

// predeclaredAliases maps Go's predeclared alias names to the types they
// denote, so `any` and `interface{}` (or `byte` and `uint8`) compare equal.
var predeclaredAliases = map[string]string{
	"any":  "interface{}",
	"byte": "uint8",
	"rune": "int32",
}

// typeNameRun matches an identifier or a qualified selector chain, so only
// whole, unqualified names are candidates for alias canonicalisation.
var typeNameRun = regexp.MustCompile(`[\p{L}_][\p{L}\p{N}_.]*`)

func sameType(a, b string) bool {
	return canonicalType(a) == canonicalType(b)
}

func canonicalType(s string) string {
	return typeNameRun.ReplaceAllStringFunc(s, func(name string) string {
		if alias, ok := predeclaredAliases[name]; ok {
			return alias
		}
		return name
	})
}

// SourceSpan is an inclusive location in the scanned file.
// A line directive does not adjust Line, EndLine, or Column.
type SourceSpan struct {
	Line    int
	EndLine int
	Column  int
}

// PhysicalSpan returns the physical source span of file from start through end.
// Reports pair the result with file.Path. A line directive does not adjust the result.
func PhysicalSpan(file *File, start, end token.Pos) SourceSpan {
	line, endLine, column := file.physicalSpan(start, end)
	return SourceSpan{Line: line, EndLine: endLine, Column: column}
}

// physicalSpanFunc is File.physicalSpan, passed into scans that report lines.
type physicalSpanFunc func(start, end token.Pos) (line, endLine, column int)

func (f *File) physicalSpan(start, end token.Pos) (line, endLine, column int) {
	startPos := util.PhysicalPosition(f.Fset, start)
	endPos := util.PhysicalPosition(f.Fset, end)
	return startPos.Line, endPos.Line, startPos.Column
}

// EffectiveLinesOfCode returns the number of code-bearing physical source
// lines in the requested span. The source is indexed at most once per file.
func (f *File) EffectiveLinesOfCode(start, end token.Pos) int {
	f.analysis.effectiveLOCOnce.Do(func() {
		f.analysis.effectiveLOC = metrics.NewEffectiveLOCIndex(f.Src)
	})
	return f.analysis.effectiveLOC.LinesOfCode(f.Fset, start, end)
}

// Parameter is a formal parameter of a function or method.
type Parameter struct {
	Name     string
	Type     string
	TypeExpr ast.Expr
	Line     int
	Field    *ast.Field
	Ident    *ast.Ident
	Promoted bool // reserved; Go has no constructor promotion
}

// Field is a struct field (the analog of a PHP class property).
type Field struct {
	Name     string
	Type     string
	TypeExpr ast.Expr
	Line     int
	Exported bool
	Static   bool // package-level var attached as a "static" field (unused for structs)
	Ident    *ast.Ident
}

// Constant is a constant declaration, the Go analog of PHPMD's
// ConstantDeclarator node. PackageLevel is false for function-scoped
// constants.
type Constant struct {
	Name         string
	Line         int
	PackageLevel bool
}

// Function represents a free function OR a method (when Receiver != "").
// TypeParams holds the declared type parameter names for a generic function,
// in declaration order; it is nil for non-generic functions and methods.
// PHPMD distinguishes ASTMethod from ASTFunction; we keep one struct and use
// IsMethod()/Receiver to tell them apart, which keeps rule code uniform.
type Function struct {
	Name       string
	TypeParams []string
	Receiver   string // empty for free functions; type name (without *) for methods
	RecvName   string // receiver variable name, e.g. "f" in (f *Foo)
	Params     []*Parameter
	Results    []*Parameter
	Line       int // physical line in File.Path
	EndLine    int // physical end line in File.Path
	Exported   bool
	Decl       *ast.FuncDecl
	Body       *ast.BlockStmt
	File       *File
	Class      *Class // owning class for a method, if resolved
	DocComment string

	identifierReads identifierReadCache
}

func (f *Function) IsMethod() bool { return f.Receiver != "" }

type identifierReadCache struct {
	once  sync.Once
	facts identifierReadFacts
}

func functionIdentifierReadFacts(f *Function) identifierReadFacts {
	cache := &f.identifierReads
	cache.once.Do(func() {
		cache.facts = scanIdentifierReads(f.Body)
	})
	return cache.facts
}

func (f *Function) NodeType() NodeType {
	if f.IsMethod() {
		return TypeMethod
	}
	return TypeFunction
}

// Class is a named struct type plus its associated methods (analog of a PHP
// class). A type defined as `type T struct{...}` becomes a Class; methods with
// receiver T are attached.
type Class struct {
	Name       string
	TypeParams []string
	Line       int // physical line in File.Path
	EndLine    int // physical end line in File.Path
	Exported   bool
	Fields     []*Field
	Methods    []*Function
	File       *File
	Spec       *ast.TypeSpec
	Struct     *ast.StructType
	DocComment string
	// Embeds holds embedded type names (the closest Go analog to parents).
	Embeds []string
}

func (c *Class) NodeType() NodeType { return TypeClass }

// Interface is a named interface type (analog of a PHP interface).
type Interface struct {
	Name       string
	TypeParams []string
	Line       int // physical line in File.Path
	EndLine    int // physical end line in File.Path
	Exported   bool
	Methods    []*Function
	File       *File
	Spec       *ast.TypeSpec
	Iface      *ast.InterfaceType
	DocComment string
	Embeds     []string
}

func (i *Interface) NodeType() NodeType { return TypeInterface }
