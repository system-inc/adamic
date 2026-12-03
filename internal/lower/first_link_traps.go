package lower

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/system-inc/adamic/internal/ir"
)

// A first-link lowering (Options.FirstLinkTraps) lowers a unit that stops as a trap instead of stopping
// there: its NotYet, its Refused, or a Go panic recovered while it lowered becomes a row of the program's
// Traps and one Panic with Trap set, which ends the program with the first-link prefix and exit 75 when a
// run reaches it. The unit is the innermost function the stop happens in, or a module's top-level
// statement (first_link_units.go), so everything around it lowers on. Nothing is rolled back: what the
// unit's lowering recorded before it stopped stays, and every row after a recovered panic is Suspect.

// firstLinkBody lowers the body of the function at index as lowerBody does. When that stops, it records
// the trap and makes the trap the function's whole body, so the function that met the stop lowers on. Its
// parameters and locals stay as its signature and the stopped lowering left them, and nothing reads them,
// since the trap runs first and never returns. A function inside a unit trapped already lowers as that
// unit's stub, without lowering, and records no second row. Each helper the body's lowering made is noted as
// the function's, stopped or not (first_link_helpers.go).
//
// A body whose unit was trapped while it lowered, by a stop in a body it lowered on the way, an instance of its
// own generic declaration it instantiated among them, ends as the stub too: lowerBody writes the function whole
// as it returns, over the stub the trap put there while it ran, so its own index and every function lowered
// while it ran inside a trapped unit are stubbed again here (#wavembw, wall 12).
func (l *lowering) firstLinkBody(index int, declaration *ast.Node, pending signed) error {
	if stub, trapped := l.firstLinkTrappedAt(declaration); trapped {
		if l.functionNodes == nil {
			l.functionNodes = map[int]*ast.Node{}
		}
		l.functionNodes[index] = declaration
		l.result.Functions[index].Body = []ir.Statement{stub}
		return nil
	}
	from := len(l.result.Functions)
	stub, trapped, firstLinkCatchError := l.firstLinkCatch("Body", declaration, func() error {
		return l.lowerBody(index, declaration, pending.this, pending.defaults, pending.patterns)
	})
	l.firstLinkNoteHelpers(from, declaration)
	if trapped {
		l.firstLinkStubPlaced(declaration, stub)
		l.result.Functions[index].Body = []ir.Statement{stub}
		return firstLinkCatchError
	}
	if stub, trappedSince := l.firstLinkTrappedAt(declaration); trappedSince {
		l.result.Functions[index].Body = []ir.Statement{stub}
		for lowered := from; lowered < len(l.result.Functions); lowered++ {
			if inside := l.functionNodes[lowered]; inside != nil {
				if stub, trapped := l.firstLinkTrappedAt(inside); trapped {
					l.result.Functions[lowered].Body = []ir.Statement{stub}
				}
			}
		}
	}
	return firstLinkCatchError
}

// firstLinkStubPlaced stubs, for a unit that just trapped, every function lowered so far from a declaration inside
// it, the walk a pass's trap makes too (firstLinkStubUnit): a nested function declaration, hoisted and lowered
// before the statement that stopped, a closure, a class's methods, and every instance of a generic declared in it.
// Its code is the unit's, and the trap's stub replaced only the unit's own body, so a whole-program pass over the IR
// met it as live and its stop was an Echo that abandoned the judgment: checkAccessorSpreads in transformRoot's
// copyFileReferenceAsSynthetic and checkViewWidenedReads in emitDetachedComments' isPinnedCommentLocal on tsc
// (#nxb3xh1).
//
// A body's or a statement's trap stubbed only what its own lowering made, from the index it began at, so an instance
// of a generic lowered whole before another instance of the same declaration trapped kept its real body inside a
// trapped unit (#wavembw, wall 12 D): live code no trap stands for, which a run reached as if it were judged, and
// which a whole-program pass met as an Echo that abandoned its judgment, checkCountTargetsCalled in every_3436, an
// instance of core.ts's every, on tsc's first link (J-dk2y46k). The pin's shape is pick<number>, whose own
// recursion is a memo hit, so it lowers whole as pick_0, then pick<string>, whose recursion grows until
// maximumGenericDepth refuses it in a body, which traps pick with pick_0 already made
// (first_link_body_trap_stubs_test.go). A body still lowering writes itself whole as it returns, so firstLinkBody
// stubs it again then. A helper is stubbed by its owners (first_link_helpers.go).
func (l *lowering) firstLinkStubPlaced(unit *ast.Node, stub ir.Panic) {
	for index, declaration := range l.functionNodes {
		l.firstLinkStubDeclared(index, declaration, unit, stub)
	}
}

// firstLinkStatements lowers a module's top-level statements as statements does, each on its own, so a
// statement that stops lowers as its trap and the statements before it still lower.
func (l *lowering) firstLinkStatements(module *ast.SourceFile) ([]ir.Statement, error) {
	lowered, nestedDeclarationsError := l.nestedDeclarations(module.Statements.Nodes)
	if nestedDeclarationsError != nil {
		return nil, nestedDeclarationsError
	}
	// lowerWithElementKey appends this module's body to Main as it stands, so each statement's IR starts
	// where Main ends now, past what the statements before it lowered to (firstLinkMainAt).
	ahead := len(l.result.Main)
	if l.firstLinkMain == nil {
		l.firstLinkMain = map[*ast.Node]firstLinkMainRange{}
	}
	for _, node := range module.Statements.Nodes {
		statements, firstLinkStatementError := l.firstLinkStatement(node)
		if firstLinkStatementError != nil {
			return nil, firstLinkStatementError
		}
		l.firstLinkMain[node] = firstLinkMainRange{start: ahead + len(lowered), length: len(statements)}
		lowered = append(lowered, statements...)
	}
	return lowered, nil
}

// firstLinkStatement lowers one top-level statement. When that stops, it records the trap and lowers the
// statement as the trap alone, so main's run ends there, as the stop would have ended the lowering. A
// statement trapped already lowers as its stub. A function declaration's own unit is its body, which
// firstLinkBody stubs, so its statement lowers as it always does. Each helper the statement's lowering made
// outside any body is noted as the statement's (first_link_helpers.go).
func (l *lowering) firstLinkStatement(node *ast.Node) ([]ir.Statement, error) {
	if stub, trapped := l.firstLinkStubs[node]; trapped && !firstLinkFunctionUnit(node) {
		return []ir.Statement{stub}, nil
	}
	var statements []ir.Statement
	from := len(l.result.Functions)
	stub, trapped, firstLinkCatchError := l.firstLinkCatch("Statement", node, func() error {
		var statementError error
		statements, statementError = l.statement(node)
		return statementError
	})
	l.firstLinkNoteHelpers(from, node)
	if trapped {
		l.firstLinkStubPlaced(node, stub)
		return []ir.Statement{stub}, nil
	}
	return statements, firstLinkCatchError
}

// firstLinkSignature writes the signature of a module function as declareModule does. When that stops, it
// records the trap, makes the trap the function's body, and names the function in signatureTraps, so every
// reference to it stops where it's met (signatureTrap) and declareModule never lowers its body.
func (l *lowering) firstLinkSignature(index int, declaration *ast.Node) error {
	stub, trapped, firstLinkCatchError := l.firstLinkCatch("Signature", declaration, func() error {
		return l.signature(index, declaration, -1)
	})
	if trapped {
		if l.signatureTraps == nil {
			l.signatureTraps = map[*ast.Symbol]string{}
		}
		// firstLinkCatch has just recorded the signature's row.
		l.signatureTraps[l.symbol(declaration.Name())] = firstLinkMessage(l.traps[len(l.traps)-1])
		l.result.Functions[index].Body = []ir.Statement{stub}
	}
	return firstLinkCatchError
}

// firstLinkStatics makes a class's statics as declareModule does. When that stops, the class's statement
// is trapped, so main's run ends where the class is declared, and every function inside it lowers as the
// stub. A class trapped already makes none: its row was written when it was trapped, and its code never
// lowers (firstLinkInside).
func (l *lowering) firstLinkStatics(statement *ast.Node) error {
	if _, trapped := l.firstLinkTrappedAt(statement); trapped {
		return nil
	}
	_, _, firstLinkCatchError := l.firstLinkCatch("Statics", statement, func() error {
		_, staticInstanceError := l.staticInstance(statement)
		return staticInstanceError
	})
	return firstLinkCatchError
}

// signatureTrap is the NotYet a reference to a module function whose signature trapped stops with, so the
// unit holding the reference traps where it's met; nil for any other symbol.
func (l *lowering) signatureTrap(node *ast.Node, symbol *ast.Symbol) error {
	message, trapped := l.signatureTraps[symbol]
	if !trapped {
		return nil
	}
	return l.notYet(node, "a reference to "+symbol.Name+", whose signature trapped: "+message)
}

// firstLinkCatch runs one step of a unit's lowering. When it stops, by a NotYet, a Refused, any other error
// or a Go panic, it records the row with phase, traps unit, and returns its stub. A context's cancellation
// or deadline is returned, as main would return it.
func (l *lowering) firstLinkCatch(
	phase string,
	unit *ast.Node,
	run func() error,
) (stub ir.Panic, trapped bool, firstLinkCatchError error) {
	// The lowering puts these back when it returns an error, but not when it panics.
	outer, outerThis, outerIndex, outerClosures := l.function, l.this, l.functionIndex, l.closures
	defer func() {
		recovered := recover()
		if recovered == nil && firstLinkCatchError == nil {
			return
		}
		row, stopped := l.firstLinkRow(recovered, firstLinkCatchError, phase, unit, unit)
		if !stopped {
			return
		}
		l.function, l.this, l.functionIndex, l.closures = outer, outerThis, outerIndex, outerClosures
		stub, trapped, firstLinkCatchError = l.firstLinkRecord(row, unit), true, nil
	}()
	return ir.Panic{}, false, run()
}

// firstLinkRow is the row of a stop, by its error or by the Go panic recovered while it ran: Unit names
// unit, or is empty when the stop has none. An error that's neither a NotYet nor a Refused, a compiler bug
// among them, is a stop of kind "Error" in a first-link lowering, a wall the run names rather than one that
// ends it. A panic or such an error carries no site of its own, so it's at site. A context's cancellation or
// deadline is no stop, and no row, so the caller returns it.
func (l *lowering) firstLinkRow(recovered any, sourceError error, phase string, site, unit *ast.Node) (ir.Trap, bool) {
	row := ir.Trap{Phase: phase, Suspect: l.firstLinkSuspect ||
		l.firstLinkRewriteSkipped ||
		l.firstLinkJudgmentAbandoned ||
		l.firstLinkRepeatPassed}
	var notYet *NotYet
	var refused *Refused
	switch {
	case recovered != nil:
		row.Kind, row.Reason = "Panic", fmt.Sprint(recovered)
		if site != nil {
			row.Site = l.program.Where(site)
		}
	case errors.As(sourceError, &notYet):
		row.Kind, row.Reason, row.Site = "NotYet", notYet.What, notYet.Where
	case errors.As(sourceError, &refused):
		row.Kind, row.Reason, row.Fix, row.Site = "Refused", refused.What, refused.Fix, refused.Where
	case sourceError == nil ||
		errors.Is(sourceError, context.Canceled) ||
		errors.Is(sourceError, context.DeadlineExceeded):
		return ir.Trap{}, false
	default:
		row.Kind, row.Reason = "Error", sourceError.Error()
		if site != nil {
			row.Site = l.program.Where(site)
		}
	}
	if unit != nil {
		row.Unit = l.firstLinkUnitName(unit)
	}
	return row, true
}

// firstLinkRecord records row and, when the row has a unit, traps it: the unit and everything inside it
// lower as the stub it returns from then on (firstLinkTrappedAt). A row with no unit is a measurement gap,
// and its stub is never used.
func (l *lowering) firstLinkRecord(row ir.Trap, unit *ast.Node) ir.Panic {
	l.traps = append(l.traps, row)
	if row.Kind == "Panic" || row.Kind == "Error" {
		l.firstLinkSuspect = true
	}
	if unit == nil {
		return ir.Panic{}
	}
	stub := ir.Panic{Message: ir.StringConstant{Index: l.constant(firstLinkMessage(row))}, Trap: true}
	if l.firstLinkTrapped == nil {
		l.firstLinkTrapped = map[*ast.Node]bool{}
		l.firstLinkStubs = map[*ast.Node]ir.Panic{}
	}
	l.firstLinkTrapped[unit] = true
	l.firstLinkStubs[unit] = stub
	return stub
}

// firstLinkMessage is what a row's trap writes after the first-link prefix when a run reaches it.
func firstLinkMessage(row ir.Trap) string {
	message := row.Kind + ": " + row.Reason
	if row.Fix != "" {
		message += " (fix: " + row.Fix + ")"
	}
	return message + " at " + row.Site
}

// firstLinkUnit names a trapped function as a Trap's Unit does: its module's path, then its declaration
// chain joined by dots.
func firstLinkUnit(source ir.SourceIdentity) string {
	if len(source.Declaration) == 0 {
		return source.Module
	}
	return source.Module + " " + strings.Join(source.Declaration, ".")
}
