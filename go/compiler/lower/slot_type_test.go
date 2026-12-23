package lower

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// signatureReaders are the functions a refusal rule reaches that read a call's resolved signature for
// something other than the slot an argument goes into, each with what it reads instead. Any other reader
// asks slotSet first (TestRefusalRulesReadTheirSlotThroughSlotType).
var signatureReaders = map[string]string{
	"hasKnownCallee":                    "the declaration to check whether the callee has a body or is ambient",
	"optionalLibraryCallee":             "the declaration to identify a library callee through an optional chain",
	"reflectiveCall":                    "the declaration to identify a builtin called through a typed alias",
	"resolvedProgramCall":               "the declaration to check whether the callee has a body in the program",
	"reachFrom":                         "a call's resolved signature in the rejects walk, only to find the inferred arrow body the call runs; no argument slot is read",
	"inferredArrowOperands":             "an inner predicate call's own signature, for its claim on its first parameter; no argument slot of the arrow's call is read",
	"relativePredicateMembership":       "the predicate claim's parameter index, only to name the argument's source text in a refined field's checked read; no argument slot is read",
	"workerEnvironmentCheck":            "the original parameter declaration's nominal interface identity, not the instantiated argument slot; relationSite already judges that slot through slotType and honors slotSet",
	"resolvedDeclaration":               "the Apple overload declaration, to select its foreign-call tag; no argument parameter slot is read",
	"foreignNew":                        "the Apple constructor declaration, to select its init tag; native arguments are converted by that tag, not a contextual parameter slot",
	"boundKeyedLength":                  "the callee's declaration, parameter count and symbols, to recognize a keyed bound-length helper; no argument is judged against a parameter's slot",
	"brandedCall":                       "the callee's type predicate, to judge a call that narrows its argument to a branded supertype",
	"narrowOverloadCall":                "the declaration a call resolves to, to ask whether its result is checked at the call; no argument is judged against a parameter's slot",
	"overloadCertificateCall":           "the declaration a call resolves to, to judge the call by that overload's census verdict or its set's, to ask whether certificate A or B or the node-test proof serves it, whether the call enters it directly, and how the instance it calls stores its result; no argument is judged against a parameter's slot",
	"overloadGuardedFails":              "the guarded-array certificate's Debug.fail call, whose resolved result it reads to see that it never returns; no argument is judged against a parameter's slot",
	"overloadGuardedReadClaimAt":        "a call's resolved overload and its test parameter's claim, to key the element reads a certified NodeArray result is checked at; no argument is judged against a parameter's slot",
	"restAdapterCallback":               "whether the signature a call resolves to is the library's, to name the adapter a callback literal goes to; no argument is judged against a parameter's slot",
	"overloadResultCheck":               "the declaration a call resolves to and its result type, to check the call's result; no argument is judged against a parameter's slot",
	"brandedChainUse":                   "the callee's type predicate and the claimed parameter's type, to judge whether a rule-1 binding is only passed on",
	"carrier":                           "the callee's declaration, to follow a predicate's false side into it",
	"censusCallReturnsUndefined":        "the callee's declaration, to read what it returns",
	"censusOverloadResult":              "the callee's declaration and type predicate, to pick a census overload",
	"censusPredicateMarkerContract":     "an argument's parameter, only to accept a marker function passed to a never-rest callback; lib's any parameter is none, so it fails closed",
	"checkedFunctionTypeCall":           "the callee's signature, to check a function type's predicate claim at the call",
	"checkedPredicateInferredPart":      "the callee's type predicate, to read the part it narrows",
	"checkedPredicateInferredReference": "the callee's type predicate, to read the reference it narrows",
	"checkedPredicateResult":            "the callee's declaration, to check a predicate's claim at the call",
	"classGenericCall":                  "the callee's instantiation, to lower a generic class's method",
	"detachedOwnOpaqueArgument":         "a parameter's declaration, to find the own-property helper by name",
	"generatorCallee":                   "the callee's declaration, to route a generator called other than by its name by its origin",
	"instantiateFunction":               "the callee's instantiation, to lower a generic function",
	"kindPredicateStep":                 "the callee's type predicate, to read the type an exact kind predicate claims for its narrowing; no argument is judged against a parameter's slot",
	"nodeArrayPositionProven":           "the callee's type predicate, to see that a call proves NodeArray<E> & readonly [T1..Tn] for the read's receiver; no argument parameter slot is read",
	"libraryCallOnPrimitives":           "the callee's declaration, whether the library or the prelude declares it, to judge a call that can't reach program code",
	"libraryCallResult":                 "the callee's declaration, whether the library declares it",
	"objectAssignCall":                  "the callee's declaration, whether it is lib's ObjectConstructor.assign; each source is judged by its own type, never by a parameter's slot",
	"optionalChainResult":               "the type the last call of a guarded optional chain returns, from its resolved signature, so the chain's own undefined isn't read as the call's (#cdpxjmb); no argument is judged against a parameter's slot",
	"optionalChainVoid":                 "whether the last call of a guarded optional chain returns void, so the guard makes it a statement (#cdpxjmb); no argument is judged against a parameter's slot",
	"walkPlaceholderSlots":              "a program parameter's symbol, to carry a placeholder into it; lib's any parameter is never a placeholder",
	"predicateArguments":                "the callee's declaration and type predicate, to check the predicate's argument",
	"predicateProducerProven":           "a producer call's result type, to read the claim its returned predicate makes at this call",
	"predicateUseDirectionsWithReads":   "the callee's type predicate, to read which way a call narrows",
	"recordInterveningMutation":         "the callee's declaration, to look for a write in its body",
	"recordPrototypeKey":                "the callee's declaration, to follow an argument into its parameter's key",
	"speculativeCast":                   "the callee's callback parameter, to recognize tsc's speculation helpers by shape",
	"typeArgumentBindings":              "the callee's instantiation, to find each type argument it binds to a constrained type parameter; an argument it's inferred from is judged against its parameter typed by the constraint (judgeBinding), never by the parameter's slot",
}

// Every refusal rule reads the slot it judges a value against through l.slotType, never from the
// checker, so a caller that sets a slot the checker doesn't give (a delayed Array write's element) and
// runs the registry over a value is judged by every rule, not by the ones a second list remembered
// (#b6m00y7). The walk starts at each rule the registry holds, found from its own function rather than
// from a list here, and follows every function and method of this package that it names, as a call or
// as a value, and every package variable it reads, so a rule registered later, or a helper any rule
// reaches, is held too. A name shared by several methods follows all of them, which errs toward
// reaching more.
// Ruling: Adamic.md#principles.refusal-registry-check.
func TestRefusalRulesReadTheirSlotThroughSlotType(test *testing.T) {
	test.Parallel()
	entries, readDirectoryError := os.ReadDir(".")
	if readDirectoryError != nil {
		test.Fatal(readDirectoryError)
	}
	files := token.NewFileSet()
	functions := map[string][]*ast.FuncDecl{}
	variables := map[string][]ast.Expr{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, parseFileError := parser.ParseFile(files, entry.Name(), nil, 0)
		if parseFileError != nil {
			test.Fatal(parseFileError)
		}
		for _, declaration := range file.Decls {
			switch declaration := declaration.(type) {
			case *ast.FuncDecl:
				functions[declaration.Name.Name] = append(functions[declaration.Name.Name], declaration)
			case *ast.GenDecl:
				for _, specification := range declaration.Specs {
					value, isValue := specification.(*ast.ValueSpec)
					if !isValue {
						continue
					}
					for index, name := range value.Names {
						if index < len(value.Values) {
							variables[name.Name] = append(variables[name.Name], value.Values[index])
						}
					}
				}
			}
		}
	}
	// reachedFrom is each function the walk reached, by the rule it reached it from first.
	reachedFrom := map[string]string{}
	var queue []string
	for _, rule := range refusalRules.rules {
		function := runtime.FuncForPC(rule.function.Pointer())
		if function == nil {
			test.Fatalf("refusal rule %s has no function to walk", rule.name)
		}
		name := strings.TrimSuffix(function.Name()[strings.LastIndex(function.Name(), ".")+1:], "-fm")
		if len(functions[name]) == 0 {
			test.Errorf(
				"refusal rule %s registered %s, which isn't a function or method of this package the walk can read; register a named one",
				rule.name,
				function.Name(),
			)
			continue
		}
		if _, reached := reachedFrom[name]; !reached {
			reachedFrom[name] = rule.name
			queue = append(queue, name)
		}
	}
	// The Worker boundary is context-specific, not a generic refusal-registry
	// rule. Audit its complete read graph explicitly, rather than accidentally
	// reaching a method called check through an unrelated receiver's method.
	reachedFrom["CheckWorkerEnvironment"] = "Worker environment boundary"
	queue = append(queue, "CheckWorkerEnvironment")
	reach := func(name, rule string) {
		if _, reached := reachedFrom[name]; !reached && (len(functions[name]) > 0 || len(variables[name]) > 0) {
			reachedFrom[name] = rule
			queue = append(queue, name)
		}
	}
	var direct []string
	// readsSignature is each reached function that reads a call's resolved signature, and defers says
	// whether it asks slotSet, so an argument's parameter it reads gives way to a slot a caller set.
	readsSignature, defers := map[string]bool{}, map[string]bool{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		rule := reachedFrom[name]
		var bodies []ast.Node
		for _, declaration := range functions[name] {
			if declaration.Body != nil {
				bodies = append(bodies, declaration.Body)
			}
		}
		for _, value := range variables[name] {
			bodies = append(bodies, value)
		}
		for _, body := range bodies {
			ast.Inspect(body, func(node ast.Node) bool {
				switch node := node.(type) {
				case *ast.SelectorExpr:
					if node.Sel.Name == "GetContextualType" && name != "slotType" {
						direct = append(
							direct,
							files.Position(node.Pos()).String()+" in "+name+", reached from rule "+rule,
						)
					}
					if node.Sel.Name == "GetResolvedSignature" {
						readsSignature[name] = true
					}
					if node.Sel.Name == "slotSet" {
						defers[name] = true
					}
					reach(node.Sel.Name, rule)
				case *ast.Ident:
					reach(node.Name, rule)
				}
				return true
			})
		}
	}
	for name := range readsSignature {
		if !defers[name] && signatureReaders[name] == "" {
			direct = append(direct, name+
				" reads a call's resolved signature, reached from rule "+
				reachedFrom[name]+
				": ask slotSet before reading an argument's parameter from it, or add it to signatureReaders with why it reads no slot")
		}
	}
	for name := range signatureReaders {
		if !readsSignature[name] {
			test.Errorf(
				"signatureReaders names %s, which no rule reaches reading a resolved signature; take it out",
				name,
			)
		}
	}
	sort.Strings(direct)
	if len(direct) > 0 {
		test.Errorf(
			"a refusal rule reads the checker's contextual type directly, so a slot a caller sets never reaches it; read l.slotType instead:\n%s",
			strings.Join(direct, "\n"),
		)
	}
	// The walk has to reach the lookup itself from the rules that judge a value against its slot, or it
	// proved nothing about them.
	for _, name := range []string{
		"slotType",
		"refuseWidening",
		"refuseVoidWidening",
		"refuseOptionalWidening",
		"classViewRefusal",
		"stringWideningRefusal",
	} {
		if _, reached := reachedFrom[name]; !reached {
			test.Errorf("the walk from the registry never reached %s", name)
		}
	}
}

// refuseNode walks a value as refuse walks a module, by a copy of refuse's visit closure, since refuse
// keeps its own whole for the latent census to rewrite (go/progress/census/latent/refusal_rewrite). The two
// closures must print the same, so the copy can never become a second walk with its own rules.
// Ruling: Adamic.md#principles.refusal-registry-check.
func TestRefuseNodeWalksAsRefuseDoes(test *testing.T) {
	test.Parallel()
	files := token.NewFileSet()
	file, parseFileError := parser.ParseFile(files, "lowering_refusals.go", nil, 0)
	if parseFileError != nil {
		test.Fatal(parseFileError)
	}
	visits := map[string]string{}
	for _, declaration := range file.Decls {
		function, isFunction := declaration.(*ast.FuncDecl)
		if !isFunction || function.Body == nil || function.Name.Name != "refuse" && function.Name.Name != "refuseNode" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			assignment, isAssignment := node.(*ast.AssignStmt)
			if !isAssignment || len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
				return true
			}
			if name, isName := assignment.Lhs[0].(*ast.Ident); isName && name.Name == "visit" {
				if literal, isLiteral := assignment.Rhs[0].(*ast.FuncLit); isLiteral {
					var printed bytes.Buffer
					if nodeError := format.Node(&printed, files, literal); nodeError != nil {
						test.Fatal(nodeError)
					}
					visits[function.Name.Name] = printed.String()
				}
			}
			return true
		})
	}
	if visits["refuse"] == "" || visits["refuseNode"] == "" {
		test.Fatalf("found visit closures in %d of refuse and refuseNode, want both", len(visits))
	}
	if visits["refuse"] != visits["refuseNode"] {
		test.Fatalf("refuseNode's walk differs from refuse's:\n%s\nwant:\n%s", visits["refuseNode"], visits["refuse"])
	}
}
