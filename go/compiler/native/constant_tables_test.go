package native

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/system-inc/adamic/go/compiler/ir"
	"github.com/system-inc/adamic/go/compiler/javascript"
	"github.com/system-inc/adamic/go/compiler/native_runtime"
	"github.com/system-inc/adamic/go/tests/helpers/child_guard"
	"github.com/system-inc/adamic/go/tests/helpers/test_deadline"
)

func constantTableWitness(test *testing.T, source, template string, split, sanitize bool) string {
	return constantTableConfiguredWitness(test, source, template, split, sanitize, nil)
}

func constantTableConfiguredWitness(
	test *testing.T,
	source, template string,
	split, sanitize bool,
	configure func(*ir.Program),
) string {
	test.Helper()
	directory := test.TempDir()
	entry := filepath.Join(directory, "tables.a")
	if writeError := os.WriteFile(entry, []byte(source), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	program := namedProgram(test, entry, nil)
	if configure != nil {
		configure(program)
	}
	code := C(program)
	if C(program) != code {
		test.Fatal("constant emission is not deterministic")
	}
	if template != "" && !strings.Contains(code, template) {
		test.Fatal("missing constant template " + template)
	}
	binary := filepath.Join(directory, "tables")
	if buildError := Build(code, binary, native_runtime.Options{
		Split:         split,
		Sanitize:      sanitize,
		Count:         true,
		Jobs:          1,
		ProgramRegion: program.ProgramRegion,
	}); buildError != nil {
		test.Fatal(buildError)
	}
	run := func(name string, arguments ...string) (string, string) {
		test.Helper()
		command := exec.CommandContext(test.Context(), name, arguments...)
		command.Env = append(os.Environ(), "ASAN_OPTIONS=detect_leaks=1", "UBSAN_OPTIONS=halt_on_error=1")
		var out bytes.Buffer
		var errors bytes.Buffer
		if runError := child_guard.CaptureTo(test_deadline.Context(test), command, &out, &errors); runError != nil {
			test.Fatalf("%s: %v\n%s", name, runError, errors.String())
		}
		return out.String(), errors.String()
	}
	truth, _ := run("node", "--disable-warning=ExperimentalWarning", "../../tests/oracle/node/node.mjs", entry)
	actual, stderr := run(binary)
	if actual != truth {
		test.Fatalf("native %q Node %q", actual, truth)
	}
	js := filepath.Join(directory, "program.mjs")
	if writeError := os.WriteFile(js, []byte(javascript.JavaScript(program)), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if actual, _ := run(
		"node",
		"--disable-warning=ExperimentalWarning",
		"../../tests/oracle/node/node.mjs",
		js,
	); actual != truth {
		test.Fatal("JavaScript differs from Node")
	}
	counts := regexp.MustCompile(
		`allocations (\d+) frees (\d+) retains (\d+) releases (\d+) peak (\d+) regions (\d+)`,
	).FindStringSubmatch(stderr)
	if len(counts) != 7 {
		test.Fatalf("missing counts: %s", stderr)
	}
	transform := func(index int) int {
		number, atoiError := strconv.Atoi(counts[index])
		if atoiError != nil {
			test.Fatalf("count %q: %v", counts[index], atoiError)
		}
		return number
	}
	if transform(1) != transform(2)+transform(6) {
		test.Fatalf("unbalanced allocations: %s", stderr)
	}
	if program.ProgramRegion && transform(6) == 0 {
		test.Fatal("Program fixture adopted no storage")
	}
	test.Log(strings.TrimSpace(stderr))
	return code
}
func constantFixture(test *testing.T) string {
	test.Helper()
	data, readError := os.ReadFile("testdata/constant_tables.a")
	if readError != nil {
		test.Fatal(readError)
	}
	return string(data)
}
func TestConstantTablesSplitSanitized(test *testing.T) {
	test.Parallel()
	constantTableWitness(test, constantFixture(test), "static const adamic_value adamic_record_table_", true, true)
}
func TestConstantTablesWholeSanitized(test *testing.T) {
	test.Parallel()
	constantTableWitness(test, constantFixture(test), "static const double adamic_numbers_", false, true)
}
func TestConstantTablesSplitCounted(test *testing.T) {
	test.Parallel()
	constantTableWitness(test, constantFixture(test), "static const adamic_value adamic_record_table_", true, false)
}
func TestConstantTablesWholeCounted(test *testing.T) {
	test.Parallel()
	constantTableWitness(test, constantFixture(test), "static const double adamic_numbers_", false, false)
}
func TestConstantNumbersFreshAndSignedZero(test *testing.T) {
	test.Parallel()
	padding := strings.Repeat(",0", constantNumbers-4)
	constantTableWitness(
		test,
		`function values():number[]{return [1,-0,-2,3`+
			padding+
			`];}const a=values();const b=values();a[0]=99;console.log(a.join(',')+':'+b.join(',')+':'+(a===b).toString());console.log((1/(b[1]??1)).toString());console.log([1e400,-1e400,5e-324,1.7976931348623157e308].join(','));`,
		"static const double adamic_numbers_",
		true,
		true,
	)
}
func TestConstantRecordConstructorsStayBounded(test *testing.T) {
	test.Parallel()
	var fields []string
	var rows []string
	for field := 0; field < 24; field++ {
		fields = append(fields, fmt.Sprintf("field%d:%d", field, field))
	}
	for row := 0; row < 16; row++ {
		rows = append(rows, "{"+strings.Join(fields, ",")+"}")
	}
	code := constantTableWitness(test, "import {panic} from 'adamic';const rows=["+
		strings.Join(rows, ",")+
		"];console.log((rows[7]??panic('missing')).field23.toString());", "", true, true)
	if strings.Contains(code, "adamic_record_table_") {
		test.Fatal("wide record specialized")
	}
	declarations, splitDeclarationsError := splitDeclarations(code)
	if splitDeclarationsError != nil {
		test.Fatal(splitDeclarationsError)
	}
	for _, declaration := range declarations {
		if declaration.function && strings.HasPrefix(declaration.name, "adamic_initialize_") {
			body := code[declaration.tokens[declaration.body].end:declaration.tokens[len(declaration.tokens)-1].start]
			if strings.Count(body, "\n") > 132 {
				test.Fatalf("unbounded constructor %s", declaration.name)
			}
		}
	}
}
func TestConstantRecordsKeepPlacement(test *testing.T) {
	test.Parallel()
	program := &ir.Program{GraphTypes: ir.SortedMap[int, bool]{7: true}}
	emitter := &emitter{program: program}
	field := ir.Field{Name: "value", Value: ir.NumberConstant{Value: 1}}
	for _, literal := range []ir.ObjectLiteral{
		{Record: true, Fields: []ir.Field{field}},
		{ProgramRegion: true, Fields: []ir.Field{field}},
		{GraphTypes: []int{7}, Fields: []ir.Field{field}},
		{Fields: []ir.Field{{Name: "value", Uninitialized: true, Value: field.Value}}},
		{Fields: []ir.Field{{Name: "items", Value: ir.ArrayLiteral{Element: ir.Number, ProgramRegion: true}}}},
	} {
		if _, ok := emitter.constantRecordOf(literal); ok {
			test.Fatalf("specialized placement-sensitive record %+v", literal)
		}
	}
}

func TestConstantEvaluationOrder(test *testing.T) {
	test.Parallel()
	constantTableWitness(
		test,
		`let calls=0;function next():number{calls+=1;return calls;}const base=[1,2];console.log([next(),next(),3].join(',')+':'+calls.toString());console.log([...base,next()].join(','));`,
		"adamic_numbers_",
		true,
		true,
	)
}
func TestConstantNumbersKeepPlacement(test *testing.T) {
	test.Parallel()
	for _, mode := range []struct{ graph, program bool }{{true, false}, {false, true}, {true, true}} {
		emitter := &emitter{program: &ir.Program{GraphTypes: ir.SortedMap[int, bool]{7: true}}}
		types := []int(nil)
		if mode.graph {
			types = []int{7}
		}
		_, ok := emitter.constantArray(ir.ArrayLiteral{
			Element:       ir.Number,
			Elements:      []ir.Expression{ir.NumberConstant{Value: 1}, ir.NumberConstant{Value: 2}},
			GraphTypes:    types,
			ProgramRegion: mode.program,
		})
		if !ok {
			test.Fatal("no numeric template")
		}
		text := emitter.out.String()
		if strings.Contains(text, "adamic_graph_adopt_owned") != (mode.graph && !mode.program) ||
			strings.Contains(text, "adamic_program_adopt_owned") != mode.program {
			test.Fatalf("wrong adoption graph=%t program=%t: %s", mode.graph, mode.program, text)
		}
	}
}

func TestConstantTablesLoopFreshness(test *testing.T) {
	test.Parallel()
	source, readError := os.ReadFile("testdata/constant_tables_fresh.a")
	if readError != nil {
		test.Fatal(readError)
	}
	constantTableWitness(test, string(source), "adamic_record_table_", true, true)
}

// Numeric literals cannot form a cycle by themselves. Annotate the allocation
// site directly to exercise the same graph and Program metadata the emitter reads.
func constantNumbersAdoptionWitness(test *testing.T, programMode bool) {
	test.Helper()
	code := constantTableConfiguredWitness(
		test,
		`const values=[1,2,3];values[0]=9;console.log(values.join(','));`,
		"adamic_numbers_",
		true,
		true,
		func(
			program *ir.Program,
		) {
			const identity = 1 << 29
			program.GraphTypes = ir.SortedMap[int, bool]{identity: true}
			program.ProgramRegion = programMode
			if programMode {
				program.ProgramTypes = ir.SortedMap[int, bool]{identity: true}
			}
			marked := 0
			annotate := func(expression ir.Expression) ir.Expression {
				if literal, ok := expression.(ir.ArrayLiteral); ok && literal.Element == ir.Number {
					literal.GraphTypes = []int{identity}
					literal.ProgramRegion = programMode
					marked++
					return literal
				}
				return expression
			}
			for index, statement := range program.Main {
				switch typed := statement.(type) {
				case ir.Declare:
					typed.Value = annotate(typed.Value)
					program.Main[index] = typed
				case ir.Assign:
					typed.Value = annotate(typed.Value)
					program.Main[index] = typed
				case ir.AllocateEnvironment, ir.Block, ir.Break, ir.Continue, ir.Debugger, ir.Evaluate, ir.ForOf,
					ir.If, ir.Labeled, ir.Loop, ir.Panic, ir.Return, ir.SetIndex, ir.SetProperty, ir.SourceLine,
					ir.Switch, ir.Throw, ir.Try, ir.WriteLine:
					// The fixture's one numeric literal is a declaration's value, and marked's count below holds that.
				}
			}
			if marked != 1 {
				test.Fatalf("annotated %d numeric literals, want 1", marked)
			}
		},
	)
	if strings.Contains(code, " = adamic_graph_adopt_owned(") == programMode ||
		strings.Contains(code, " = adamic_program_adopt_owned(") != programMode {
		test.Fatal("wrong allocation-site adoption")
	}
}
func TestConstantNumbersGraphASan(test *testing.T) {
	test.Parallel()
	constantNumbersAdoptionWitness(test, false)
}

// Not parallel: it sets ADAMIC_PROGRAM_REGION with test.Setenv, which a parallel test may not.
func TestConstantNumbersProgramASan(test *testing.T) {
	test.Setenv("ADAMIC_PROGRAM_REGION", "1")
	constantNumbersAdoptionWitness(test, true)
}

func TestConstantDataSharedAcrossPaths(test *testing.T) {
	test.Parallel()
	emitter := &emitter{program: &ir.Program{}}
	numbers := []ir.Expression{}
	for range 16 {
		numbers = append(numbers, ir.NumberConstant{Value: 1}, ir.NumberConstant{Value: 2})
	}
	if _, ok := emitter.constantArray(ir.ArrayLiteral{Element: ir.Number, Elements: numbers}); !ok {
		test.Fatal("flat template not selected")
	}
	rows := []ir.Expression{}
	offsets := []string{"0"}
	for index := 0; index < 16; index++ {
		rows = append(rows, ir.ObjectLiteral{
			Fields: []ir.Field{{Name: "items", Value: ir.ArrayLiteral{Element: ir.Number, Elements: numbers[:2]}}},
		})
		offsets = append(offsets, strconv.Itoa((index+1)*2))
	}
	emitter.lengthTable(offsets)
	if _, ok := emitter.constantRecords(ir.ArrayLiteral{Element: ir.Object, Elements: rows}); !ok {
		test.Fatal("record template not selected")
	}
	declarations := strings.Join(emitter.declarations, "\n")
	if strings.Count(declarations, "static const double adamic_numbers_") != 1 ||
		strings.Count(declarations, "static const size_t adamic_lengths_") != 1 {
		test.Fatal("identical immutable data has multiple names")
	}
}

func TestConstantNumbersSmallFunctionsInline(test *testing.T) {
	test.Parallel()
	zeros := func(count int) string { return strings.TrimSuffix(strings.Repeat("0,", count), ",") }
	source := fmt.Sprintf(
		`function pair():number[]{return [0,0];}function below():number[]{return [%s];}function boundary():number[]{return [%s];}const moduleValues=[7,8];console.log(pair().length.toString()+':'+below().length.toString()+':'+boundary().length.toString()+':'+moduleValues.join(','));`,
		zeros(constantNumbers-1),
		zeros(constantNumbers),
	)
	var program *ir.Program
	code := constantTableConfiguredWitness(
		test,
		source,
		"adamic_numbers_",
		true,
		true,
		func(built *ir.Program) { program = built },
	)
	declarations, splitDeclarationsError := splitDeclarations(code)
	if splitDeclarationsError != nil {
		test.Fatal(splitDeclarationsError)
	}
	names := &emitter{program: program}
	seen := 0
	for index, function := range program.Functions {
		count, check := map[string]int{
			"pair":     2,
			"below":    constantNumbers - 1,
			"boundary": constantNumbers,
		}[function.Name]
		if !check {
			continue
		}
		for _, declaration := range declarations {
			if !declaration.function || declaration.name != names.functionName(index) {
				continue
			}
			body := code[declaration.tokens[declaration.body].end:declaration.tokens[len(declaration.tokens)-1].start]
			templated := strings.Contains(body, "adamic_initialize_number_table_copy_")
			if count < constantNumbers {
				if templated || strings.Count(body, "adamic_array_push(") != count {
					test.Fatalf("%s must use %d inline pushes", function.Name, count)
				}
			} else if !templated {
				test.Fatal("threshold literal lost its template")
			}
			seen++
		}
	}
	if seen != 3 {
		test.Fatalf("checked %d functions, want 3", seen)
	}
}

// constantRecordRows is count closed records of one layout, as a literal's source text.
func constantRecordRows(count int) string {
	rows := make([]string, count)
	for index := range rows {
		rows[index] = fmt.Sprintf("{value:%d,done:false}", index)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// constantFunctionBodies is each named function's emitted C body, its heap version and, for a
// fresh function, its region version (regionFunctionName).
func constantFunctionBodies(test *testing.T, code string, program *ir.Program, name string) (heap, region string) {
	test.Helper()
	declarations, splitDeclarationsError := splitDeclarations(code)
	if splitDeclarationsError != nil {
		test.Fatal(splitDeclarationsError)
	}
	names := &emitter{program: program}
	for index, function := range program.Functions {
		if function.Name != name {
			continue
		}
		for _, declaration := range declarations {
			if !declaration.function {
				continue
			}
			body := code[declaration.tokens[declaration.body].end:declaration.tokens[len(declaration.tokens)-1].start]
			switch declaration.name {
			case names.functionName(index):
				heap = body
			case names.regionFunctionName(index):
				region = body
			}
		}
	}
	return heap, region
}

// A function's literal of closed records batches into a table and one bounded loop, as a module's
// does, so a large one isn't thousands of stores in one function (#j2qkavx: objects.a's run was
// 10,296 lines, 104 s of clang for wasm32). Every record is fresh: the witness holds it to Node and
// the JavaScript backend under ASan with leak checking, counts balanced, and the mutation shows one
// call's records aren't another's.
func TestConstantRecordsInFunctions(test *testing.T) {
	test.Parallel()
	source := "function rows():{value:number,done:boolean}[]{return " + constantRecordRows(24) + ";}" +
		"const first=rows();const second=rows();const head=first[3];" +
		"if(head!==undefined){head.done=true;head.value=99;}" +
		"let total=0;let done=0;for(const row of first){total+=row.value;if(row.done){done+=1;}}" +
		"for(const row of second){total+=row.value;if(row.done){done+=1;}}" +
		"console.log(total.toString()+':'+done.toString()+':'+first.length.toString());"
	var program *ir.Program
	code := constantTableConfiguredWitness(
		test,
		source,
		"adamic_record_table_",
		true,
		true,
		func(built *ir.Program) { program = built },
	)
	heap, _ := constantFunctionBodies(test, code, program, "rows")
	if !strings.Contains(heap, "adamic_initialize_record_table_copy_") {
		test.Fatal("a function's closed records kept one store a field: rows doesn't call the table copy")
	}
	if strings.Count(heap, "adamic_object_new(") != 0 {
		test.Fatal("rows still makes its records one at a time")
	}
}

// A fresh function's region version makes what it returns in the region it was handed, and
// constantRecords never runs there (Emit on #j2qkavx): the region version of build, whose literal
// holds 20 closed records, keeps ordinary emission while its heap version batches. The emitter-state
// probes pin each condition alone. Mutant (go/compiler/native/testdata/constant-records-region.mutants.md):
// the region refusal dropped, and both the probes and the region version's body go red. No run can see
// the refusal today, since an array literal is never region-made, so this body check is the guard: if
// region_plan.go ever makes array literals in a region, it is what fails first (Emit's should on #j2qkavx).
func TestConstantRecordsStayOutOfRegions(test *testing.T) {
	test.Parallel()
	literal := ir.ArrayLiteral{Element: ir.Object}
	for index := range 16 {
		literal.Elements = append(
			literal.Elements,
			ir.ObjectLiteral{Fields: []ir.Field{{Name: "value", Value: ir.NumberConstant{Value: float64(index)}}}},
		)
	}
	for _, probe := range []struct {
		name  string
		state emitter
		want  bool
	}{
		// constantRecords reads no function, so these probe the region state alone; the source halves of
		// this test and TestConstantRecordsInFunctions pin a real function's emission.
		{"no region state", emitter{}, true},
		{"a fresh function's region version", emitter{inRegion: true}, false},
		{"a literal handed a region", emitter{regionLiteralDepth: 1}, false},
	} {
		state := probe.state
		state.program = &ir.Program{}
		if _, ok := state.constantRecords(literal); ok != probe.want {
			test.Errorf("%s: constantRecords took the table %t, want %t", probe.name, ok, probe.want)
		}
	}
	source := "function build():{rows:{value:number,done:boolean}[]}{return {rows:" + constantRecordRows(20) + "};}" +
		"function count(holder:{rows:{value:number,done:boolean}[]}):number{return holder.rows.length;}" +
		"let total=0;for(let round=0;round<3;round+=1){total+=count(build());}console.log(total.toString());"
	var program *ir.Program
	code := constantTableConfiguredWitness(
		test,
		source,
		"adamic_record_table_",
		true,
		true,
		func(built *ir.Program) { program = built },
	)
	heap, region := constantFunctionBodies(test, code, program, "build")
	if region == "" {
		test.Fatal("build has no region version, so this pin holds nothing: count(build()) must hand it a region")
	}
	if strings.Contains(region, "adamic_initialize_record_table_copy_") {
		test.Fatal("build's region version batched its records into the table")
	}
	if !strings.Contains(heap, "adamic_initialize_record_table_copy_") {
		test.Fatal("build's heap version kept one store a field")
	}
}
