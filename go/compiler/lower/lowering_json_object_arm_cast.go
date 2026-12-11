package lower

import (
	"github.com/microsoft/TypeScript/tsc/shim/checker"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// jsonObjectArmCast is the arm a cast from a JSON recovery value to its record picks, `convertToJson(...) as
// AdamicJsonRecoveryObject` at tsc's commandLineParser.ts (#p98sznv's json-object-arm), or nil. The test, which
// Diagnostics and Optimizer agreed on #712zpvj: a value is the record when it's an object, not null, and no array.
// That's Adamic.md#enums.array-is-array-axiom's false side with its index-only arm amendment (arrayExcludedIndexArm,
// #gcec0bx), so the target must be exactly one member of the source, an index-only record, and every other member must
// fail the test by its run-time kind: an array (no tuple), a string, number or boolean, null or undefined. Any other
// object member fails closed, since the test can't tell two object arms apart. Each key's value is read later through
// the record's own reads; nothing is checked per key at the cast.
func (lowering *lowering) jsonObjectArmCast(source, target *checker.Type) *arrayArm {
	if source.Flags()&checker.TypeFlagsUnion == 0 {
		return nil
	}
	keepsUndefined, keepsNull, targets, plain := lowering.plainNullish(target)
	if !plain || keepsNull || len(targets) != 1 || targets[0].Flags()&checker.TypeFlagsObject == 0 {
		return nil
	}
	record := targets[0]
	found, hasArray, hasUndefined := false, false, false
	for _, member := range source.Types() {
		switch {
		case member == record:
			found = true
		case member.Flags() == checker.TypeFlagsUndefined:
			hasUndefined = true
		case lowering.isArrayType(member) && !checker.IsTupleType(member):
			hasArray = true
		default:
			switch member.Flags() {
			case checker.TypeFlagsNull, checker.TypeFlagsString, checker.TypeFlagsStringLiteral,
				checker.TypeFlagsNumber, checker.TypeFlagsNumberLiteral, checker.TypeFlagsBoolean,
				checker.TypeFlagsBooleanLiteral:
			default:
				return nil
			}
		}
	}
	if !found ||
		!hasArray ||
		!lowering.arrayExcludedIndexArm(record) ||
		lowering.unionCastCause(source.Types(), target) != castArrayArm ||
		!lowering.arrayPredicateDomain(lowering.checker.GetNonNullableType(source)) {
		return nil
	}
	held, heldKnown := lowering.representation(source)
	to, toKnown := lowering.representation(target)
	if !heldKnown || held != ir.Union || !toKnown || to != ir.Record {
		return nil
	}
	return &arrayArm{
		jsonObject:     true,
		keepsUndefined: keepsUndefined,
		dropsUndefined: hasUndefined && !keepsUndefined,
		to:             to,
	}
}

// jsonObjectArmTest tests the kind of a held value. The caller proves that the sole non-null,
// non-array object arm is the record and registers that arm with admitArrayPredicate.
func (lowering *lowering) jsonObjectArmTest(value ir.Expression) ir.Expression {
	object := ir.Binary{
		Operator: ir.Equal,
		Left:     ir.TypeOf{Value: value},
		Right:    ir.StringConstant{Index: lowering.constant("object")},
	}
	notNull := ir.Unary{Operator: ir.Not, Operand: ir.IsNull{Value: value}}
	notArray := ir.Unary{Operator: ir.Not, Operand: ir.ArrayIsArray{Value: value}}
	return ir.Binary{Operator: ir.And, Left: ir.Binary{Operator: ir.And, Left: object, Right: notNull}, Right: notArray}
}
