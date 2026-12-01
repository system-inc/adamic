package lower

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// findCyclesBoundaryBehind is the why of graphAdoptionBoundary's pair and NodeArray stops, which stay first-only
// behind the boundary's other stops (#wavembw wall 13, head 5 -2).
const findCyclesBoundaryBehind = "judged only past every other boundary stop, as in any other lowering: gathering it would ask IsTypeAssignableTo of every site against every selected graph type, which on tsc has never run in a first link and could spend the checker's relation budget inside findCycles"

// findCyclesFirstOnly is each stop findCycles' gathered run reaches that stays at its first finding on purpose, with
// why: a judgment by its name, or an exit of a judgment that gathers by the judgment's name and the head of the
// outermost if around the return, as the source spells it.
var findCyclesFirstOnly = []struct{ judgment, why string }{
	{"graphAdoptionBoundary: if site := f.unplannedPair(); site != nil", findCyclesBoundaryBehind},
	{"graphAdoptionBoundary: if site := f.unplannedNodeArray(); site != nil", findCyclesBoundaryBehind},
	{"graphAdoptionBoundary: if decodes", "the boundary's decodeJson stop is one for the whole program, at the first decode lowering met, since its IR keeps no site of its own, as the dynamic-shape stop, which gathers, is one; a run again meets it again, counted by wall 12 A's repeat rule (#wavembw wall 13, head 5 -2)"},
	{"nodeProcessStorageABI", "one stop for the whole program, at its first module, whatever performance host slot is written or called outside the string ABI: on tsc it's corePublic.ts:3:1 in every run, counted a repeat (J-p01sdpn)"},
	{"nodeFSDirectoryClosureABI", "its stop names the node:fs host function a call may reach, never the call, so every call to one host is one stop; it has never stopped on tsc's first link (J-p01sdpn)"},
	{"relationOverflowStop", "the checker's relation budget spent, one stop for the whole program, which firstLinkPass abandons on before placing it (stopWhereProgram)"},
}

// findCyclesGatheringJudgments are judgments the walk must reach, each in the gathering form, or it proves nothing.
var findCyclesGatheringJudgments = []string{"checkViewArrays", "graphAdoptionBoundary", "graphFlows", "judgeCheckedViewReads", "judgeRecordSlots", "slotsOf", "unemittableCheckedViewRead", "viewPairGuard"}

// A judgment findCycles' gathered run calls that stops at its first finding makes findCycles run once for each of
// its findings, a wall on tsc's first link four times over: walls 7, 9 and 13, and wall 15, whose judgeCheckedViewReads
// trapped one unit a run for fourteen runs (J-p01sdpn). So every judgment of that run takes the gathering form, or
// is named in findCyclesFirstOnly with why (#wavembw wall 15, Compiler's ruling).
//
// The judgments are read from the package's AST: every function a stop edge reaches from findCycles, transitively.
// A stop edge is a call whose result becomes the caller's stop: a call of a function that gives an error, a NotYet
// or a Refused, returned whole, handed to the finder's stop, or bound to a name the caller returns or hands to the
// finder's stop (if err := judge(); err != nil && f.stop(err, true) { return err }); and a field the caller returns
// or hands to the finder's stop, f.recordStop, reaches every function that writes it. A call is a function of the
// package by its name alone, never a local closure's, and the finder's stop and notYet, which only make or take a
// stop, are no judgments.
//
// A judgment takes the gathering form when it holds a firstLinkFindings (viewPairGuard, checkViewArrays,
// judgeCheckedViewReads), reads the run's gathered findings, f.gathered (slotsOf, judgeRecordSlots), or hands its
// stops to the finder's stop (findCycles, graphTypes). One that makes no stop of its own passes its callees' on
// (checkLazyViewReads). Any other is first-only. A judgment that gathers can still return a stop it made, in its own
// body, under no if that reads whether the run gathers (gather, gathered, firstLinkTraps, the finder's stop, or a
// closure of its own that reads one): that exit is first-only, named by its judgment and the outermost if around it.
// The test fails on a first-only judgment or exit findCyclesFirstOnly doesn't name, and on a name it holds that
// the walk doesn't meet.
// Mutant (first-link-checked-view-reads-gathered.mutants.md, B): a first-only judgment added to findCycles' tail;
// this goes red naming it.
func TestFindCyclesJudgmentsGatherOrStayFirstOnlyOnPurpose(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	type declared struct {
		parsed   *ast.File
		function *ast.FuncDecl
	}
	files := token.NewFileSet()
	functions := map[string][]declared{}
	sources := map[string][]byte{}
	imports := map[*ast.File]map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		source, err := os.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(files, entry.Name(), source, 0)
		if err != nil {
			t.Fatal(err)
		}
		sources[entry.Name()] = source
		imports[file] = map[string]bool{}
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			name := path[strings.LastIndexByte(path, '/')+1:]
			if spec.Name != nil {
				name = spec.Name.Name
			}
			imports[file][name] = true
		}
		for _, declaration := range file.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Body == nil {
				continue
			}
			// firstLinkFindings' own methods only collect a run's stops.
			if function.Recv != nil && len(function.Recv.List) == 1 {
				if receiver, isPointer := function.Recv.List[0].Type.(*ast.StarExpr); isPointer {
					if named, isIdent := receiver.X.(*ast.Ident); isIdent && named.Name == "firstLinkFindings" {
						continue
					}
				}
			}
			functions[function.Name.Name] = append(functions[function.Name.Name], declared{parsed: file, function: function})
		}
	}
	// stopType is whether a result type is an error, a *NotYet or a *Refused.
	stopType := func(expression ast.Expr) bool {
		if star, isPointer := expression.(*ast.StarExpr); isPointer {
			expression = star.X
		}
		name, isIdent := expression.(*ast.Ident)
		return isIdent && (name.Name == "error" || name.Name == "NotYet" || name.Name == "Refused")
	}
	givesStop := func(function *ast.FuncDecl) bool {
		if function.Type.Results == nil {
			return false
		}
		for _, result := range function.Type.Results.List {
			if stopType(result.Type) {
				return true
			}
		}
		return false
	}
	// finderStop is whether a call is the finder's stop, cycleFinder.stop(finding, rerun).
	finderStop := func(call *ast.CallExpr) bool {
		selector, isSelector := call.Fun.(*ast.SelectorExpr)
		return isSelector && selector.Sel.Name == "stop" && len(call.Args) == 2
	}
	// locals is every name a function binds itself: its parameters, its closures' and every name it declares, so a
	// call of one is a local closure's, never the package's.
	locals := func(function *ast.FuncDecl) map[string]bool {
		bound := map[string]bool{}
		ast.Inspect(function, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.Field:
				for _, name := range node.Names {
					bound[name.Name] = true
				}
			case *ast.AssignStmt:
				if node.Tok == token.DEFINE {
					for _, left := range node.Lhs {
						if name, isIdent := left.(*ast.Ident); isIdent {
							bound[name.Name] = true
						}
					}
				}
			case *ast.ValueSpec:
				for _, name := range node.Names {
					bound[name.Name] = true
				}
			}
			return true
		})
		return bound
	}
	// callee is the package function a call names, by an identifier no local binds or a selector, or "" for
	// another package's, a local closure's, or the finder's stop and notYet, which only take or make a stop.
	callee := func(file *ast.File, bound map[string]bool, call *ast.CallExpr) string {
		name := ""
		switch expression := call.Fun.(type) {
		case *ast.Ident:
			if !bound[expression.Name] {
				name = expression.Name
			}
		case *ast.SelectorExpr:
			if qualifier, isIdent := expression.X.(*ast.Ident); !isIdent || !imports[file][qualifier.Name] {
				name = expression.Sel.Name
			}
		}
		if name == "stop" || name == "notYet" {
			return ""
		}
		return name
	}
	// built is whether an expression makes a stop: a NotYet or a Refused, or notYet's.
	built := func(expression ast.Expr) bool {
		for {
			switch inner := expression.(type) {
			case *ast.ParenExpr:
				expression = inner.X
				continue
			case *ast.UnaryExpr:
				expression = inner.X
				continue
			case *ast.CompositeLit:
				name, isIdent := inner.Type.(*ast.Ident)
				return isIdent && (name.Name == "NotYet" || name.Name == "Refused")
			case *ast.CallExpr:
				selector, isSelector := inner.Fun.(*ast.SelectorExpr)
				return isSelector && selector.Sel.Name == "notYet"
			}
			return false
		}
	}
	type judgment struct {
		form  string
		exits []string
		edges []string
	}
	// judge reads one function: its form, its first-only exits when it gathers, and the functions its stop edges reach.
	judge := func(file *ast.File, function *ast.FuncDecl) judgment {
		bound := locals(function)
		// stopped is each name the function returns or hands to the finder's stop, and fields each field.
		stopped, fields := map[string]bool{}, map[string]bool{}
		takes := func(expression ast.Expr) {
			switch expression := expression.(type) {
			case *ast.Ident:
				if expression.Name != "nil" && expression.Name != "true" && expression.Name != "false" {
					stopped[expression.Name] = true
				}
			case *ast.SelectorExpr:
				fields[expression.Sel.Name] = true
			}
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.FuncLit:
				// A closure's returns are its own; the finder's stop is read inside one below.
				ast.Inspect(node.Body, func(node ast.Node) bool {
					if call, isCall := node.(*ast.CallExpr); isCall && finderStop(call) {
						takes(call.Args[0])
					}
					return true
				})
				return false
			case *ast.ReturnStmt:
				for _, result := range node.Results {
					takes(result)
				}
			case *ast.CallExpr:
				if finderStop(node) {
					takes(node.Args[0])
				}
			}
			return true
		})
		edges := map[string]bool{}
		// reach takes each package call in expression whose result may be the stop, through the arguments of what
		// it calls, never into a literal or a closure, nor into a stop notYet makes.
		reach := func(expression ast.Expr) {
			ast.Inspect(expression, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.CompositeLit, *ast.FuncLit:
					return false
				case *ast.CallExpr:
					name := callee(file, bound, node)
					if name == "" {
						return false
					}
					for _, each := range functions[name] {
						if givesStop(each.function) {
							edges[name] = true
						}
					}
				}
				return true
			})
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.ReturnStmt:
				for _, result := range node.Results {
					if _, isCall := result.(*ast.CallExpr); isCall {
						reach(result)
					}
				}
			case *ast.CallExpr:
				if finderStop(node) {
					if _, isCall := node.Args[0].(*ast.CallExpr); isCall {
						reach(node.Args[0])
					}
				}
			case *ast.AssignStmt:
				for _, left := range node.Lhs {
					if name, isIdent := left.(*ast.Ident); isIdent && stopped[name.Name] {
						for _, right := range node.Rhs {
							reach(right)
						}
						break
					}
				}
			case *ast.ValueSpec:
				for _, name := range node.Names {
					if stopped[name.Name] {
						for _, value := range node.Values {
							reach(value)
						}
						break
					}
				}
			}
			return true
		})
		for field := range fields {
			for name, each := range functions {
				for _, other := range each {
					ast.Inspect(other.function.Body, func(node ast.Node) bool {
						if assign, isAssign := node.(*ast.AssignStmt); isAssign {
							for _, left := range assign.Lhs {
								if selector, isSelector := left.(*ast.SelectorExpr); isSelector && selector.Sel.Name == field {
									edges[name] = true
								}
							}
						}
						return true
					})
				}
			}
		}
		// The form, read from the whole declaration, its parameters' types among it.
		gathers, makes := false, false
		ast.Inspect(function, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.Ident:
				gathers = gathers || node.Name == "firstLinkFindings"
			case *ast.SelectorExpr:
				gathers = gathers || node.Sel.Name == "gathered"
			case *ast.CallExpr:
				gathers = gathers || finderStop(node)
				makes = makes || built(node)
			case *ast.CompositeLit:
				makes = makes || built(node)
			}
			return true
		})
		found := judgment{edges: slices.Sorted(maps.Keys(edges))}
		switch {
		case gathers:
			found.form = "gathers"
		case !makes:
			found.form = "passes its callees' stops on"
			return found
		default:
			found.form = "first-only"
			return found
		}
		// readsGather is whether a node reads whether the run gathers, through a closure of the function's own that
		// does among them.
		readsGather := func(node ast.Node, closures map[string]bool) bool {
			reads := false
			ast.Inspect(node, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.Ident:
					reads = reads || node.Name == "gather" || node.Name == "gathered"
				case *ast.SelectorExpr:
					reads = reads || node.Sel.Name == "firstLinkTraps" || node.Sel.Name == "gathered"
				case *ast.CallExpr:
					if name, isIdent := node.Fun.(*ast.Ident); isIdent && closures[name.Name] {
						reads = true
					}
					reads = reads || finderStop(node)
				}
				return !reads
			})
			return reads
		}
		closures := map[string]bool{}
		madeNames := map[string]bool{}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				if node.Tok != token.DEFINE || len(node.Lhs) != len(node.Rhs) {
					break
				}
				for index, left := range node.Lhs {
					name, isIdent := left.(*ast.Ident)
					if !isIdent {
						continue
					}
					if literal, isClosure := node.Rhs[index].(*ast.FuncLit); isClosure && readsGather(literal.Body, nil) {
						closures[name.Name] = true
					}
					if built(node.Rhs[index]) {
						madeNames[name.Name] = true
					}
				}
			case *ast.ValueSpec:
				for index, name := range node.Names {
					if index < len(node.Values) && built(node.Values[index]) {
						madeNames[name.Name] = true
					}
				}
			}
			return true
		})
		// An exit is a return, in the function's own body, of a stop the function made, under no if that reads
		// whether the run gathers.
		var within []*ast.IfStmt
		var visit func(node ast.Node) bool
		visit = func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.FuncLit:
				return false
			case *ast.IfStmt:
				within = append(within, node)
				if node.Init != nil {
					ast.Inspect(node.Init, visit)
				}
				ast.Inspect(node.Cond, visit)
				ast.Inspect(node.Body, visit)
				if node.Else != nil {
					ast.Inspect(node.Else, visit)
				}
				within = within[:len(within)-1]
				return false
			case *ast.ReturnStmt:
				if len(node.Results) == 0 {
					return false
				}
				made := built(node.Results[0])
				if name, isIdent := node.Results[0].(*ast.Ident); isIdent && madeNames[name.Name] {
					made = true
				}
				if !made {
					return false
				}
				for _, around := range within {
					if around.Init != nil && readsGather(around.Init, closures) || readsGather(around.Cond, closures) {
						return false
					}
				}
				exit := function.Name.Name + ": return"
				if len(within) > 0 {
					outermost := within[0]
					start, end := files.Position(outermost.Pos()), files.Position(outermost.Body.Lbrace)
					exit = function.Name.Name + ": " + strings.TrimSpace(string(sources[start.Filename][start.Offset:end.Offset]))
				}
				found.exits = append(found.exits, exit)
				return false
			}
			return true
		}
		ast.Inspect(function.Body, visit)
		return found
	}

	reached := map[string]judgment{}
	queue := []string{"findCycles"}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if _, judged := reached[name]; judged {
			continue
		}
		declarations := functions[name]
		if len(declarations) == 0 {
			t.Fatalf("no function %s in the package to read", name)
		}
		// A name two functions share brings both in; the first-only form of either is the name's.
		var merged judgment
		for _, each := range declarations {
			found := judge(each.parsed, each.function)
			if merged.form == "" || found.form == "first-only" || found.form == "gathers" && merged.form != "first-only" {
				merged.form = found.form
			}
			merged.exits = append(merged.exits, found.exits...)
			merged.edges = append(merged.edges, found.edges...)
		}
		reached[name] = merged
		queue = append(queue, merged.edges...)
	}
	for _, name := range slices.Sorted(maps.Keys(reached)) {
		t.Logf("%s: %s; reaches %v; first-only exits %v", name, reached[name].form, reached[name].edges, reached[name].exits)
	}
	for _, name := range findCyclesGatheringJudgments {
		if reached[name].form != "gathers" {
			t.Fatalf("%s isn't read as a judgment of findCycles' gathered run that gathers (got %q), so the walk below proves nothing", name, reached[name].form)
		}
	}
	named := map[string]bool{}
	for _, firstOnly := range findCyclesFirstOnly {
		if named[firstOnly.judgment] || firstOnly.why == "" {
			t.Errorf("%s is named twice, or with no why", firstOnly.judgment)
		}
		named[firstOnly.judgment] = true
	}
	met := map[string]bool{}
	var unnamed []string
	for _, name := range slices.Sorted(maps.Keys(reached)) {
		keys := reached[name].exits
		if reached[name].form == "first-only" {
			keys = append(keys, name)
		}
		for _, key := range keys {
			met[key] = true
			if !named[key] {
				unnamed = append(unnamed, key)
			}
		}
	}
	if len(unnamed) > 0 {
		t.Errorf("findCycles' gathered run reaches a judgment that stops at its first finding, so findCycles runs once for each of its findings in a first link; give it the gathering form (a firstLinkFindings, f.gathered or the finder's stop), as viewPairGuard and judgeCheckedViewReads take it, or name it in findCyclesFirstOnly with why:\n%s", strings.Join(slices.Compact(unnamed), "\n"))
	}
	for _, firstOnly := range findCyclesFirstOnly {
		if !met[firstOnly.judgment] {
			t.Errorf("findCyclesFirstOnly names %s, which findCycles' gathered run no longer reaches first-only: take it out", firstOnly.judgment)
		}
	}
}
