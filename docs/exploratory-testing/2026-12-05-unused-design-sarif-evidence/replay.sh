#!/usr/bin/env bash
# Rebuild every confirmed finding from an empty directory.
# usage: replay.sh /abs/path/messgo /abs/path/empty-dir [sarif-schema-2.1.0.json]
# Needs go and uv (uv fetches jsonschema for the SARIF check).
set -u
BIN=${1:?messgo binary}
DIR=${2:?empty directory}
SCHEMA=${3:-}
HERE=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$DIR" && cd "$DIR" || exit 1
[ -z "$(ls -A)" ] || { echo "directory is not empty" >&2; exit 1; }
printf 'module replay\n\ngo 1.26\n' > go.mod

file() { mkdir -p "$(dirname "$1")"; cat > "$1"; }
case_run() { # dir ruleset
	echo "--- $1"
	go vet "./$1" 2>&1; echo "vet exit=$?"
	go run "./$1" 2>&1 | sed -E 's/^[0-9]{4}\/[0-9/]+ [0-9:]+ //'
	"$BIN" "./$1" text "$2"; echo "messgo $2 exit=$?"
}
delete_run() { # dir perl-program
	rm -rf "del/$1"; mkdir -p del; cp -R "$1" "del/$1"
	perl -0pi -e "$2" "del/$1/main.go"
	# keep the fmt import in use when the deleted method held its only call
	printf '\nvar _ = fmt.Sprint\n' >> "del/$1/main.go"
	echo "--- $1 with the reported declaration deleted"
	go run "./del/$1" 2>&1; echo "go run exit=$?"
}

echo "=== Bug 1: interfaces that are not top-level named types"
file assert/main.go <<'EOF'
package main

import "fmt"

type res struct{}

func (res) flush() { fmt.Println("flushed") }

func run(v any) {
	if f, ok := v.(interface{ flush() }); ok {
		f.flush()
		return
	}
	fmt.Println("not flushable")
}

func main() { run(res{}) }
EOF
file typeswitch/main.go <<'EOF'
package main

import "fmt"

type res struct{}

func (res) flush() { fmt.Println("flushed") }

func main() {
	var v any = res{}
	switch f := v.(type) {
	case interface{ flush() }:
		f.flush()
	}
}
EOF
file constraint/main.go <<'EOF'
package main

import "fmt"

type node struct{}

func (node) reset() { fmt.Println("reset") }

func resetAll[T interface{ reset() }](xs ...T) {
	for _, x := range xs {
		x.reset()
	}
}

func main() { resetAll(node{}) }
EOF
file literal/main.go <<'EOF'
package main

import "fmt"

type leaf struct{}

func (leaf) visit() { fmt.Println("visit") }

func main() {
	for _, v := range []interface{ visit() }{leaf{}} {
		v.visit()
	}
}
EOF
file structfield/main.go <<'EOF'
package main

import "fmt"

type res struct{}

func (res) flush() { fmt.Println("flushed") }

type holder struct {
	f interface{ flush() }
}

func main() {
	h := holder{f: res{}}
	h.f.flush()
}
EOF
file localiface/main.go <<'EOF'
package main

import "fmt"

type res struct{}

func (res) flush() { fmt.Println("flushed") }

func main() {
	type flusher interface{ flush() }
	var f flusher = res{}
	f.flush()
}
EOF
file toplevel/main.go <<'EOF'
package main

import "fmt"

type flusher interface{ flush() }

type res struct{}

func (res) flush() { fmt.Println("flushed") }

func main() {
	var f flusher = res{}
	f.flush()
}
EOF
for c in assert typeswitch constraint literal structfield localiface; do case_run $c unusedcode; done
echo "--- control: top-level named interface"; case_run toplevel unusedcode
case_run assert go
for c in assert typeswitch constraint literal structfield localiface; do delete_run $c 's/^func \(\w+\) (flush|reset|visit)\(\).*\n//m'; done

echo "=== Bug 2: members used through a pointer conversion"
file ptrfield/main.go <<'EOF'
package main

import "fmt"

type view struct{ code int }

type wire struct{ code int }

func main() {
	fmt.Println((*view)(&wire{}).code)
}
EOF
file ptrmethod/main.go <<'EOF'
package main

import "fmt"

type view struct{}

func (*view) show() { fmt.Println("show") }

type wire struct{}

func main() {
	v := (*view)(&wire{})
	v.show()
}
EOF
file ptrnil/main.go <<'EOF'
package main

import "fmt"

type view struct{ code int }

func main() {
	v := (*view)(nil)
	if v != nil {
		fmt.Println(v.code)
	}
}
EOF
file ptrparam/main.go <<'EOF'
package main

import "fmt"

type view struct{ code int }

type wire view

func main() {
	var w wire
	v := (*view)(&w)
	fmt.Println(v.code)
}
EOF
file ptrcontrol/main.go <<'EOF'
package main

import "fmt"

type view struct{ code int }

func main() {
	v := &view{}
	fmt.Println(v.code)
}
EOF
for c in ptrfield ptrmethod ptrnil ptrparam; do case_run $c unusedcode; done
echo "--- control: no conversion"; case_run ptrcontrol unusedcode
delete_run ptrmethod 's/^func \(\*view\) show.*\n//m'
delete_run ptrfield 's/type view struct\{ code int \}/type view struct{}/'

echo "=== Bug 3: fields required by a struct conversion"
file convert/main.go <<'EOF'
package main

import "fmt"

type dto struct {
	a, b string
}

type View struct {
	a, b string
}

func render(v View) { fmt.Printf("%q %q\n", v.a, v.b) }

func main() {
	var d dto
	render(View(d))
}
EOF
case_run convert unusedcode
case_run convert go
delete_run convert 's/type dto struct \{\n\ta, b string\n\}/type dto struct{}/'

echo "=== Bug 4: DevelopmentCodeFragment ignores identifier case"
file userfunc/main.go <<'EOF'
package main

import "os"

func Print(s string) { _, _ = os.Stdout.WriteString(s + "\n") }

func Println(s string) { Print(s) }

func main() { Println("invoice") }
EOF
file dotimport/main.go <<'EOF'
package main

import . "fmt"

func main() { Println("x") }
EOF
file qualified/main.go <<'EOF'
package main

import "fmt"

func main() { fmt.Println("x") }
EOF
case_run userfunc go
case_run dotimport go
echo "--- control: qualified fmt.Println"; case_run qualified go

echo "=== Bug 5: SARIF artifactLocation.uri is not percent-encoded"
mkdir -p sarif && cd sarif || exit 1
printf 'module sarif\n\ngo 1.26\n' > go.mod
file "my pkg/a#1.go" <<'EOF'
package p

func A() { println("x") }
EOF
file "100%/b.go" <<'EOF'
package q

func B() { println("x") }
EOF
"$BIN" . sarif go > ../report.sarif; echo "messgo exit=$?"
uv run --no-project --with 'jsonschema[format-nongpl]' python -I "$HERE/uri_check.py" ../report.sarif "$PWD"
if [ -n "$SCHEMA" ]; then
	echo "--- validation with the validator for the schema's declared draft"
	uv run --no-project --with 'jsonschema[format-nongpl]' python -I "$HERE/validate_sarif.py" "$SCHEMA" ../report.sarif
fi
