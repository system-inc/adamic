// Package dry holds the repository guard against new cohere mirrors.
package dry

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type mirror struct {
	Path         string `json:"path"`
	Kind         string `json:"kind"`
	RuleId       string `json:"rule_id,omitempty"`
	Counterpart  string `json:"counterpart"`
	Decision     string `json:"decision"`
	Reason       string `json:"reason"`
	RetiringTask string `json:"retiring_task"`
	Evidence     string `json:"evidence,omitempty"`
}

func TestCohereMirrors(test *testing.T) {
	test.Parallel()
	// Reads: libraries/cohere
	// Reads: *.go
	// Reads: *.a
	// Reads: *.ts
	// Reads: *.c
	// Reads: *.h
	// Reads: *.js
	// Reads: *.mjs
	// Reads: *.py
	// Reads: *.sh
	problems, checkMirrorsError := checkMirrors("../../..")
	if checkMirrorsError != nil {
		test.Fatal(checkMirrorsError)
	}
	for _, problem := range problems {
		test.Error(problem)
	}
}

// goFiles includes scratch files, generated files and tests, regardless of build tags. visit gets each file's
// declared values with it, so an identifier in the file can be followed to the string it names.
func goFiles(root string, visit func(string, *ast.File, fileValues) error) error {
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			if path == filepath.Join(root, "libraries", "cohere") ||
				entry.Name() == ".git" ||
				entry.Name() == "review" ||
				entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		fileSet := token.NewFileSet()
		file, parseGoError := parser.ParseFile(fileSet, path, nil, parser.ParseComments)
		if parseGoError != nil {
			return fmt.Errorf("%s: parse Go before checking mirrors: %w", path, parseGoError)
		}
		relative, relativePathError := filepath.Rel(root, path)
		if relativePathError != nil {
			return relativePathError
		}
		return visit(filepath.ToSlash(relative), file, declaredValues(fileSet, file))
	})
}

// Registration and definition are joined by package directory and variable name. An id
// merely mentioned in a cohere test or policy message is not a registered rule.
func cohereIds(root string) (map[string]bool, error) {
	data, readError := os.ReadFile(filepath.Join(root, "libraries/cohere/internal/settings/sets/adamic.json"))
	if readError != nil {
		return nil, fmt.Errorf("read cohere adamic set (initialize submodules): %w", readError)
	}
	var set struct {
		Rules map[string]json.RawMessage `json:"rules"`
	}
	if decodeError := json.Unmarshal(data, &set); decodeError != nil {
		return nil, decodeError
	}
	if len(set.Rules) == 0 {
		return nil, fmt.Errorf("cohere adamic set has no rules")
	}
	definitions := map[string]string{}
	registrations := map[string]bool{}
	rulesRoot := filepath.Join(root, "libraries/cohere/internal/typescript_language/rules")
	goFilesError := goFiles(rulesRoot, func(path string, file *ast.File, values fileValues) error {
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		directory := filepath.Dir(path)
		for _, decl := range file.Decls {
			general, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range general.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for index, expression := range value.Values {
					if index >= len(value.Names) {
						continue
					}
					literal, ok := expression.(*ast.CompositeLit)
					if !ok {
						continue
					}
					// cohere's rules are typed by their options since 5360753e, rule.Rule[rule.NoOptions]{...}, so
					// the literal's type is an index expression around the selector; older ones are rule.Rule{...}.
					ruleType := literal.Type
					switch indexed := ruleType.(type) {
					case *ast.IndexExpr:
						ruleType = indexed.X
					case *ast.IndexListExpr:
						ruleType = indexed.X
					}
					selector, ok := ruleType.(*ast.SelectorExpr)
					if !ok || selector.Sel.Name != "Rule" {
						continue
					}
					for _, element := range literal.Elts {
						pair, ok := element.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						key, ok := pair.Key.(*ast.Ident)
						if !ok || key.Name != "Name" {
							continue
						}
						if name, ok := stringValue(pair.Value, values); ok {
							definitions[directory+"/"+value.Names[index].Name] = name
						}
					}
				}
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Register" {
				return true
			}
			for _, argument := range call.Args {
				literal, ok := argument.(*ast.CompositeLit)
				if !ok {
					continue
				}
				for _, element := range literal.Elts {
					pair, ok := element.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := pair.Key.(*ast.Ident)
					if !ok || key.Name != "Rule" {
						continue
					}
					if name, ok := pair.Value.(*ast.Ident); ok {
						registrations[directory+"/"+name.Name] = true
					}
				}
			}
			return true
		})
		return nil
	})
	if goFilesError != nil {
		return nil, goFilesError
	}
	registered := map[string]bool{}
	for key := range registrations {
		if id := definitions[key]; id != "" {
			registered[id] = true
		}
	}
	for id := range set.Rules {
		if !registered[id] {
			return nil, fmt.Errorf(
				"cohere adamic set rule %s has no parsed registration; update the guard's registration parser",
				id,
			)
		}
	}
	// The soundness set alone misses ordinary registered cohere rules.
	if len(registered) == 0 {
		return nil, fmt.Errorf("no cohere registrations parsed")
	}
	return registered, nil
}

// fileValues is what one file's identifiers name: objects maps each identifier to the object it declares or uses,
// and initializers maps each object a var or const declaration in the file gives a value to that value.
type fileValues struct {
	objects      *types.Info
	initializers map[types.Object]ast.Expr
}

// declaredValues type-checks file alone, so an identifier declared in it, at top level or inside a function, resolves
// to its own declaration under Go's scoping, and one declared in another file of the package or in an import stays
// unresolved.
func declaredValues(fileSet *token.FileSet, file *ast.File) fileValues {
	values := fileValues{
		objects: &types.Info{
			Defs: map[*ast.Ident]types.Object{},
			Uses: map[*ast.Ident]types.Object{},
		},
		initializers: map[types.Object]ast.Expr{},
	}
	configuration := types.Config{
		Error: func(error) {
			// A file checked without its package and imports meets undefined names. Taking each one here, rather
			// than stopping at the first, keeps the check going, so every identifier the file declares resolves.
		},
	}
	// Ignored: a file checked alone always has an undefined name, which Error above already took, and what this
	// reads is the identifiers recorded in objects, which the check fills whatever it reports.
	configuration.Check(file.Name.Name, fileSet, []*ast.File{file}, values.objects)
	ast.Inspect(file, func(node ast.Node) bool {
		declaration, ok := node.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for index, name := range declaration.Names {
			if object := values.objects.Defs[name]; object != nil && index < len(declaration.Values) {
				values.initializers[object] = declaration.Values[index]
			}
		}
		return true
	})
	return values
}

func stringValue(expression ast.Expr, values fileValues) (string, bool) {
	return resolvedString(expression, values, map[types.Object]bool{})
}

// resolvedString follows an identifier to the value its declaration gives it. visiting is the identifiers already
// being followed, which a cycle would reach again; each step passes on its own copy, so the caller's stays as it was.
func resolvedString(expression ast.Expr, values fileValues, visiting map[types.Object]bool) (string, bool) {
	switch typed := expression.(type) {
	case *ast.Ident:
		object := values.objects.ObjectOf(typed)
		if object == nil || visiting[object] {
			return "", false
		}
		initializer, ok := values.initializers[object]
		if !ok {
			return "", false
		}
		followed := maps.Clone(visiting)
		followed[object] = true
		return resolvedString(initializer, values, followed)
	case *ast.BasicLit:
		if typed.Kind == token.STRING {
			text, unquoteError := strconv.Unquote(typed.Value)
			return text, unquoteError == nil
		}
	case *ast.BinaryExpr:
		if typed.Op == token.ADD {
			left, lok := resolvedString(typed.X, values, visiting)
			right, rok := resolvedString(typed.Y, values, visiting)
			return left + right, lok && rok
		}
	case *ast.ParenExpr:
		return resolvedString(typed.X, values, visiting)
	}
	return "", false
}

// Patterns apply only to parsed comments. Go expressions and registrations use ASTs.
var provenance = regexp.MustCompile(`(?is)lifted\s+from\s+cohere`)

func hasProvenance(file *ast.File) bool {
	for _, group := range file.Comments {
		if provenance.MatchString(group.Text()) {
			return true
		}
	}
	return false
}

// Check leading source comments in every language. Prose
// documents and string literals are not source provenance headers.
func sourceHeaders(root string) (map[string]bool, error) {
	headers := map[string]bool{}
	// The walk lists every folder, so a file added or removed anywhere moves the key.
	// Reads paths: *
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if entry.IsDir() {
			if entry.Name() == ".git" ||
				entry.Name() == "cohere" ||
				entry.Name() == "review" ||
				entry.Name() == "node_modules" ||
				entry.Name() == ".cache" {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".a", ".ts", ".c", ".h", ".js", ".mjs", ".py", ".sh":
		default:
			return nil
		}
		data, readError := os.ReadFile(path)
		if readError != nil {
			return readError
		}
		var comments []string
		block := false
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "/*") {
				block = true
			}
			if !block && !strings.HasPrefix(line, "//") && !strings.HasPrefix(line, "#") {
				break
			}
			comments = append(comments, strings.TrimLeft(line, "/*# "))
			if strings.Contains(line, "*/") {
				block = false
			}
		}
		if provenance.MatchString(strings.Join(comments, "\n")) {
			relative, relativePathError := filepath.Rel(root, path)
			if relativePathError != nil {
				return relativePathError
			}
			headers[filepath.ToSlash(relative)] = true
		}
		return nil
	})
	return headers, walkError
}

func ruleMention(text, id string) bool {
	// Bare upstream names also occur as English words and corpus metadata.
	// Compiler diagnostics mark them in brackets or parentheses.
	if !strings.Contains(id, "/") {
		return strings.Contains(text, "("+id+")") || strings.Contains(text, "["+id+"]")
	}
	if strings.HasPrefix(id, "@typescript-eslint/") && (strings.Contains(
		text,
		"("+strings.TrimPrefix(id, "@typescript-eslint/")+")",
	) || strings.Contains(text, "["+strings.TrimPrefix(id, "@typescript-eslint/")+"]")) {
		return true
	}

	for offset := 0; offset < len(text); {
		index := strings.Index(text[offset:], id)
		if index < 0 {
			return false
		}
		index += offset
		end := index + len(id)
		word := func(character byte) bool {
			return character >= 'a' && character <= 'z' ||
				character >= 'A' && character <= 'Z' ||
				character >= '0' && character <= '9' ||
				character == '-' ||
				character == '_' ||
				character == '/'
		}
		if (index == 0 || !word(text[index-1])) && (end == len(text) || !word(text[end])) {
			return true
		}
		offset = end
	}
	return false
}

func checkMirrors(root string) ([]string, error) {
	headers, sourceHeadersError := sourceHeaders(root)
	if sourceHeadersError != nil {
		return nil, sourceHeadersError
	}
	ids, cohereIdsError := cohereIds(root)
	if cohereIdsError != nil {
		return nil, cohereIdsError
	}
	data, readError := os.ReadFile(filepath.Join(root, "go/internal/dry/testdata/cohere-mirrors.json"))
	if readError != nil {
		return nil, readError
	}
	var entries []mirror
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if decodeError := decoder.Decode(&entries); decodeError != nil {
		return nil, decodeError
	}
	byPath := map[string][]int{}
	var problems []string
	seen := map[string]bool{}
	for index, entry := range entries {
		key := entry.Path + ":" + entry.Kind + ":" + entry.RuleId
		if seen[key] {
			problems = append(
				problems,
				fmt.Sprintf("%s: duplicate mirror %s; remove the duplicate entry", entry.Path, entry.RuleId),
			)
		}
		seen[key] = true
		if filepath.ToSlash(filepath.Clean(entry.Path)) != entry.Path ||
			filepath.IsAbs(entry.Path) ||
			strings.HasPrefix(entry.Path, "../") ||
			entry.Path == "." {
			return nil, fmt.Errorf("invalid mirror path %q", entry.Path)
		}
		if entry.Kind != "lift" && entry.Kind != "rule" ||
			entry.Decision != "keep" && entry.Decision != "delete" ||
			entry.Reason == "" ||
			entry.RetiringTask == "" {
			return nil, fmt.Errorf("%s: mirror needs kind, decision, reason and retiring task", entry.Path)
		}
		if entry.Kind == "rule" && !ids[entry.RuleId] {
			return nil, fmt.Errorf("%s: rule mirror needs a registered cohere rule_id", entry.Path)
		}
		if !strings.HasPrefix(entry.Counterpart, "libraries/cohere/") || strings.Contains(entry.Counterpart, "..") {
			return nil, fmt.Errorf("%s: counterpart must name a cohere path", entry.Path)
		}
		if _, statError := os.Stat(filepath.Join(root, entry.Counterpart)); statError != nil {
			return nil, fmt.Errorf("%s: cohere counterpart %s: %w", entry.Path, entry.Counterpart, statError)
		}
		byPath[entry.Path] = append(byPath[entry.Path], index)
	}
	matched := make([]bool, len(entries))
	for index, entry := range entries {
		if entry.Kind == "lift" && headers[entry.Path] {
			matched[index] = true
			delete(headers, entry.Path)
		}
	}
	goFilesError := goFiles(root, func(path string, file *ast.File, values fileValues) error {
		lifted := hasProvenance(file)
		literals := []string{}
		// Imports identify dependencies, not diagnostics. Comments likewise do not emit ids.
		imports := map[*ast.BasicLit]bool{}
		for _, imp := range file.Imports {
			imports[imp.Path] = true
		}
		// A rule registration or local Refused diagnostic in a test is still an
		// implementation. Ordinary assertions and source witnesses are references.
		if strings.HasSuffix(path, "_test.go") {
			ast.Inspect(file, func(node ast.Node) bool {
				literal, ok := node.(*ast.CompositeLit)
				if !ok {
					return true
				}
				name := ""
				switch kind := literal.Type.(type) {
				case *ast.Ident:
					name = kind.Name
				case *ast.SelectorExpr:
					name = kind.Sel.Name
				}
				if name == "Rule" || name == "Refused" {
					ast.Inspect(literal, func(node ast.Node) bool {
						if expression, ok := node.(ast.Expr); ok {
							if value, ok := stringValue(expression, values); ok {
								literals = append(literals, value)
							}
						}
						return true
					})
				}
				return true
			})
		}
		ast.Inspect(file, func(node ast.Node) bool {
			if strings.HasSuffix(path, "_test.go") {
				return false
			}
			if literal, ok := node.(*ast.BasicLit); ok && imports[literal] {
				return false
			}
			if expression, ok := node.(ast.Expr); ok {
				if value, ok := stringValue(expression, values); ok {
					literals = append(literals, value)
				}
			}
			return true
		})
		used := map[string]bool{}
		for _, literal := range literals {
			for id := range ids {
				if ruleMention(literal, id) {
					used[id] = true
				}
			}
		}
		covered := map[string]bool{}
		for _, index := range byPath[path] {
			entry := entries[index]
			if entry.Kind == "lift" {
				matched[index] = matched[index] || lifted
				continue
			}
			for _, literal := range literals {
				if ruleMention(literal, entry.RuleId) || entry.Evidence != "" && literal == entry.Evidence {
					matched[index] = true
				}
			}
			if matched[index] {
				covered[entry.RuleId] = true
			}
		}
		coveredLift := false
		for _, index := range byPath[path] {
			if entries[index].Kind == "lift" && matched[index] {
				coveredLift = true
			}
		}
		if lifted && !coveredLift {
			problems = append(problems, fmt.Sprintf(
				"%s: cohere source provenance is unlisted; consume cohere by reference, or record the existing mirror's decision and retiring task in cohere-mirrors.json",
				path,
			))
		}
		for id := range used {
			if !covered[id] {
				problems = append(problems, fmt.Sprintf(
					"%s: emits cohere rule %s without a mirror entry; consume the rule by reference or add this file/id with its decision and retiring task to cohere-mirrors.json",
					path,
					id,
				))
			}
		}
		return nil
	})
	if goFilesError != nil {
		return nil, goFilesError
	}
	for path := range headers {
		// Go comment groups have already produced their detailed diagnostic.
		if !strings.HasSuffix(path, ".go") {
			problems = append(
				problems,
				path+": cohere source provenance is unlisted; record its decision in cohere-mirrors.json",
			)
		}
	}
	for index, entry := range entries {
		if !matched[index] {
			problems = append(problems, fmt.Sprintf(
				"%s: stale %s mirror %s; remove its cohere-mirrors.json entry because its provenance or diagnostic no longer exists",
				entry.Path,
				entry.Kind,
				entry.RuleId,
			))
		}
	}
	sort.Strings(problems)
	return problems, nil
}

// Each mutant changes real guard input in its own directory. No repository source
// is mutated, so these leaves can run in parallel with the repository guard.
func mirrorMutant(test *testing.T, mutation string) {
	test.Helper()
	root := test.TempDir()
	cohere, absolutePathError := filepath.Abs("../../../libraries/cohere")
	if absolutePathError != nil {
		test.Fatal(absolutePathError)
	}
	if createDirectoryError := os.MkdirAll(filepath.Join(root, "libraries"), 0o755); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if symlinkError := os.Symlink(cohere, filepath.Join(root, "libraries", "cohere")); symlinkError != nil {
		test.Fatal(symlinkError)
	}
	write := func(path string, data []byte) {
		test.Helper()
		target := filepath.Join(root, path)
		if createDirectoryError := os.MkdirAll(filepath.Dir(target), 0o755); createDirectoryError != nil {
			test.Fatal(createDirectoryError)
		}
		if writeError := os.WriteFile(target, data, 0o644); writeError != nil {
			test.Fatal(writeError)
		}
	}
	inventory := "go/internal/dry/testdata/cohere-mirrors.json"
	data, readError := os.ReadFile("testdata/cohere-mirrors.json")
	if readError != nil {
		test.Fatal(readError)
	}
	var entries []mirror
	if decodeError := json.Unmarshal(data, &entries); decodeError != nil {
		test.Fatal(decodeError)
	}
	for _, entry := range entries {
		source, readError := os.ReadFile(filepath.Join("../../..", entry.Path))
		if readError != nil {
			test.Fatal(readError)
		}
		write(entry.Path, source)
	}
	write(inventory, data)
	baseline, checkMirrorsError := checkMirrors(root)
	if checkMirrorsError != nil || len(baseline) != 0 {
		test.Fatalf("baseline: %v, %v", baseline, checkMirrorsError)
	}
	expected := "scratch.go:"
	action := "unlisted"
	switch mutation {
	case "header":
		write("scratch.go", []byte("// lIfTeD FrOm CoHeRe\npackage scratch\n"))
	case "adamic header":
		expected = "scratch.a:"
		write("scratch.a", []byte("// Lifted from cohere\nexport const value = 1;\n"))
	case "test header":
		expected = "scratch_test.go:"
		write("scratch_test.go", []byte("// Lifted from cohere\npackage scratch\n"))
	case "rule":
		action = "emits cohere rule adamic/invariant-mutable"
		write("scratch.go", []byte("package scratch\nconst diagnostic = \"refused (adamic/invariant-mutable)\"\n"))
	case "test rule":
		expected = "scratch_test.go:"
		action = "emits cohere rule adamic/invariant-mutable"
		write("scratch_test.go", []byte(
			"package scratch\ntype Rule struct { Name string }\nvar localRule = Rule{Name: \"adamic/invariant-mutable\"}\n",
		))
	case "core rule":
		action = "emits cohere rule no-debugger"
		write("scratch.go", []byte("package scratch\nconst diagnostic = \"refused (no-debugger)\"\n"))
	case "assembled rule":
		action = "emits cohere rule adamic/invariant-mutable"
		write(
			"scratch.go",
			[]byte("package scratch\nconst prefix = \"adamic/\"\nconst diagnostic = prefix + \"invariant-mutable\"\n"),
		)
	case "stale header":
		expected = entries[0].Path + ":"
		action = "stale lift"
		write(entries[0].Path, []byte("package retired\n"))
	case "missing file":
		expected = entries[0].Path + ":"
		action = "stale lift"
		if removeError := os.Remove(filepath.Join(root, entries[0].Path)); removeError != nil {
			test.Fatal(removeError)
		}
	case "stale evidence":
		expected = "go/compiler/lower/lowering_refusals.go:"
		action = "stale rule mirror @typescript-eslint/ban-ts-comment"
		write("go/compiler/lower/lowering_refusals.go", []byte("package retired\n"))
	case "stale rule":
		expected = "go/compiler/lower/lowering.go:"
		action = "stale rule mirror adamic/no-unchecked-cast"
		write("go/compiler/lower/lowering.go", []byte("package retired\n"))
	default:
		test.Fatalf("unknown mutant %s", mutation)
	}
	problems, checkMirrorsError := checkMirrors(root)
	if checkMirrorsError != nil {
		test.Fatal(checkMirrorsError)
	}
	for _, problem := range problems {
		if strings.Contains(problem, expected) && strings.Contains(problem, action) {
			test.Logf("caught %s: %s", mutation, problem)
			return
		}
	}
	test.Fatalf("mutant %s survived: %v", mutation, problems)
}

func TestUnlistedMirrorHeader(test *testing.T) { test.Parallel(); mirrorMutant(test, "header") }
func TestUnlistedTestMirrorHeader(test *testing.T) {
	test.Parallel()
	mirrorMutant(test, "test header")
}
func TestUnlistedMirrorRule(test *testing.T)  { test.Parallel(); mirrorMutant(test, "rule") }
func TestAssembledMirrorRule(test *testing.T) { test.Parallel(); mirrorMutant(test, "assembled rule") }
func TestStaleMirrorHeader(test *testing.T)   { test.Parallel(); mirrorMutant(test, "stale header") }
func TestMissingMirrorFile(test *testing.T)   { test.Parallel(); mirrorMutant(test, "missing file") }
func TestStaleMirrorRule(test *testing.T)     { test.Parallel(); mirrorMutant(test, "stale rule") }

func TestUnlistedAdamicMirrorHeader(test *testing.T) {
	test.Parallel()
	mirrorMutant(test, "adamic header")
}

func TestUnlistedTestMirrorRule(test *testing.T) { test.Parallel(); mirrorMutant(test, "test rule") }
func TestUnlistedCoreMirrorRule(test *testing.T) { test.Parallel(); mirrorMutant(test, "core rule") }

func TestStaleEvidenceMirrorRule(test *testing.T) {
	test.Parallel()
	mirrorMutant(test, "stale evidence")
}
