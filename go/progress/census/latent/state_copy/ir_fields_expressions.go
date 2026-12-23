package main

// irExpressionFields are the fields of the IR's language expressions: calls, closures, literals, reads, operators
// and the other nodes that aren't a library call or a view.
var irExpressionFields = map[string]irFieldPolicy{
	"Await.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Await.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Await.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Binary.Operator": {
		"Operator",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Binary.Left": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Binary.Right": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BooleanConstant.Value": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BoundClosure.Fixed": {"int", copiedIr, "fixed argument count; immutable scalar"},
	"BoundClosure.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BoundClosure.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BoundClosure.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BoundMethod.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BoundMethod.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BoundMethod.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BoundMethod.Fixed": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BoundMethod.Factory": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Box.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Call.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Call.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Call.Spread": {
		"[]bool",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Call.ArgumentCount": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Call.RestPacked": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Call.ForwardCount": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Call.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Call.Virtual": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Call.Accessor": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Call.Setter": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.Direct": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.Bound": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.BoundName": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.Closure": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CallClosure.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CallClosure.Spread": {
		"[]bool",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CallClosure.FunctionType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CallClosure.ArgumentTypeIds": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CallClosure.Packs": {
		"[]Type",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Coalesce.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Coalesce.Fallback": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Coalesce.Panic": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Coalesce.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Comma.Left": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Comma.Right": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Concat.Parts": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Concat.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Conditional.Condition": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Conditional.WhenTrue": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Conditional.WhenNot": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Conditional.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CounterGuard.Dependencies": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CounterGuard.Bound": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CounterGuard.Step": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CounterGuard.Ascending": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CounterGuard.Inclusive": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CounterGuard.Square": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CounterGuard.MaximumStep": {
		"float64",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Defined.Null": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Defined.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Defined.Message": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DynamicKeyedFunction.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DynamicKeyedFunction.Length": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DynamicKeyedProperty.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"DynamicKeyedProperty.Reflect": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DynamicKeyedProperty.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"DynamicKeyedStop.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DynamicKeyedStop.Message": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DynamicProperty.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"DynamicProperty.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"HasAccessor.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"HasAccessor.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"HasOwn.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"HasOwn.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"HasProperty.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"HasProperty.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"InstanceOf.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"InstanceOf.Class": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"InstanceOf.Exact": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IsNull.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IsNull.AlwaysFalse": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IsUndefined.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IterableOf.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"IterableOf.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"IterableOf.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"JoinEnter.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Labeled.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Labeled.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"FunctionLength.Function": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"FunctionLength.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Logical.Left": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Logical.Right": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Logical.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Logical.KeepTruthy": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"LogicalAssignment.Read": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"LogicalAssignment.Write": {
		"Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"LogicalAssignment.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"LogicalAssignment.KeyNames": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"LogicalAssignment.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"LogicalAssignment.Operator": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MakeClosure.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MakeClosure.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MakeError.Message": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MakeError.Name": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MaybeOf.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MaybeOf.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Null.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectCall.Method": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectCall.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectCall.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectCall.Checked": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectCall.Allowed": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectCall.ElementName": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectTag.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectLiteral.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Record": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectLiteral.SpreadReadiness": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Class": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Spread": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectLiteral.SpreadGetters": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectLiteral.SpreadSite": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Fields": {
		"[]Field",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectLiteral.NoReuse": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.SpreadMaybeUndefined": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Empty": {
		"[]Field",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ObjectLiteral.SpreadWith": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Tuple": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ObjectLiteral.Methods": {
		"[]Method",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"PlaceholderUse.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"PlaceholderUse.Origin": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderUse.Use": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderUse.Path": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderUse.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderUse.CheckArm": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderUse.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewContract": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewTypeId": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewReceiverTypeId": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewWhere": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.HeldWhere": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewOrdinary": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.View": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewType": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ViewAllowed": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Property.Readiness": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Unset": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.UnsetType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Property.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Absent": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Class": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.Method": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.MethodTruthiness": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.SlotDefined": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.NotRecord": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Property.ResolvedWeakHeap": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Read.Local": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Read.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Read.Checked": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Read.Readiness": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Read.Unset": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCall.ElementNullish": {
		"Type",
		copiedIr,
		"scalar nullish representation tag; assignment preserves the complete value contract",
	},
	"RecordCall.Method": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCall.Arguments": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordCall.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCall.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCall.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCall.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordCall.OwnOnly": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCoalesce.Record": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordCoalesce.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordCoalesce.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordCoalesce.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordCoalesce.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordLiteral.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordLiteral.Spread": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordLiteral.Entries": {
		"[]RecordEntry",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordLiteral.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RecordLiteral.GraphTypes": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Truthy.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypeOf.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TypeOf.Null": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Unary.Operator": {
		"Operator",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Unary.Operand": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Undefined.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"UnknownKind.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Unwrap.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Unwrap.Proven": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Void.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Void.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Yield.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Yield.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
}
