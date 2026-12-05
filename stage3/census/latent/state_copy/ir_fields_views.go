package main

// irViewFields are the fields of the IR's checked views and casts: the types views.go, the view_* files,
// checked_cast.go, narrow.go, shape_conformance.go and phantom_member.go declare.
var irViewFields = map[string]irFieldPolicy{
	"AllocationSet.Sites": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"AllocationSet.Unknown": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"AllocationSet.Reasons": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CheckedCast.ViewContract": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CheckedCast.CheckedFields": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CheckedCast.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CheckedCast.Field": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CheckedCast.FieldType": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"CheckedCast.Allowed": {
		"[]Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"CheckedCast.Message": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"FieldTypeCertificate.CheckerType": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"FieldTypeCertificate.DeclaredType": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"FieldTypeCertificate.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Narrow.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"Narrow.To": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Narrow.Checked": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Narrow.Message": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"Narrow.ReferencesMessage": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PhantomMember.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"PhantomMember.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PhantomMember.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"PhantomMember.Failure": {
		"MakeError",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewArrayCast.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewArrayCast.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewArrayCast.OriginStart": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewArrayCast.OriginEnd": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewNarrowing.Origin": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewNarrowing.Value": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewArrayUse.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewArrayUse.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewArrayUse.Whole": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewArrayUse.Member": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Intersection": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.IntersectionTag": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.IntersectionRecursive": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.IntersectionBounded": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.ObjectPresent": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.RepresentationMask": {
		"uint16",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Payload": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.PayloadTypeId": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Unsupported": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.NominalClass": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.NominalBases": {
		"[]string",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.Nominal": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Undefined": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Null": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Kind": {
		"ViewKind",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Allowed": {
		"[]ViewLiteral",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.Fields": {
		"[]ViewFieldContract",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.Members": {
		"[]ViewContractId",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.Key": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.MapReadonly": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.ArrayReadonly": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Element": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.TupleUnion": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.FixedTuple": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.TupleVariable": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.TupleMinimum": {
		"int",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.TupleRest": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Tuple": {
		"[]ViewContractId",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.Functions": {
		"[]int",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.ProducerCertified": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.Parameters": {
		"[]ViewContractId",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewContract.Result": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.DiscardResult": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewContract.StaticsAdmitted": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Array": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewElement.Index": {
		"Expression",
		deepIr,
		"owned container, pointer, or dynamic graph; recursively copy mutable descendants",
	},
	"ViewElement.Relative": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Contract": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.View": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.ViewType": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Element": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Unrelated": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Position": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElement.Certified": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElementCheck.Contract": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElementCheck.Where": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElementCheck.View": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElementCheck.ViewType": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElementCheck.Unrelated": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewElementCheck.Certified": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewFieldContract.Name": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewFieldContract.Contract": {
		"ViewContractId",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewFieldContract.Optional": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewFieldContract.Readonly": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewLiteral.Of": {
		"Type",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewLiteral.String": {
		"string",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewLiteral.Number": {
		"float64",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
	"ViewLiteral.Boolean": {
		"bool",
		copiedIr,
		"scalar or aggregate of immutable values; assignment owns its entire value",
	},
}
