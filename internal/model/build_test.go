package model

import (
	"slices"
	"testing"
)

const sampleSrc = `package sample

// Greeter greets.
type Greeter struct {
	Name    string
	private int
	Embedded
}

type Embedded struct{}

// Speaker speaks.
type Speaker interface {
	Embedded
	Say(msg string) (string, error)
}

func Free(a int, b string) bool { return true }

// Hello greets by name.
func (g *Greeter) Hello(loud bool) string { return g.Name }

func (g Greeter) value() {}
`

func parseSample(t *testing.T) *File {
	t.Helper()
	f, err := ParseSource("sample.go", []byte(sampleSrc))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	return f
}

func TestParseSourceErrorsOnInvalidGo(t *testing.T) {
	if _, err := ParseSource("bad.go", []byte("package p\nfunc (")); err == nil {
		t.Fatal("expected parse error for invalid source, got nil")
	}
}

func TestParsePackageAndClasses(t *testing.T) {
	f := parseSample(t)
	if f.Package != "sample" {
		t.Errorf("Package = %q, want %q", f.Package, "sample")
	}
	if len(f.Classes) != 2 {
		t.Fatalf("Classes = %d, want 2", len(f.Classes))
	}
	greeter := findGreeter(t, f)
	if !greeter.Exported {
		t.Error("Greeter should be exported")
	}
	if greeter.DocComment == "" {
		t.Error("Greeter should carry its doc comment")
	}
	assertSpan(t, "Greeter", greeter.Line, greeter.EndLine, greeter.File, 4, 8, f)
}

func TestParseFieldsAndEmbeds(t *testing.T) {
	f := parseSample(t)
	greeter := findGreeter(t, f)
	if len(greeter.Fields) != 3 {
		t.Fatalf("Fields = %d, want 3", len(greeter.Fields))
	}
	byName := map[string]*Field{}
	for _, fld := range greeter.Fields {
		byName[fld.Name] = fld
	}
	assertFieldMeta(t, byName["Name"], "string", true, 5, true)
	assertFieldMeta(t, byName["private"], "int", false, 6, true)
	assertFieldMeta(t, byName["Embedded"], "Embedded", true, 7, false)
	if len(greeter.Embeds) != 1 || greeter.Embeds[0] != "Embedded" {
		t.Errorf("Embeds = %v, want [Embedded]", greeter.Embeds)
	}
}

func TestParseInterfaceMethods(t *testing.T) {
	f := parseSample(t)
	if len(f.Interfaces) != 1 {
		t.Fatalf("Interfaces = %d, want 1", len(f.Interfaces))
	}
	iface := f.Interfaces[0]
	if iface.Name != "Speaker" {
		t.Errorf("interface name = %q, want Speaker", iface.Name)
	}
	assertSpan(t, "Speaker", iface.Line, iface.EndLine, iface.File, 13, 16, f)
	if len(iface.Methods) != 1 || iface.Methods[0].Name != "Say" {
		t.Fatalf("interface methods = %+v, want one Say method", iface.Methods)
	}
	say := iface.Methods[0]
	if !say.IsMethod() || say.NodeType() != TypeMethod {
		t.Errorf("Say isMethod=%v NodeType=%q", say.IsMethod(), say.NodeType())
	}
	assertSpan(t, "Say", say.Line, say.EndLine, say.File, 15, 15, f)
	if len(say.Params) != 1 || len(say.Results) != 2 {
		t.Fatalf("Say params=%d results=%d", len(say.Params), len(say.Results))
	}
	assertParamMeta(t, say.Params[0], "string", 15, true)
	assertParamMeta(t, say.Results[0], "string", 15, false)
	assertParamMeta(t, say.Results[1], "error", 15, false)
	if len(iface.Embeds) != 1 || iface.Embeds[0] != "Embedded" {
		t.Errorf("interface Embeds = %v, want [Embedded]", iface.Embeds)
	}
}

func TestExprStringPreservesArrayLenAndChanDir(t *testing.T) {
	f, err := ParseSource("types.go", []byte(`package sample
func f(a [3]int, b []int, c <-chan int, d chan<- int, e chan int) {}
`))
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(f.Functions[0].Params))
	for i, p := range f.Functions[0].Params {
		got[i] = p.Type
	}
	want := []string{"[3]int", "[]int", "<-chan int", "chan<- int", "chan int"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("param %d type = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParseFreeFunction(t *testing.T) {
	f := parseSample(t)
	if len(f.Functions) != 1 || f.Functions[0].Name != "Free" {
		t.Fatalf("free Functions = %+v, want one Free", f.Functions)
	}
	free := f.Functions[0]
	if free.IsMethod() || free.NodeType() != TypeFunction {
		t.Errorf("Free isMethod=%v NodeType=%q", free.IsMethod(), free.NodeType())
	}
	if len(free.Params) != 2 || len(free.Results) != 1 {
		t.Fatalf("Free signature params=%d results=%d", len(free.Params), len(free.Results))
	}
	assertSpan(t, "Free", free.Line, free.EndLine, free.File, 18, 18, f)
	assertParamMeta(t, free.Params[0], "int", 18, true)
	assertParamMeta(t, free.Params[1], "string", 18, true)
	assertParamMeta(t, free.Results[0], "bool", 18, false)
}

// findGreeter returns the Greeter class parsed from the sample source.
func findGreeter(t *testing.T, f *File) *Class {
	t.Helper()
	for _, c := range f.Classes {
		if c.Name == "Greeter" {
			return c
		}
	}
	t.Fatal("Greeter class not found")
	return nil
}

func TestParseGreeterMethods(t *testing.T) {
	f := parseSample(t)
	greeter := findGreeter(t, f)
	if len(greeter.Methods) != 2 {
		t.Fatalf("Greeter methods = %d, want 2", len(greeter.Methods))
	}
	var hello *Function
	for _, m := range greeter.Methods {
		if m.Name == "Hello" {
			hello = m
		}
	}
	if hello == nil {
		t.Fatal("Hello method not found")
	}
	assertSpan(t, "Hello", hello.Line, hello.EndLine, hello.File, 21, 21, f)
	if !hello.IsMethod() || hello.Receiver != "Greeter" || hello.RecvName != "g" || hello.NodeType() != TypeMethod {
		t.Errorf("Hello isMethod=%v Recv=%q RecvName=%q NodeType=%q", hello.IsMethod(), hello.Receiver, hello.RecvName, hello.NodeType())
	}
	if hello.Class != greeter {
		t.Error("Hello.Class should point back to its Greeter class")
	}
}

func assertSpan(t *testing.T, name string, line, endLine int, file *File, wantLine, wantEnd int, wantFile *File) {
	t.Helper()
	if line != wantLine || endLine != wantEnd || file != wantFile {
		t.Errorf("%s span = line %d end %d file %v, want %d/%d/%v", name, line, endLine, file, wantLine, wantEnd, wantFile)
	}
}

func assertFieldMeta(t *testing.T, fld *Field, wantType string, wantExported bool, wantLine int, wantIdent bool) {
	t.Helper()
	if fld == nil {
		t.Fatal("field is nil")
	}
	if fld.TypeExpr == nil {
		t.Errorf("field %s has no TypeExpr", fld.Name)
	}
	if fld.Type != wantType || fld.Exported != wantExported || fld.Line != wantLine || (fld.Ident != nil) != wantIdent {
		t.Errorf("field %s meta = %+v", fld.Name, fld)
	}
}

func assertParamMeta(t *testing.T, p *Parameter, wantType string, wantLine int, wantIdent bool) {
	t.Helper()
	if p == nil {
		t.Fatal("param is nil")
	}
	if p.Type != wantType || p.Line != wantLine || p.Field == nil || (p.Ident != nil) != wantIdent {
		t.Errorf("param %s meta = %+v", p.Name, p)
	}
}

func TestParseAllFuncsIncludesFunctionsAndMethods(t *testing.T) {
	f := parseSample(t)
	if len(f.AllFuncs) != 3 {
		t.Errorf("AllFuncs = %d, want 3 (Free, Hello, value)", len(f.AllFuncs))
	}
}

func TestExprStringRendersCommonTypes(t *testing.T) {
	src := `package p
func f(a *int, b []string, c map[string]int, e chan int, d ...bool) {}
`
	f, err := ParseSource("x.go", []byte(src))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	params := f.Functions[0].Params
	want := []string{"*int", "[]string", "map[string]int", "chan int", "...bool"}
	if len(params) != len(want) {
		t.Fatalf("params = %d, want %d", len(params), len(want))
	}
	for i, w := range want {
		if params[i].Type != w {
			t.Errorf("param %d type = %q, want %q", i, params[i].Type, w)
		}
	}
}

func TestParseCrossPackageEmbeds(t *testing.T) {
	src := `package p

import "sync"
import "other/pkg"

type Local struct{}
type LocalGen[T any] struct{}

type Host struct {
	Local
	*Local
	LocalGen[int]
	*LocalGen[string]
	sync.Mutex
	*sync.Mutex
	pkg.Bar[int]
	*pkg.Bar[int, string]
}
`
	f, err := ParseSource("x.go", []byte(src))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	var host *Class
	for _, c := range f.Classes {
		if c.Name == "Host" {
			host = c
			break
		}
	}
	if host == nil {
		t.Fatal("Host class not found")
	}

	wantEmbeds := []string{
		"Local",
		"Local",
		"LocalGen",
		"LocalGen",
		"sync.Mutex",
		"sync.Mutex",
		"pkg.Bar",
		"pkg.Bar",
	}
	if !slices.Equal(host.Embeds, wantEmbeds) {
		t.Errorf("host.Embeds = %v, want %v", host.Embeds, wantEmbeds)
	}

	wantFieldNames := []string{
		"Local",
		"Local",
		"LocalGen",
		"LocalGen",
		"Mutex",
		"Mutex",
		"Bar",
		"Bar",
	}
	var gotFieldNames []string
	for _, f := range host.Fields {
		gotFieldNames = append(gotFieldNames, f.Name)
	}
	if !slices.Equal(gotFieldNames, wantFieldNames) {
		t.Errorf("host.Fields = %v, want %v", gotFieldNames, wantFieldNames)
	}
}

func TestAliasReceiverMethodAttachesToAliasedType(t *testing.T) {
	src := "package p\ntype original struct{}\ntype alias = original\nfunc (alias) m() {}\n"
	f, err := ParseSource("alias.go", []byte(src))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	if len(f.Classes) != 1 || f.Classes[0].Name != "original" {
		t.Fatalf("Classes = %v, want [original]", f.Classes)
	}
	c := f.Classes[0]
	if len(c.Methods) != 1 || c.Methods[0].Name != "m" {
		t.Fatalf("original.Methods = %v, want [m]", c.Methods)
	}
	if c.Methods[0].Class != c {
		t.Fatalf("m.Class = %v, want original", c.Methods[0].Class)
	}
}

func TestAliasToStructLiteralStillDeclaresClass(t *testing.T) {
	f, err := ParseSource("alias.go", []byte("package p\ntype T = struct{ A int }\n"))
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	if len(f.Classes) != 1 || f.Classes[0].Name != "T" {
		t.Fatalf("Classes = %v, want [T]", f.Classes)
	}
}

func TestParenthesizedReceiverAttachesToClass(t *testing.T) {
	cases := map[string]string{
		"paren value":       "type Widget struct{}\nfunc (w (Widget)) M() {}\n",
		"paren pointer":     "type Widget struct{}\nfunc (w (*Widget)) M() {}\n",
		"pointer to paren":  "type Widget struct{}\nfunc (w *(Widget)) M() {}\n",
		"nested parens":     "type Widget struct{}\nfunc (w ((*(Widget)))) M() {}\n",
		"paren generic":     "type Widget[T any] struct{}\nfunc (w (*Widget[T])) M() {}\n",
		"paren generic two": "type Widget[K, V any] struct{}\nfunc (w (Widget[K, V])) M() {}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := ParseSource("paren.go", []byte("package p\n"+body))
			if err != nil {
				t.Fatalf("ParseSource: %v", err)
			}
			if len(f.Classes) != 1 {
				t.Fatalf("Classes = %v, want [Widget]", f.Classes)
			}
			c := f.Classes[0]
			if len(c.Methods) != 1 {
				t.Fatalf("Widget.Methods = %v, want [M]", c.Methods)
			}
			m := c.Methods[0]
			if m.Receiver != "Widget" || !m.IsMethod() || m.Class != c {
				t.Fatalf("M: Receiver=%q IsMethod=%v Class=%v, want Widget/true/Widget", m.Receiver, m.IsMethod(), m.Class)
			}
		})
	}
}

func TestParenthesizedTypeSpecDeclaresClassAndInterface(t *testing.T) {
	cases := map[string]string{
		"single parens": "type S (struct {\n\tA int\n})\ntype I (interface {\n\tM()\n})\n",
		"nested parens": "type S ((struct {\n\tA int\n}))\ntype I (((interface {\n\tM()\n})))\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			f, err := ParseSource("paren.go", []byte("package p\n"+body+"func (s S) Run() {}\n"))
			if err != nil {
				t.Fatalf("ParseSource: %v", err)
			}
			if len(f.Classes) != 1 || f.Classes[0].Name != "S" {
				t.Fatalf("Classes = %v, want [S]", f.Classes)
			}
			c := f.Classes[0]
			if len(c.Fields) != 1 || c.Fields[0].Name != "A" {
				t.Fatalf("S.Fields = %v, want [A]", c.Fields)
			}
			if len(c.Methods) != 1 || c.Methods[0].Class != c {
				t.Fatalf("S.Methods = %v, want [Run] attached to S", c.Methods)
			}
			if len(f.Interfaces) != 1 || f.Interfaces[0].Name != "I" {
				t.Fatalf("Interfaces = %v, want [I]", f.Interfaces)
			}
			if ms := f.Interfaces[0].Methods; len(ms) != 1 || ms[0].Name != "M" {
				t.Fatalf("I.Methods = %v, want [M]", ms)
			}
		})
	}
}

func TestNestedInterfacesCollectedForNonTopLevel(t *testing.T) {
	f, err := ParseSource("fixture.go", []byte("package fixture\n"+
		"type res struct{}\n"+
		"func (res) flush() {}\n"+
		"func Run(v any) { if f, ok := v.(interface{ flush() }); ok { f.flush() } }\n"+
		"type holder struct { f interface{ flush() } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Interfaces) != 0 {
		t.Fatalf("Interfaces = %d, want 0 (named top-level only)", len(f.Interfaces))
	}
	if len(f.NestedInterfaces) != 2 {
		t.Fatalf("NestedInterfaces = %d, want 2", len(f.NestedInterfaces))
	}
	for _, fn := range f.AllFuncs {
		if fn.Name == "flush" && !f.InterfaceMethodSatisfied(fn) {
			t.Errorf("InterfaceMethodSatisfied(flush) = false, want true via nested interfaces")
		}
	}
}

func parseNestedMetadataFixture(t *testing.T) *File {
	t.Helper()
	src := "package fixture\n" +
		"type Top interface{ top() }\n" +
		"type Pair struct{ X int }\n" +
		"func Run(v any) {\n" +
		"\ttype local struct{}\n" +
		"\t_ = local{}\n" +
		"\ttype Flusher[T any] interface{ flush(T) }\n" +
		"\ttype cache interface{ reset() }\n" +
		"\tif f, ok := v.(interface{ flush() }); ok { f.flush() }\n" +
		"\t_ = Flusher[int](nil)\n" +
		"\t_ = cache(nil)\n" +
		"}\n"
	f, err := ParseSource("fixture.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func nestedByName(f *File) map[string]*Interface {
	byName := map[string]*Interface{}
	for _, i := range f.NestedInterfaces {
		byName[i.Name] = i
	}
	return byName
}

func TestNestedInterfacesTopLevelExclusion(t *testing.T) {
	f := parseNestedMetadataFixture(t)
	if len(f.Interfaces) != 1 || f.Interfaces[0].Name != "Top" {
		t.Fatalf("Interfaces = %+v, want only Top", f.Interfaces)
	}
	if len(f.NestedInterfaces) != 3 {
		t.Fatalf("NestedInterfaces = %+v, want Flusher, cache and the anonymous assertion only", f.NestedInterfaces)
	}
	for _, i := range f.NestedInterfaces {
		if i.Iface == nil || i.File != f || i.Iface == f.Interfaces[0].Iface {
			t.Errorf("NestedInterfaces[%q] Iface/File = %v/%v, want non-nil/%v and not Top's", i.Name, i.Iface, i.File, f)
		}
	}
	for _, bad := range []string{"Top", "Pair", "local"} {
		if _, ok := nestedByName(f)[bad]; ok {
			t.Errorf("NestedInterfaces contains top-level/non-interface TypeSpec %q", bad)
		}
	}
}

func TestNestedInterfacesLocalMetadata(t *testing.T) {
	byName := nestedByName(parseNestedMetadataFixture(t))
	flusher := byName["Flusher"]
	if flusher == nil || !flusher.Exported || flusher.Spec == nil {
		t.Fatalf("Flusher = %+v, want exported with Spec", flusher)
	}
	if len(flusher.TypeParams) != 1 || flusher.TypeParams[0] != "T" || flusher.Line != 7 || flusher.EndLine != 7 {
		t.Errorf("Flusher TypeParams/lines = %v %d-%d, want [T] 7-7", flusher.TypeParams, flusher.Line, flusher.EndLine)
	}
	cache := byName["cache"]
	if cache == nil || cache.Exported || cache.Spec == nil || cache.Line != 8 || cache.EndLine != 8 {
		t.Errorf("cache = %+v, want unexported, Spec set, lines 8-8", cache)
	}
}

func TestNestedInterfacesAnonymousMetadata(t *testing.T) {
	anon := nestedByName(parseNestedMetadataFixture(t))[""]
	if anon == nil || anon.Spec != nil || anon.Line != 9 || anon.EndLine != 9 {
		t.Fatalf("anonymous = %+v, want Spec nil, lines 9-9", anon)
	}
	if len(anon.Methods) != 1 || anon.Methods[0].Name != "flush" {
		t.Errorf("anonymous Methods = %+v, want [flush]", anon.Methods)
	}
}

func TestNestedInterfaceFunctionLocalNamed(t *testing.T) {
	f, err := ParseSource("fixture.go", []byte("package fixture\n"+
		"type res struct{}\n"+
		"func (res) flush() {}\n"+
		"func Run() { type flusher interface{ flush() }; var f flusher = res{}; f.flush() }\n"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, i := range f.NestedInterfaces {
		if i.Name == "flusher" && len(i.Methods) == 1 && i.Methods[0].Name == "flush" {
			found = true
		}
	}
	if !found {
		t.Fatalf("NestedInterfaces = %+v, want function-local flusher with flush", f.NestedInterfaces)
	}
}
