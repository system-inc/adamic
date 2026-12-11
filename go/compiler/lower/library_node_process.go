package lower

import "github.com/microsoft/TypeScript/tsc/shim/checker"

func init() {
	RegisterNodeLibraryMembers(
		"node:os.tmpdir",
		"node:os.platform",
		"node:os.EOL",
		"node:process.process",
		"node:globals.process",
	)
	for _, name := range []string{
		"cwd",
		"chdir",
		"argv",
		"execArgv",
		"env",
		"platform",
		"pid",
		"stdout",
		"stderr",
		"exitCode",
		"exit",
		"memoryUsage",
		"nextTick",
	} {
		RegisterNodeLibraryMembers("node:process.Process."+name, "node:process."+name)
	}
	RegisterNodeLibraryMembers(
		"node:process.MemoryUsage.heapUsed",
		"node:stream.Writable.write",
		"node:net.Socket.write",
	)
	RegisterNodeLibraryMembers("node:perf_hooks.performance", "node:performance.performance")
	for _, name := range []string{"timeOrigin", "now", "mark", "measure", "clearMarks", "clearMeasures"} {
		RegisterNodeLibraryMembers("node:perf_hooks.Performance." + name)
	}
	for _, name := range []string{"name", "entryType", "startTime", "duration"} {
		RegisterNodeLibraryMembers("node:perf_hooks.PerformanceEntry." + name)
	}
	RegisterNodeLibraryMembers(
		"node:perf_hooks.PerformanceMark.entryType",
		"node:perf_hooks.PerformanceMeasure.entryType",
	)
}

// Error.stackTraceLimit is Node's writable frame count on the global Error, 10 by default. Adamic
// refuses .stack, so the count is all a program can observe of it. As with process.platform the
// member isn't registered: a position nodeStackTraceLimitUseRefusal misses falls to the generic NotYet.
const nodeStackTraceLimitMember = "node:globals.ErrorConstructor.stackTraceLimit"

// stdoutHandleSetBlockingValue is the stop's words for setBlocking read off stdout's handle as a value.
const stdoutHandleSetBlockingValue = "a read of process.stdout._handle's setBlocking as a value (Node's needs the handle as its receiver, and a detached call throws)"

// stdoutHandleComputedCall and stdoutHandleBind are stdoutHandleUnheldRefusal's words. The first names
// a computed-key call, so #17pfbkk, which lowers o['m']() as o.m(), finds and lifts it.
const (
	stdoutHandleComputedCall = "a call through a computed key naming setBlocking in a program that reads process.stdout._handle (Node calls the handle's with it as the receiver, and this call would reach it without one)"
	stdoutHandleBind         = "a bind of a field named setBlocking in a program that reads process.stdout._handle (Node's bound call has the handle as its receiver, and this one would reach it without one)"
)

// keyMayNameSetBlocking says whether a key of type key may be the name setBlocking: the string
// literal itself, a union with it among its members, which lowering_element_access_fields.go lowers as one read
// per name (Runtime's must A on #0bxc4jh), or a type parameter or other generic whose base constraint
// may be. A key it can't read that way isn't setBlocking by type, and lowering reads it by its own rules;
// one nested past eight levels is taken to name it.
func keyMayNameSetBlocking(checks *checker.Checker, key *checker.Type, depth int) bool {
	if key == nil {
		return false
	}
	if depth > 8 {
		// A key this deep may still name it, so it fails closed (Runtime's should on #0bxc4jh).
		return true
	}
	switch {
	case key.Flags()&checker.TypeFlagsStringLiteral != 0:
		name, isText := key.AsLiteralType().Value().(string)
		return isText && name == "setBlocking"
	case key.Flags()&checker.TypeFlagsUnion != 0:
		for _, member := range key.Types() {
			if keyMayNameSetBlocking(checks, member, depth+1) {
				return true
			}
		}
		return false
	case key.Flags()&(checker.TypeFlagsTypeParameter|checker.TypeFlagsIndexedAccess|checker.TypeFlagsConditional|
		checker.TypeFlagsIntersection) != 0:
		constraint := checks.GetBaseConstraintOfType(key)
		return constraint != nil && constraint != key && keyMayNameSetBlocking(checks, constraint, depth+1)
	}
	return false
}

func init() {
	refusalRules.register(850, "stdoutHandleSetBlockingRefusal", (*lowering).stdoutHandleSetBlockingRefusal)
	refusalRules.register(851, "stdoutHandleUnheldRefusal", (*lowering).stdoutHandleUnheldRefusal)
}
