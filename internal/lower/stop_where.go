package lower

import "github.com/microsoft/TypeScript/tsc/shim/ast"

// A judging pass's stop names where it lies through stopWhere, so a first-link lowering places it in a unit and
// traps that unit (firstLinkPass), where a stop naming only the file was a Gap that gave up the rest of the
// pass: checkAccessorSpreads and checkRangeUnionReads did on tsc (#nxb3xh1). stop_where_source_test.go holds
// every judging pass's stops to it.

// stopSite is what a judging pass knows of where its stop lies: the node it met, a where it read, the function
// whose body holds the stop, or the statement of Main that does. function and statement are -1 when unknown.
type stopSite struct {
	node      *ast.Node
	where     string
	function  int
	statement int
}

// stopWhere is where a judging pass's stop lies, inside a unit, or the unit's own declaration when the stop is
// about the unit as a whole: the node's where; else where, when it names a position; else the declaration the
// function's body was lowered from, or, for a helper, the unit that made it; else the top-level statement whose IR
// holds that statement of Main, by where firstLinkMainAt finds each now. Otherwise, in a first-link lowering, it's
// "", no site: never the file alone and never a module's node, which name no unit. An empty where is unplaced, so the lowering records the stop as a Gap
// and the pass's judgment as abandoned, which fails closed. Any other lowering has nothing to place, and its stop
// keeps the words it always had, the file alone (l.result.Source), never a message that names no site. Only a
// first-link lowering records where each top-level statement's IR lies, so a statement of Main is placed in no
// other.
func (l *lowering) stopWhere(site stopSite) string {
	if site.node != nil && site.node.Kind != ast.KindSourceFile {
		return l.program.Where(site.node)
	}
	if _, _, _, positioned := firstLinkSite(site.where); positioned {
		return site.where
	}
	if declaration := l.functionNodes[site.function]; site.function >= 0 && declaration != nil {
		return l.program.Where(declaration)
	}
	// A helper has no declaration; its code is the unit's whose lowering made it (first_link_helpers.go), a
	// range_field_read's checkRangeUnionReads stop on tsc, which named no site. In a first link it's its first live
	// owner's (stopWheres).
	if maker := l.firstLinkHelperUnits[site.function]; site.function >= 0 && maker != nil {
		if l.firstLinkTraps {
			return l.stopWheres(site)[0]
		}
		return l.program.Where(maker)
	}
	if site.statement >= 0 {
		for statement := range l.firstLinkMain {
			if start, length, placed := l.firstLinkMainAt(statement); placed && start <= site.statement && site.statement < start+length {
				return l.program.Where(statement)
			}
		}
	}
	if !l.firstLinkTraps {
		return l.result.Source
	}
	return ""
}

// stopWheres is where a judging pass's stop at site lies, as stopWhere, but in a first-link lowering a stop in a
// helper's code is where each of the helper's live owners lies (firstLinkHelperOwnerWheres): the unit that made it
// may be trapped already, by an earlier pass, while a live unit still uses its code, so a stop placed there would
// be an Echo that gives the pass's judgment up, as checkRangeUnionReads did at utilities.ts:8630:39 on tsc, where a
// helper of formatStringFromArgs' closure has live callers (#wavembw wall 14, Compiler's ruling). A pass that gathers
// its stops makes one at each owner, so firstLinkPass traps them all in one run and the helper is stubbed with them;
// a pass that stops at its first takes the first live owner, through stopWhere. A helper some use of which lies in
// no unit has no whole owner list, so its stop is unplaced, "", a Gap. A helper whose owners are all trapped,
// stubbed already, is its maker's, as in any other lowering, which places it there.
func (l *lowering) stopWheres(site stopSite) []string {
	if !l.firstLinkTraps || site.node != nil && site.node.Kind != ast.KindSourceFile || site.function < 0 || l.functionNodes[site.function] != nil || l.firstLinkHelperUnits[site.function] == nil {
		return []string{l.stopWhere(site)}
	}
	if _, _, _, positioned := firstLinkSite(site.where); positioned {
		return []string{site.where}
	}
	wheres, placed := l.firstLinkHelperOwnerWheres(site.function)
	if !placed {
		return []string{""}
	}
	if len(wheres) == 0 {
		return []string{l.program.Where(l.firstLinkHelperUnits[site.function])}
	}
	return wheres
}
