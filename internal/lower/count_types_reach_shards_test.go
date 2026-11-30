package lower

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard0(t *testing.T) {
	runCountTypeReachShard(t, 0)
}

// Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard1(t *testing.T) {
	runCountTypeReachShard(t, 1)
}

// Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard2(t *testing.T) {
	runCountTypeReachShard(t, 2)
}

// Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard3(t *testing.T) {
	runCountTypeReachShard(t, 3)
}

// Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard4(t *testing.T) {
	runCountTypeReachShard(t, 4)
}

// Not parallel: countTypeReachCompare reaches every lowering in the package while it's set.
func TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard5(t *testing.T) {
	runCountTypeReachShard(t, 5)
}

// Every program the equality hook's corpus comparison lowers falls in exactly one shard, and every shard has exactly
// one test, read from this file's own wrappers as TestViewWalkShardsCoverEveryProgram reads its, so deleting a wrapper
// or changing the partition can't drop a program or lower one twice. It lowers nothing. Mutant:
// countTypeReachShardPrograms leaving out shard 5's last program, and the program it leaves out falls in no shard.
func TestCountTypeReachShardsCoverEveryProgram(t *testing.T) {
	t.Parallel()
	file, err := parser.ParseFile(token.NewFileSet(), "count_types_reach_shards_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	programs, err := countTypeReachCorpusPrograms()
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) < 3500 {
		t.Fatalf("the corpus comparison's programs shrank to %d", len(programs))
	}
	wrappers := make(map[uint64]int)
	covered := make(map[string]int)
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || !strings.HasPrefix(function.Name.Name, "TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard") {
			continue
		}
		shard := countTypeReachWrapperShard(t, function)
		wrappers[shard]++
		for _, path := range countTypeReachShardPrograms(programs, shard) {
			covered[path]++
		}
	}
	for shard := uint64(0); shard < countTypeReachShardCount; shard++ {
		if wrappers[shard] != 1 {
			t.Errorf("shard %d has %d wrappers, want exactly one", shard, wrappers[shard])
		}
	}
	if len(covered) != len(programs) {
		t.Errorf("the shards cover %d distinct programs, the comparison has %d", len(covered), len(programs))
	}
	for _, path := range programs {
		if covered[path] != 1 {
			t.Errorf("%s falls in %d shards, want exactly one", path, covered[path])
		}
	}
	t.Logf("all %d programs fall in exactly one of %d shard wrappers", len(programs), len(wrappers))
}

// countTypeReachWrapperShard is the shard a wrapper lowers, refusing a wrapper that does anything but call
// runCountTypeReachShard with t and its own name's shard number.
func countTypeReachWrapperShard(t *testing.T, function *ast.FuncDecl) uint64 {
	t.Helper()
	if len(function.Body.List) == 1 {
		if statement, ok := function.Body.List[0].(*ast.ExprStmt); ok {
			if call, ok := statement.X.(*ast.CallExpr); ok && len(call.Args) == 2 {
				name, named := call.Fun.(*ast.Ident)
				receiver, received := call.Args[0].(*ast.Ident)
				literal, numbered := call.Args[1].(*ast.BasicLit)
				if named && name.Name == "runCountTypeReachShard" && received && receiver.Name == "t" && numbered && literal.Kind == token.INT {
					shard, err := strconv.ParseUint(literal.Value, 10, 64)
					if err == nil && shard < countTypeReachShardCount && function.Name.Name == fmt.Sprintf("TestCountTypeReachMatchesTheWholeMatrixOnTheCorpusShard%d", shard) {
						return shard
					}
				}
			}
		}
	}
	t.Fatalf("%s: want runCountTypeReachShard(t, its own shard number) and nothing else", function.Name.Name)
	return 0
}
