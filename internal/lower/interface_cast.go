package lower

import (
	"sync/atomic"

	"github.com/microsoft/TypeScript/tsc/shim/ast"
	"github.com/microsoft/TypeScript/tsc/shim/checker"
)

// unionViewHandOffRegistered is the compiler bug of a legacyView that registered a view source or a contract
// before handing its view to the strict engine, which would then build over checks the hand-off left behind.
const unionViewHandOffRegistered = "compiler bug: a union target's checked view registered checks before handing the view to the strict engine"

// checkedFieldAliasAccessor is the stop of a checked field alias whose member is an accessor.
const checkedFieldAliasAccessor = "a checked field alias of an accessor"

// judgeViewAccessCalls, when a test sets it, counts judgeViewAccess's calls, so a pin holds the indexed walk
// to judging each checked access about once however many views a program makes. It's nil outside that test,
// as viewSiteIndexBuilds is, so production's lowerings share no counter (#715zjph).
var judgeViewAccessCalls atomic.Pointer[atomic.Int64]

const checkedFieldAliasNotScalar = "a checked field alias whose field isn't a scalar"

// checkedFieldAliasGap names the first conversion a checked field alias lacks,
// in one order at every site: an optional slot, then an accessor, then a field
// whose representation isn't a plain scalar. Empty means the alias needs none.
func checkedFieldAliasGap(access *ast.PropertyAccessExpression, field *ast.Symbol, scalar bool) string {
	switch {
	case field.Flags()&ast.SymbolFlagsOptional != 0 || access.QuestionDotToken != nil:
		return "a checked field alias of an optional field or through ?."
	case accessorSymbol(field):
		return checkedFieldAliasAccessor
	case !scalar:
		return checkedFieldAliasNotScalar
	}
	return ""
}

func interfaceScalar(proven *checker.Type) bool {
	if proven.Flags()&checker.TypeFlagsUnion != 0 {
		for _, member := range proven.Types() {
			if !interfaceScalar(member) {
				return false
			}
		}
		return true
	}
	return proven.Flags()&(checker.TypeFlagsString|checker.TypeFlagsStringLiteral|checker.TypeFlagsNumber|
		checker.TypeFlagsNumberLiteral|checker.TypeFlagsBoolean|checker.TypeFlagsBooleanLiteral) != 0 &&
		proven.Flags()&(checker.TypeFlagsAny|checker.TypeFlagsUnknown|checker.TypeFlagsIntersection|
			checker.TypeFlagsTypeParameter) == 0
}
