package native

import "github.com/system-inc/adamic/go/compiler/ir"

// regionVariants is the versions a function is emitted in: every function on the heap, and a
// function that returns fresh again in a region. The region version is handed a region that is never
// `NULL`, so it knows which of its values are in it, and holds those without counting (regionValue);
// the heap version is the function as it was before regions.
func (nativeEmitter *emitter) regionVariants(function int) []bool {
	if nativeEmitter.regions.fresh[function] {
		return []bool{false, true}
	}
	return []bool{false}
}

// regionFunctionName is the C name of a fresh function's region version.
func (nativeEmitter *emitter) regionFunctionName(function int) string {
	return nativeEmitter.functionName(function) + "_in"
}

// regionFor is the region a call to a function that takes one is handed: the one its parent said
// (a statement's region, or the function's own), or none, and then it's the heap version's call.
func (nativeEmitter *emitter) regionFor(call ir.Call) string {
	if nativeEmitter.regions.regionTarget(call) < 0 || nativeEmitter.depth != nativeEmitter.regionCallDepth {
		return ""
	}
	return nativeEmitter.regionCallArgument
}

// regionValue puts an object made in a region in a temporary the statement doesn't own: immortal
// until its region ends, it takes no retain and no release, held in a field or returned.
func (nativeEmitter *emitter) regionValue(value string) string {
	name := nativeEmitter.temporary()
	nativeEmitter.line("adamic_object *%s = %s;", name, value)
	if nativeEmitter.regionValues == nil {
		nativeEmitter.regionValues = map[string]bool{}
	}
	nativeEmitter.regionValues[name] = true
	return name
}

// handRegion evaluates an expression with a region for it, when it's a call to a function that
// takes one; anything else is evaluated as it would be.
func (nativeEmitter *emitter) handRegion(expression ir.Expression, region string) string {
	call, isCall := expression.(ir.Call)
	if region == "" || !isCall || nativeEmitter.regions.regionTarget(call) < 0 {
		return nativeEmitter.value(expression)
	}
	outerDepth, outerArgument := nativeEmitter.regionCallDepth, nativeEmitter.regionCallArgument
	nativeEmitter.regionCallDepth, nativeEmitter.regionCallArgument = nativeEmitter.depth+1, region
	value := nativeEmitter.value(expression)
	nativeEmitter.regionCallDepth, nativeEmitter.regionCallArgument = outerDepth, outerArgument
	return value
}

// regionStatement emits a statement that gets a region: the region before it, and its end after.
func (nativeEmitter *emitter) regionStatement(at *ir.Statement) bool {
	if !nativeEmitter.regions.statements[at] {
		return false
	}
	region := nativeEmitter.temporary()
	nativeEmitter.line("adamic_region %s = ADAMIC_REGION;", region)
	if nativeEmitter.regions.writesReferences([]ir.Statement{*at}) {
		nativeEmitter.line("%s.holds_outside = true;", region)
	}
	outer := nativeEmitter.statementRegion
	nativeEmitter.statementRegion = region
	nativeEmitter.statement(*at)
	nativeEmitter.statementRegion = outer
	nativeEmitter.line("adamic_region_end(&%s);", region)
	return true
}
