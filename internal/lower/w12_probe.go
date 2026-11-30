package lower

// A probe, never for main (#wavembw, wall 12): with ADAMIC_W11=1 in a first-link lowering, every judgment
// firstLinkPass abandons at a Gap, an Echo or an Error prints what caused it, on W12 lines: the pass, the stop's
// kind, site, unit and reason, which of firstLinkPass's rules fired and why, and the Go stack that made the stop
// where one was recorded (a gathered finding, checkRangeUnionReads' and checkCountTargetsCalled's stops). A stop
// in a function prints what the function is: declared or a helper, its maker and owners, trapped or not. Before
// checkFlowLiveness runs, every function a flow graph took to never run that is named now prints, with what
// names it and the stack of the graph that took it dead.

import (
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// w12Stacks is the Go stack each stop was made with, by its text, and w12Dead the return addresses of the graph
// build that first took each function to never run.
var (
	w12Lock    sync.Mutex
	w12Stacks  = map[string]string{}
	w12Dead    = map[int][]uintptr{}
	w12Details = map[string]int{}
)

// w12NoteStack keeps the stack making stop, the first time its text is met.
func w12NoteStack(stop error) {
	if !w11On || stop == nil {
		return
	}
	text := stop.Error()
	w12Lock.Lock()
	defer w12Lock.Unlock()
	if _, known := w12Stacks[text]; known {
		return
	}
	stack := make([]byte, 1<<16)
	stack = stack[:runtime.Stack(stack, false)]
	w12Stacks[text] = string(stack)
}

// w12Cause prints the cause of an abandonment firstLinkPass is about to record for pass at row, the stop it
// took the row from, the unit the stop placed in, and rule, which of its rules fired and why.
func (l *lowering) w12Cause(pass string, row ir.Trap, stop error, unit *ast.Node, rule string) {
	if !w11On || !l.firstLinkTraps {
		return
	}
	placed := "none"
	if unit != nil {
		_, trapped := l.firstLinkTrappedAt(unit)
		placed = fmt.Sprintf("%s trapped=%t", l.firstLinkUnitName(unit), trapped)
	}
	fmt.Fprintf(os.Stderr, "W12 CAUSE pass=%s row=%s placed=%q rule=%q\n", pass, w12Cut(fmt.Sprintf("%+v", row), 600), placed, rule)
	text := ""
	if stop != nil {
		text = stop.Error()
	}
	fmt.Fprintf(os.Stderr, "W12 TEXT pass=%s %s\n", pass, w12Cut(text, 1200))
	w12Lock.Lock()
	stack, known := w12Stacks[text]
	w12Lock.Unlock()
	if !known {
		fmt.Fprintf(os.Stderr, "W12 STACK pass=%s (none recorded: the stop was returned whole, not gathered or noted)\n", pass)
		return
	}
	lines := strings.Split(stack, "\n")
	if len(lines) > 81 {
		lines = lines[:81]
	}
	for _, line := range lines {
		fmt.Fprintf(os.Stderr, "W12 STACK pass=%s %s\n", pass, line)
	}
}

// w12GapRule is why firstLinkPass took a stop at site, placed in unit, as a Gap: a site the pass stopped at
// before, or one no unit holds, and then why it's unplaced.
func (l *lowering) w12GapRule(site string, unit *ast.Node, seen bool) string {
	if seen {
		placed := "no unit"
		if unit != nil {
			_, trapped := l.firstLinkTrappedAt(unit)
			placed = fmt.Sprintf("%s, trapped=%t", l.firstLinkUnitName(unit), trapped)
		}
		return "Gap: a repeat, this pass stopped at this site in an earlier run, and it places in " + placed
	}
	file, line, column, parsed := firstLinkSite(site)
	if !parsed {
		return fmt.Sprintf("Gap: unplaced, the site %q doesn't parse as file:line:col", site)
	}
	modules, err := l.moduleOrder(l.entry)
	if err != nil {
		return "Gap: unplaced, the module order can't be read: " + err.Error()
	}
	for _, module := range modules {
		unit := l.firstLinkPlace(module, site)
		if unit == nil {
			continue
		}
		_, recorded := l.firstLinkMain[unit]
		_, _, placedInMain := l.firstLinkMainAt(unit)
		bodies := 0
		for _, held := range l.result.MainModules {
			bodies += held.Statements
		}
		return fmt.Sprintf("Gap: unplaced, the site lies in the top-level statement %s (kind %v, function unit %t), whose IR isn't placed in Main: recorded %t, placed %t, AsyncEntry %d, Main %d, module bodies %d, forwarders %d",
			l.firstLinkUnitName(unit), unit.Kind, firstLinkFunctionUnit(unit), recorded, placedInMain, l.result.AsyncEntry, len(l.result.Main), bodies, len(l.forwarderValues))
	}
	return fmt.Sprintf("Gap: unplaced, no module places %s line %d column %d: a site in no unit or in a file the program doesn't hold", file, line, column)
}

// w12SiteDetail prints, for pass's stop at site, what the function or statement holding it is, the first 10
// times a pass prints one.
func (l *lowering) w12SiteDetail(pass string, site stopSite) {
	if !w11On || !l.firstLinkTraps {
		return
	}
	w12Lock.Lock()
	w12Details[pass]++
	count := w12Details[pass]
	w12Lock.Unlock()
	if count > 10 {
		return
	}
	if site.function < 0 {
		fmt.Fprintf(os.Stderr, "W12 SITE pass=%s statement %d of Main, at %q\n", pass, site.statement, l.stopWhere(site))
		return
	}
	function := site.function
	declaration := l.functionNodes[function]
	stub := firstLinkStubBody(l.result.Functions[function].Body)
	if declaration != nil {
		_, trapped := l.firstLinkTrappedAt(declaration)
		fmt.Fprintf(os.Stderr, "W12 SITE pass=%s function %d %q declared at %q (unit %s), trapped=%t stub=%t\n", pass, function, l.result.Functions[function].Name, l.program.Where(declaration), l.firstLinkUnitName(declaration), trapped, stub)
		return
	}
	maker, helper := l.firstLinkHelperUnits[function]
	if !helper || maker == nil {
		fmt.Fprintf(os.Stderr, "W12 SITE pass=%s function %d %q has no declaration and no maker (a whole-program pass's), stub=%t\n", pass, function, l.result.Functions[function].Name, stub)
		return
	}
	_, makerTrapped := l.firstLinkTrappedAt(maker)
	fmt.Fprintf(os.Stderr, "W12 SITE pass=%s function %d %q is a helper made by %s at %q, maker trapped=%t, stub=%t\n", pass, function, l.result.Functions[function].Name, l.firstLinkUnitName(maker), l.program.Where(maker), makerTrapped, stub)
	uses := l.firstLinkHelperUses()[function]
	for index, use := range uses {
		if index == 12 {
			fmt.Fprintf(os.Stderr, "W12 OWNER pass=%s ... %d uses in all\n", pass, len(uses))
			break
		}
		switch {
		case use.function >= 0 && l.functionNodes[use.function] != nil:
			_, trapped := l.firstLinkTrappedAt(l.functionNodes[use.function])
			fmt.Fprintf(os.Stderr, "W12 OWNER pass=%s function %d %q (unit %s) trapped=%t\n", pass, use.function, l.result.Functions[use.function].Name, l.firstLinkUnitName(l.functionNodes[use.function]), trapped)
		case use.function >= 0:
			fmt.Fprintf(os.Stderr, "W12 OWNER pass=%s helper %d %q, stub=%t\n", pass, use.function, l.result.Functions[use.function].Name, firstLinkStubBody(l.result.Functions[use.function].Body))
		case use.statement != nil:
			_, trapped := l.firstLinkTrappedAt(use.statement)
			fmt.Fprintf(os.Stderr, "W12 OWNER pass=%s top-level statement %s trapped=%t\n", pass, l.firstLinkUnitName(use.statement), trapped)
		default:
			fmt.Fprintf(os.Stderr, "W12 OWNER pass=%s a reference no unit holds (Main outside every statement, or a program table): live, failing closed\n", pass)
		}
	}
}

// w12NoteDead keeps the return addresses of the graph build that first took function to never run.
func (l *lowering) w12NoteDead(function int) {
	if !w11On {
		return
	}
	w12Lock.Lock()
	defer w12Lock.Unlock()
	if _, known := w12Dead[function]; known {
		return
	}
	stack := make([]uintptr, 24)
	stack = stack[:runtime.Callers(3, stack)]
	w12Dead[function] = stack
}

// w12FlowLiveness prints, before checkFlowLiveness runs, every function a flow graph took to never run that's
// named now, the first 20, each with what refers to it (by firstLinkFunctionFields, which may miss a field
// runningFunctions reads) and the stack of the graph build that took it dead.
func (l *lowering) w12FlowLiveness() {
	if !w11On || !l.firstLinkTraps {
		return
	}
	running := runningFunctions(l.result)
	named := []int{}
	for function, dead := range l.flowDead {
		if dead && function < len(running) && running[function] {
			named = append(named, function)
		}
	}
	sort.Ints(named)
	fmt.Fprintf(os.Stderr, "W12 FLOWDEAD %d functions taken never to run are named now, the first 20 printed\n", len(named))
	if len(named) > 20 {
		named = named[:20]
	}
	// referrers is, for each printed function, what refers to it, found in one walk of the program.
	printed := map[int]bool{}
	for _, function := range named {
		printed[function] = true
	}
	referrers := map[int][]string{}
	note := func(from func() string) func(int) {
		return func(referred int) {
			if printed[referred] && len(referrers[referred]) < 12 {
				referrers[referred] = append(referrers[referred], from())
			}
		}
	}
	for statement, held := range l.result.Main {
		firstLinkFunctionReferences(reflect.ValueOf(held), "", map[uintptr]bool{}, note(func() string { return fmt.Sprintf("Main statement %d", statement) }))
	}
	for other := range l.result.Functions {
		value := reflect.ValueOf(l.result.Functions[other])
		for field := 0; field < value.NumField(); field++ {
			name := value.Type().Field(field).Name
			firstLinkFunctionReferences(value.Field(field), name, map[uintptr]bool{}, note(func() string {
				return fmt.Sprintf("function %d %q's %s", other, l.result.Functions[other].Name, name)
			}))
		}
	}
	for _, function := range named {
		where := "no declaration"
		if declaration := l.functionNodes[function]; declaration != nil {
			where = l.program.Where(declaration)
		} else if maker := l.firstLinkHelperUnits[function]; maker != nil {
			where = "a helper made by " + l.firstLinkUnitName(maker)
		}
		fmt.Fprintf(os.Stderr, "W12 FLOWDEAD function %d %q at %s, stub=%t, named by %q\n", function, l.result.Functions[function].Name, where, firstLinkStubBody(l.result.Functions[function].Body), referrers[function])
		w12Lock.Lock()
		stack := w12Dead[function]
		w12Lock.Unlock()
		frames := runtime.CallersFrames(stack)
		for {
			frame, more := frames.Next()
			if frame.Function != "" {
				fmt.Fprintf(os.Stderr, "W12 FLOWDEAD function %d taken dead by %s %s:%d\n", function, frame.Function[strings.LastIndex(frame.Function, "/")+1:], frame.File[strings.LastIndex(frame.File, "/")+1:], frame.Line)
			}
			if !more {
				break
			}
		}
	}
}

// w12Cut is text cut to size bytes.
func w12Cut(text string, size int) string {
	if len(text) > size {
		return text[:size] + "..."
	}
	return text
}
