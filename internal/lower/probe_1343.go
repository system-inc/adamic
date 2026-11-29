package lower

// Probe, never for main (wall 8, #wavembw): the state of tsc's utilitiesPublic.ts:1343:33 read, jsDoc.tags,
// printed to stderr after every first-link pass and rerun and at every emittability judgment, each line only
// when what it says changed since the last one.

import (
	"fmt"
	"os"
	"strings"

	"github.com/system-inc/adamic/internal/ir"
)

var probe1343LastPass, probe1343LastJudge string

func probe1343(program *ir.Program, tag string, judged func(ir.Property) bool) {
	if program == nil {
		return
	}
	var lines []string
	inspect := func(node any) bool {
		if read, ok := node.(ir.Property); ok && strings.HasSuffix(read.ViewWhere, "utilitiesPublic.ts:1343:33") {
			judgedText := "-"
			if judged != nil {
				judgedText = fmt.Sprint(judged(read))
			}
			lines = append(lines, fmt.Sprintf("view %q absent %v method %v of %v viewReadOf %v contract %v typeid %d receiver %d judged %s", read.View, read.Absent, read.Method, read.Of, viewReadOf(program, read), emittedViewContract(program, read), read.ViewTypeID, read.ViewReceiverTypeID, judgedText))
		}
		return true
	}
	walk(program.Main, inspect)
	for index, function := range program.Functions {
		before := len(lines)
		walk(function.Body, inspect)
		for at := before; at < len(lines); at++ {
			lines[at] = fmt.Sprintf("function %d %q: %s", index, function.Name, lines[at])
		}
	}
	state := strings.Join(lines, " | ")
	if state == "" {
		state = "absent from the program"
	}
	if strings.HasPrefix(tag, "pass ") {
		if state == probe1343LastPass {
			return
		}
		probe1343LastPass = state
	} else {
		key := tag + "\x00" + state
		if key == probe1343LastJudge {
			return
		}
		probe1343LastJudge = key
	}
	fmt.Fprintf(os.Stderr, "P1343 %s: %s\n", tag, state)
}

// probe1343Read prints the read as unemittableCheckedViewRead meets it, when that changed.
func probe1343Read(program *ir.Program, read ir.Property, judged bool) {
	state := fmt.Sprintf("unemittable meets it: view %q absent %v method %v optional %v of %v viewReadOf %v contract %v judged %v", read.View, read.Absent, read.Method, read.Optional, read.Of, viewReadOf(program, read), emittedViewContract(program, read), judged)
	if state == probe1343LastJudge {
		return
	}
	probe1343LastJudge = state
	fmt.Fprintf(os.Stderr, "P1343 %s\n", state)
}
