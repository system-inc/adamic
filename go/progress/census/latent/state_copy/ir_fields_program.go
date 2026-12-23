package main

// irProgramFields are the fields of the program's own structure: Program, Function, Local, Class and the types
// ir.go, the program_* files, function.go and foreign.go declare.
var irProgramFields = map[string]irFieldPolicy{
	"Program.RegExpServedView": {
		"bool",
		copiedIr,
		"scalar proof flag; speculative copies retain the served-program boundary",
	},
	"Function.Foreign": {
		"*Foreign",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"Foreign.Kind": {
		"ForeignKind",
		copiedIr,
		"immutable foreign descriptor scalar, copied by value",
	},
	"Foreign.Class":    {"string", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"Foreign.Selector": {"string", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"Foreign.Arguments": {
		"[]ForeignArgument",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"Foreign.Returns": {
		"NativeType",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"Foreign.Retained": {"bool", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"ForeignArgument.Type": {
		"NativeType",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"ForeignArgument.Parameter": {"int", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"ForeignArgument.Default":   {"string", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"NativeType.Kind": {
		"NativeKind",
		copiedIr,
		"immutable foreign descriptor scalar, copied by value",
	},
	"NativeType.Nullable": {"bool", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"NativeType.Names": {
		"[]string",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"NativeType.Values": {
		"[]int64",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"NativeType.Parameters": {
		"[]NativeType",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"NativeType.Delegate": {
		"*Delegate",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"Delegate.Name": {"string", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"Delegate.Protocols": {
		"[]string",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"Delegate.Methods": {
		"[]DelegateMethod",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"DelegateMethod.Selector": {"string", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"DelegateMethod.Function": {"int", copiedIr, "immutable foreign descriptor scalar, copied by value"},
	"DelegateMethod.Parameters": {
		"[]NativeType",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"DelegateMethod.Returns": {
		"NativeType",
		deepIr,
		"own the foreign descriptor graph and preserve its aliases within the snapshot",
	},
	"Accessor.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Accessor.Getter": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Accessor.Setter": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"AllocateEnvironment.Cells": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArgumentLayout.Fixed": {
		"[]Type",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArgumentLayout.Rest": {
		"[]RestArguments",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ArgumentLayout.Count": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Assign.Local": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Assign.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Assign.Checked": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Assign.Uninitialized": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Binding.Local": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Binding.Field": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Binding.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Block.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Block.Closes": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BoundaryParameter.Schema": {
		"*JsonDecodeSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BoundaryStringTable.Values": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BrandMint.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BrandMint.Target": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"BrandMint.Members": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"BrandMint.Overload": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Break.Depth": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Break.Label": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Case.Tests": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Case.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Class.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Graph": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Source": {
		"SourceIdentity",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Class.Definition": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Base": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Constructor": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Fields": {
		"[]Field",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Class.OwnStart": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.Methods": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Class.Accessors": {
		"[]Accessor",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Class.Literal": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.PublicFields": {
		"[]Field",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Class.Static": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.StaticParent": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Class.StaticFlags": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Continue.Label": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Declare.Uninitialized": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Declare.CopyCell": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Declare.Local": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Declare.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"DispatchCheck.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DispatchCheck.Lookup": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"DispatchCheck.Keys": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Effects.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Effects.Result": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Evaluate.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Export.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Export.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Export.Local": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Field.Nullish": {
		"Type",
		copiedIr,
		"scalar nullish representation tag; assignment preserves the complete value contract",
	},
	"Field.Absent": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Field.Uninitialized": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Field.Unset": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Field.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Field.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Field.Private": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.Labels": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ForOf.Iterable": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ForOf.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.Local": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ForOf.Pattern": {
		"[]Binding",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ForOf.RegexIterator": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.MapPart": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.Key": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.Value": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ForOf.ElementCheck": {
		"*ViewElementCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.SourceLength": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.GraphClosure": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.CheckedUnionNarrow": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.MethodName": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Position": {
		"SourcePosition",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Boundary": {
		"FunctionBoundary",
		deepIr,
		"own parameter slices and return-schema graph; rollback must isolate declaration metadata",
	},
	"Function.Source": {
		"SourceIdentity",
		deepIr,
		"own the declaration ancestry slice while preserving its stable identity strings",
	},
	"Function.Parameters": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.ArgumentsCount": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.ReadsArguments": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.ForwardsArguments": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Receiver": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.OptionalParameters": {
		"SortedMap[int, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.RestElement": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Returns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Async": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.AsyncSite": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.AsyncReturns": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Generator": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Yields": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.ResumeMayThrow": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.Closure": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.Environment": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.NestedParent": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.ForwardedNestedParent": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.FrameEnvironment": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.NestedFrame": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.FrameIdentity": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Function.ReferenceParents": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Function.MayThrow": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"FunctionBoundary.Parameters": {
		"[]BoundaryParameter",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"FunctionBoundary.Return": {
		"*JsonDecodeSchema",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"FunctionTargets.Functions": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"FunctionTargets.Unknown": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"GeneratedType.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"If.Condition": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"If.Then": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"If.Else": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Local.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.GraphCell": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Uninitialized": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Placeholder": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.InitializerExpression": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.UnsetField": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Hoisted": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Type": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Source": {
		"SourceIdentity",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Local.Global": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.NamespaceState": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.NamespaceVarDeclared": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Captured": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Preallocated": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.EnvironmentCell": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.IterationCell": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.NestedFunction": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Ready": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.ExpressionAssigned": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Borrowed": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.ConstantClosure": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.Counter": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Local.CounterGuard": {
		"*CounterGuard",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Loop.Labels": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Loop.Condition": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Loop.Test": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Loop.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Loop.Update": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Loop.CheckAfter": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Loop.PerIteration": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"MainModule.Module": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"MainModule.Statements": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Method.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Method.Function": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NonNullCheck.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NonNullCheck.Expression": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NonNullCheck.Proven": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NonNullCheckCounts.Proven": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NonNullCheckCounts.Checked": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"NonNullCheckCounts.Sites": {
		"[]NonNullCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"OverloadResultCheckCounts.Proven": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"OverloadResultCheckCounts.Checked": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"OverloadResultCheckCounts.Erased": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"OwnFunction.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"OwnFunction.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Panic.Message": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Panic.Trap": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderCheck.Origin": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderCheck.Use": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderCheck.Path": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderCheck.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PlaceholderCheck.Status": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCallCheck.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCallCheck.Function": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCallCheck.Overload": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCallCheck.Directions": {
		"[]PredicateDirectionCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"PredicateCheckCounts.Proven": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCheckCounts.Checked": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCheckCounts.Unobservable": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateCheckCounts.Sites": {
		"[]PredicateCallCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"PredicateDirectionCheck.Direction": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateDirectionCheck.Status": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PredicateDirectionCheck.Reason": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.ProgramRegion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.ProgramTypes": {
		"SortedMap[int, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.GraphTypes": {
		"SortedMap[int, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ViewOrigins": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ViewNarrowings": {
		"[]ViewNarrowing",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ViewContracts": {
		"[]ViewContract",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ViewContractTypes": {
		"SortedMap[int, ViewContractId]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.PlaceholderSources": {
		"SortedMap[string, string]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.PlaceholderViews": {
		"SortedMap[string, string]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.PlaceholderChecks": {
		"[]PlaceholderCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.BrandMints": {
		"[]BrandMint",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.DispatchChecks": {
		"[]DispatchCheck",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.UninitializedFields": {
		"SortedMap[string, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.FactoryFields": {
		"SortedMap[string, string]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.PredicateChecks": {
		"PredicateCheckCounts",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.CheckedFields": {
		"SortedMap[string, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.NonNullChecks": {
		"NonNullCheckCounts",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.OverloadResultChecks": {
		"OverloadResultCheckCounts",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.Generated": {
		"[]*GeneratedType",
		deepIr,
		"own the slice; element pointers retain GeneratedType immutable identity via irPrivateFields",
	},
	"Program.AsyncEntry": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.PlainReceivers": {
		"SortedMap[int, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.WidenedReads": {
		"SortedMap[string, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Source": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.SourceDirectory": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.WriteWheres": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.MainModules": {
		"[]MainModule",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Strings": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.BoundaryStrings": {
		"BoundaryStringTable",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Regexps": {
		"[]RegExpProgram",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Locals": {
		"[]Local",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Functions": {
		"[]Function",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Exports": {
		"[]Export",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Classes": {
		"[]Class",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.MethodTargets": {
		"SortedMap[int, []int]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.StructuralMethodThunks": {
		"SortedMap[int, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.FunctionTypeTargets": {
		"SortedMap[int, []int]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.FixedArgumentSlots": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.RestArgumentSlots": {
		"SortedMap[RestArguments, int]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.RestGraphTypes": {
		"SortedMap[RestArguments, []int]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.Main": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ClosuresMayThrow": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.HiddenRecordKeys": {
		"SortedMap[string, bool]",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ObjectsMayFreeze": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.Traps": {
		"[]Trap",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.TrapRewritesSkipped": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.TrapJudgmentsAbandoned": {
		"[]TrapJudgmentAbandoned",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TrapJudgmentAbandoned.Pass": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TrapJudgmentAbandoned.Site": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TrapJudgmentAbandoned.Why": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.TrapRepeatsPassedOver": {
		"[]TrapRepeatPassedOver",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"TrapRepeatPassedOver.Pass": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TrapRepeatPassedOver.Site": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TrapRepeatPassedOver.Words": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"TrapRepeatPassedOver.Count": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Kind": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Reason": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Fix": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Site": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Unit": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Phase": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Suspect": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Trap.Echo": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.ViewArrayUses": {
		"[]ViewArrayUse",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Program.ViewLegacyNullArrays": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Program.ViewArrayCasts": {
		"[]ViewArrayCast",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordEntry.Key": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordEntry.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RecordStorage.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"RestArguments.Start": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"RestArguments.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Return.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetIndex.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetIndex.Index": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetIndex.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetIndex.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetIndex.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Nullish": {
		"Type",
		copiedIr,
		"scalar nullish representation tag; assignment preserves the complete value contract",
	},
	"SetProperty.DeclaredType": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Record": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Uninitialized": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Unset": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Object": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetProperty.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SetProperty.Class": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Site": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.Define": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SetProperty.ViewReceiverTypeId": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourceIdentity.Module": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourceIdentity.Declaration": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"SourceIdentity.Specialization": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourceIdentity.Role": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourceLine.File": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourceLine.Line": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourcePosition.File": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourcePosition.Line": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"SourcePosition.Column": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Switch.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Switch.Cases": {
		"[]Case",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Switch.Default": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Throw.DirectError": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Throw.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Try.Body": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Try.Catch": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Try.Finally": {
		"[]Statement",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Try.CatchLocal": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Try.HasCatch": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Try.HasFinally": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WriteLine.Stream": {
		"Stream",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"WriteLine.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
}
