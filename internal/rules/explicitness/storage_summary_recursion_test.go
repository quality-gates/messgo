package explicitness

import (
	"go/ast"
	"testing"

	"github.com/quality-gates/messgo/internal/model"
)

func TestRecursiveCallRechecksEarlierEdges(t *testing.T) {
	a := &model.Function{Body: &ast.BlockStmt{}}
	b := &model.Function{Body: &ast.BlockStmt{}}
	leaf := &model.Function{Body: &ast.BlockStmt{}}
	cache := new(storageSummaryCache).forFile(&model.File{})
	call := func(from, to *model.Function) bool {
		cache.current = &storageSummary{fn: from}
		return cache.recursiveCall(to)
	}
	if call(a, b) || call(a, b) {
		t.Fatal("repeating a call alone must not create a cycle")
	}
	if !call(b, a) || call(a, leaf) || !call(a, b) {
		t.Fatal("only the calls between a and b should be recursive")
	}
}
