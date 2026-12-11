package lower

import (
	"strconv"
	"strings"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// wholeObjectCopy is a value read whole: copied into another object, an object spread's source or
// an Object.assign source, which checkViewCopies decides, or read field by field by a reader, which
// names it (encodeJson), and which checkViewWidenedReads decides with what the value holds. A rest
// binding copies whole too, and destructuring refuses it before it lowers (destructureFrom).
type wholeObjectCopy struct {
	node   *ast.Node
	source ir.Expression
	copied *checker.Type
	reader string
}

// A checked view's fields are checked where they're read, under the view's receiver type
// (CheckedFieldKey). A whole-object copy makes an object whose fields are no view's, so it would
// move a lying layout's fields as the types the view claims, unchecked. Until a copy checks each
// field it moves, a copy of a value of a view's receiver type is NotYet. Views register as their
// casts lower, so this is decided once lowering is done: a copy lowered before its view's cast is
// judged by the same registry. A copy through another type that names a checked field is NotYet
// too when the value may be a viewed allocation, as checkLazyViewReads' field-name fallback is.
func (lowering *lowering) checkViewCopies() error {
	if len(lowering.wholeObjectCopies) == 0 {
		return nil
	}
	receivers := map[int]bool{}
	names := map[string]bool{}
	for key := range lowering.result.CheckedFields {
		// A record's field is checked under its bare name, and is no view's.
		receiver, name, keyed := strings.Cut(key, ":")
		id, parseError := strconv.Atoi(receiver)
		if !keyed || parseError != nil {
			continue
		}
		receivers[id] = true
		names[name] = true
	}
	if len(receivers) == 0 {
		return nil
	}
	var graph *allocationFlowGraph
	var viewed map[int]bool
	unknown := len(lowering.result.ViewOrigins) == 0
	for _, copied := range lowering.wholeObjectCopies {
		if lowering.firstLinkSkips(copied.node) {
			continue
		}
		if copied.reader != "" {
			continue
		}
		if view := lowering.checkedViewType(copied.copied, receivers); view != nil {
			return lowering.notYet(
				copied.node,
				"a whole-object copy of a value of checked view type "+lowering.checker.TypeToString(view),
			)
		}
		named := false
		for _, property := range lowering.checker.GetPropertiesOfType(
			lowering.checker.GetNonNullableType(copied.copied),
		) {
			named = named || names[property.Name()]
		}
		if !named {
			continue
		}
		if graph == nil {
			var reachUnknown bool
			graph, viewed, reachUnknown = lowering.viewedAllocations(lowering.result, false)
			unknown = unknown || reachUnknown
		}
		reaches := graph.ReachingAllocations(copied.source)
		demanded := unknown || reaches.Unknown
		for _, site := range reaches.Sites {
			demanded = demanded || viewed[site]
		}
		if demanded {
			return lowering.notYet(copied.node, "a whole-object copy of a value of type "+
				lowering.checker.TypeToString(copied.copied)+
				" that may hold a checked view's value")
		}
	}
	return nil
}

// checkedViewType is the view receiver type a copied value's type is, or holds as a union or
// intersection member, or nil.
func (lowering *lowering) checkedViewType(copied *checker.Type, receivers map[int]bool) *checker.Type {
	if receivers[lowering.viewFieldReceiverTypeId(nil, copied)] {
		return copied
	}
	present := lowering.checker.GetNonNullableType(lowering.concrete(copied))
	if present.Flags()&(checker.TypeFlagsUnion|checker.TypeFlagsIntersection) != 0 {
		for _, member := range present.Types() {
			if view := lowering.checkedViewType(member, receivers); view != nil {
				return view
			}
		}
	}
	return nil
}
