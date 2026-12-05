#!/usr/bin/env bash
# Re-run the three journeys' ordinary paths and variations from an empty directory.
# usage: journeys.sh /abs/path/messgo /abs/path/empty-dir
set -u
BIN=${1:?messgo binary}
DIR=${2:?empty directory}
mkdir -p "$DIR" && cd "$DIR" || exit 1
[ -z "$(ls -A)" ] || { echo "directory is not empty" >&2; exit 1; }
printf 'module journeys\n\ngo 1.26\n' > go.mod
file() { mkdir -p "$(dirname "$1")"; cat > "$1"; }
m() { echo "\$ messgo $*" | sed "s|$PWD|\$DIR|g"; "$BIN" "$@" 2>&1 | sed "s|$PWD|\$DIR|g"; echo "exit=${PIPESTATUS[0]}"; }

echo "=== Journey 1: dead-code cleanup, mixed library"
file 'j1/types.go' <<'EOF'
package j1

import (
	"fmt"
	"sort"
	"sync"
)

type store struct {
	mu    sync.Mutex
	items map[key]int
	order []entry
	hook  func(int)
}

type key struct {
	region string
	id     int
}

type entry struct {
	name  string
	score int
}

func (s *store) lockIt()   { s.mu.Lock() }
func (s *store) unlockIt() { s.mu.Unlock() }
func (s *store) emit(v int) {
	if s.hook != nil {
		s.hook(v)
	}
}

type closer interface{ Close() error }

type res struct{ n int }

func (r *res) flush() { r.n = 0; fmt.Println(r.n) }

// anonymous interface assertion
func Flush(v any) {
	if f, ok := v.(interface{ flush() }); ok {
		f.flush()
	}
}

type node struct{ id int }

func (n *node) reset() { n.id = 0; _ = fmt.Sprint(n.id) }

// inline constraint
func ResetAll[T interface{ reset() }](xs []T) {
	for _, x := range xs {
		x.reset()
	}
}

type leaf struct{}

func (leaf) visit() {}

// anonymous interface in a variable type
var Visitors []interface{ visit() }

type shape struct{ side int }

func (s shape) area() int { return s.side * s.side }

func Areas() int {
	fs := map[string]func(shape) int{"a": shape.area}
	return fs["a"](shape{side: 2})
}

type dto struct {
	a, b string
}

type Public struct {
	a, b string
}

func Convert(d dto) Public { return Public(d) }

func Make() dto { return dto{a: "x", b: "y"} }

type ranked []entry

func (r ranked) Len() int           { return len(r) }
func (r ranked) Less(i, j int) bool { return r[i].score < r[j].score }
func (r ranked) Swap(i, j int)      { r[i], r[j] = r[j], r[i] }

func (s *store) Top(v int) {
	s.lockIt()
	defer s.unlockIt()
	s.items[key{region: "a", id: v}]++
	sort.Sort(ranked(s.order))
	for _, e := range s.order {
		fmt.Println(e.name)
	}
	do := s.emit
	do(v)
}

func Run(ch chan entry, done chan struct{}) (total int) {
	acc := []*entry{{"a", 1}}
	for {
		select {
		case e := <-ch:
			total += e.score
		case <-done:
			for _, p := range acc {
				total += p.score
			}
			return
		}
	}
}

func Anon() int {
	rows := []struct {
		k key
		v int
	}{{key{"a", 1}, 2}}
	n := 0
	for _, r := range rows {
		n += r.v + r.k.id
	}
	return n
}

func Closures(limit int) func() int {
	count := 0
	step := 1
	return func() int {
		if count < limit {
			count += step
		}
		return count
	}
}

func Switcher(v any) string {
	switch t := v.(type) {
	case int:
		return fmt.Sprint(t)
	default:
		return ""
	}
}

func Labels(n int) (out int) {
	size := 4
	var arr [4]int
	const width = 2
	type pair [width]int
	var p pair
	idx := 0
	arr[idx] = n
	out = arr[size-4] + p[0]
	return
}

func Generic[S ~[]E, E any](s S, zero E) E {
	var tmp E = zero
	if len(s) > 0 {
		return s[0]
	}
	return tmp
}
EOF
go vet ./j1; echo "vet exit=$?"
m ./j1 text unusedcode

echo "=== Journey 2: design ruleset"
file 'j2/main.go' <<'EOF'
package main

import (
	"errors"
	"fmt"
	l "log"
	"os"
	"runtime/debug"
	"strings"
)

var errBoom = errors.New("boom")

var counter int

var registry = map[string]int{}

var (
	cache [4]int
	hits  = &struct{ n int }{}
)

type svc struct{ name string }

func (s *svc) Quit(code int) {
	if code > 0 {
		os.Exit(code)
	}
	l.Fatalf("x %d", code)
}

func work() error { return errBoom }

func Check() {
	if err := work(); err != nil {
	}
	if err := work(); err != nil {
		// intentionally ignored
	}
	err := work()
	if nil != err {
	}
	if (err != nil) {
	}
	if err != nil && counter > 0 {
	}
	if err == nil {
	} else {
	}
	switch {
	case err != nil:
	}
	if e := work(); e != nil {
		;
	}
}

func Loop(xs []int, s string) {
	for i := 0; i < len(xs); i++ {
		counter++
	}
	for i := 0; len(strings.Fields(s)) > i; i++ {
	}
	for i := 0; i < cap(xs); i++ {
	}
	n := len(xs)
	for i := 0; i < n; i++ {
	}
	for len(xs) > 0 {
		xs = xs[1:]
	}
}

func Dbg() {
	print("a")
	println("b")
	debug.PrintStack()
	fmt.Printf("%v\n", registry)
	func() { println("closure") }()
	defer println("deferred")
	go print("go")
}

func Mutate() {
	registry["a"] = 1
	cache[0]++
	hits.n++
	goto done
done:
}

var Handler = func() {
	os.Exit(3)
}

func init() {
	println("init")
}

func main() {
	Check()
}
EOF
file 'j2b/exitshadow/main.go' <<'EOF'
package main

import "fmt"

type fake struct{}

func (fake) Exit(int) { fmt.Println("not exiting") }

func main() {
	os := fake{}
	os.Exit(1)
}
EOF
file 'j2b/glob/main.go' <<'EOF'
package main

import "fmt"

var total = 10

var mode = "x"

type cfg struct{ total int }

func bump(total int) int {
	total++
	return total
}

func main() {
	mode := "y"
	mode = "z"
	c := cfg{}
	c.total = 3
	{
		total := 0
		total += 1
		fmt.Println(total)
	}
	fmt.Println(total, mode, c, bump(1))
}
EOF
file 'j2b/lit/main.go' <<'EOF'
package main

import "os"

var onFail = func() {
	println("debug")
	os.Exit(3)
}

func main() { onFail() }
EOF
file 'j2b/nilptr/main.go' <<'EOF'
package main

type node struct{ next *node }

func main() {
	n := &node{}
	if n.next != nil {
	}
}
EOF
file 'j2b/shadowfn/main.go' <<'EOF'
package main

import "fmt"

func print(s string) { fmt.Println("report:", s) }

func main() {
	print("totals")
}
EOF
file 'j2b/shadowlocal/main.go' <<'EOF'
package main

import "fmt"

func render(println func(string), xs []int) {
	println("row")
	len := func() int { return 2 }
	for i := 0; i < len(); i++ {
		fmt.Println(i, xs)
	}
}

func main() { render(func(s string) { fmt.Println(s) }, nil) }
EOF
file 'methods/main.go' <<'EOF'
package main

import (
	"fmt"
	"log"
)

type doc struct{}

func (doc) Print() { fmt.Println("doc") }

func main() {
	var d doc
	d.Print()
	log.Println("x")
}
EOF
file 'fatal/f.go' <<'EOF'
package f

import (
	"log"
	"runtime/debug"
)

func F() {
	debug.PrintStack()
	log.Fatalf("x")
}
EOF
file 'j2d/main.go' <<'EOF'
package main

import (
	"bytes"
	"fmt"
	"strings"
	"time"
)

var ErrX = fmt.Errorf("x")

type hub struct {
	a bytes.Buffer
	b strings.Builder
	c time.Time
	n int
	m string
}

func (h *hub) A() int       { h.n++; return h.n }
func (h *hub) B(d time.Duration) { h.m += d.String() }

func Print(v any) { fmt.Println(v) }

func main() { Print(&hub{}) }
EOF
file 'j2d/p.xml' <<'EOF'
<ruleset name="p">
  <rule ref="design/CouplingBetweenObjects"><properties><property name="maximum" value="3"/></properties></rule>
  <rule ref="design/LackOfCohesionOfMethods"><properties><property name="maximum" value="1"/></properties></rule>
  <rule ref="design/DevelopmentCodeFragment"><properties><property name="unwanted-functions" value="fmt.Println"/></properties></rule>
  <rule ref="design/GlobalVariable"><properties><property name="report-immutable" value="true"/></properties></rule>
</ruleset>
EOF
go vet ./j2 ./j2b/... ./methods ./fatal ./j2d; echo "vet exit=$?"
m ./j2 text design
m ./j2 text go
for n in exitshadow glob lit nilptr shadowfn shadowlocal; do m ./j2b/$n text design; done
m ./methods text go
m ./fatal text design
m ./j2d text j2d/p.xml
m ./j2d text j2d/p.xml --only DevelopmentCodeFragment
m ./j2d text j2d/p.xml --disable DevelopmentCodeFragment,GlobalVariable

echo "=== Journey 3: team policy and CI reports"
mkdir -p j3 && cd j3 || exit 1
printf 'module j3\n\ngo 1.26\n' > go.mod
file 'my pkg/a #1.go' <<'EOF'
package mypkg

func A() { println("x") }
EOF
file 'gen/g.go' <<'EOF'
package gen

func G() { println("g") }
EOF
file 'pkg/b.go' <<'EOF'
package pkg

func B() { println("b") }
EOF
file 'pkg/bad.go' <<'EOF'
package pkg

func (
EOF
file 'p.xml' <<'EOF'
<ruleset name="team">
  <exclude-pattern>gen/*</exclude-pattern>
  <rule ref="rulesets/design.xml/DevelopmentCodeFragment"><priority>4</priority></rule>
</ruleset>
EOF
m . text p.xml
m .,pkg text p.xml
m . text p.xml --minimumpriority 3
m . text p.xml --minimumpriority 1
m pkg/b.go text p.xml --minimumpriority 1
m --exclude bad . text p.xml
m . text p.xml --exclude=gen,bad
m . text p.xml --maximumpriority=4
m gen/g.go text p.xml
m "$PWD/pkg/b.go" text p.xml
m pkg, text p.xml --ignore-errors-on-exit
m . text p.xml --reportfile pkg
m . text p.xml --reportfile /dev/null
m missing text p.xml
for fmt in github gitlab checkstyle sarif; do m . $fmt p.xml; done
"$BIN" . sarif p.xml > ../j3.sarif; echo "saved ../j3.sarif exit=$?"
