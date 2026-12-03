package javascript

import (
	"encoding/json"
	"fmt"
	"github.com/system-inc/adamic/internal/ir"
	"strconv"
	"strings"
)

// viewUntaggedUnionsRuntime selects an untagged union's member by its tags, through the shared probe and match.
const viewUntaggedUnionsRuntime = `
const adamicViewUntaggedUnionSelect = (snapshot, members, probe, match, expression, declared) => {
 if (snapshot.kind === 'object' && snapshot.value !== null && snapshot.value !== undefined && match !== undefined) {
  for (const member of members) {
   if (!member.contract) continue;
   let candidate = true;
   for (const tag of member.tags) {
    const slot = probe === undefined ? undefined : probe(snapshot, tag.field);
    if (slot === undefined || !slot.present || !slot.initialized ||
        !tag.allowed.some(allowed => allowed.literal && allowed.kind === slot.snapshot.kind && allowed.value === slot.snapshot.value)) {
     candidate = false; break;
    }
   }
   if (!candidate) continue;
   if (match({kind:'object', contract:member.contract}, snapshot)) return member.contract;
  }
 }
 return adamicViewMixedUnionSelect(snapshot, [], undefined, expression, declared);
};
`

// UntaggedUnionRuntime consumes shared non-panicking probes and membership
// adapters. Dispatch must preserve the returned contract on subsequent reads.
func UntaggedUnionRuntime() string { return viewUntaggedUnionsRuntime }

// The closure representation is ir.Closure's number, spelled from Go so the runtime can't drift from it.
var viewUntaggedPlainRuntime = `
const adamicUntaggedPlainSelect = (value, contracts, id, expression, declared, element = false) => {
 if(value===undefined && contracts[id-1]?.Undefined) return element ? true : 0;
 // A class constructor keeps its stop in a union a callable could stand in: a callable or closure member,
 // or one native's table names unknown (a nominal or unsupported one), as plain_union_holds_callable reads it.
 const callable=(union)=>(union?.Members || []).some(member=>{const held=contracts[member-1];return held===undefined || held.Kind===0 || held.Kind===5 || held.Of===` + strconv.Itoa(int(ir.Closure)) + ` || !!held.Nominal || (!!held.Unsupported && held.Unsupported!=='untagged object union');});
 // statics reads a class constructor its contract admitted (StaticsAdmitted): a data static on its chain, its own
 // or a base's, as native's static_own_slot walks it (adamicViewStaticField). An object's is own data only.
 const slot = (object,name,statics=false) => {
  if(statics && adamicViewConstructor(object)) return adamicViewStaticField(object,name);
  if(object===null || typeof object!=='object' || object instanceof Map) return undefined;
  const field=Object.getOwnPropertyDescriptor(object,name);
  if(field===undefined || !Object.hasOwn(field,'value') || adamicFieldReadiness.get(object)?.has(name)) return undefined;
  return field;
 };
 const active=new Map();
 const matches=(value,id,depth=0,statics=true)=>{
  // A defined value can only use the non-undefined arm of this optional union.
  // Resolve it in this frame, leaving branching unions to ordinary backtracking.
  const optional=contracts[id-1];
  if(value!==undefined && optional?.Kind===4 && (!optional.Unsupported || optional.Unsupported==='untagged object union') && !optional.Nominal && optional.Members?.length===2){
   const [left,right]=optional.Members;
   if(contracts[left-1]?.Kind===7){id=right;depth++;}
   else if(contracts[right-1]?.Kind===7){id=left;depth++;}
  }
  const reference=value!==null && (typeof value==='object' || typeof value==='function' && adamicViewConstructor(value));
  let seen=reference ? active.get(value) : undefined;
  if(seen?.has(id)) return true;
  if(reference){if(seen===undefined){seen=new Set();active.set(value,seen);}seen.add(id);}
  try {
  const contract=contracts[id-1];
  if(contract===undefined || (contract.Unsupported && contract.Unsupported!=='untagged object union') || contract.Nominal) return false;
  if(value===undefined && (contract.Undefined || contract.Kind===7)) return true;
  if(contract.Kind===1){
   const wanted=contract.Of===1 || contract.Of===7?'number':contract.Of===2 || contract.Of===9?'boolean':contract.Of===3?'string':'unknown';
   if(typeof value!==wanted) return false;
   return !contract.Allowed?.length || contract.Allowed.some(literal=>value===(literal.Of===1?literal.Number:literal.Of===2?literal.Boolean:literal.String));
  }
  if(contract.Kind===5){
   if(!contract.Result && !contract.DiscardResult) return false;
   const parameters=(contract.Parameters || []).map(id=>contracts[id-1]?.Of || 0);
   const expected={parameters,result:contract.DiscardResult?255:contracts[contract.Result-1]?.Of || 0};
   const recorded=adamicUntaggedCallableRecorded(value);
   if(contract.ProducerCertified && !(contract.Functions || []).includes(recorded?.function)) return false;
   return adamicViewCallableSignaturesMatch(recorded,expected);
  }
  if(contract.Kind===3) return Array.isArray(value) && !adamicTupleObjects.has(value);
  if(contract.Kind===6) return value===null;
  if(contract.Kind===7) return value===undefined;
  if(contract.Kind===4){for(const member of contract.Members || []){if(matches(value,member,depth+1,!callable(contract))) return true;}return false;}
  if(contract.Kind===2 && contract.Of===10) return value!==null && (typeof value==='object' || typeof value==='function' || value instanceof AdamicClosure);
  // A class constructor stands for an object whose contract admits one, outside a union a callable could
  // stand in, when every required field is a data static it holds, its own or a base's, and no optional one
  // is a name the walk refuses (an accessor, a builtin only a base declares): only an absent one may be missing.
  // A tagged contract returns before the fields loop below, so the optional fields are asked here.
  const admitted=statics && contract.Kind===2 && contract.StaticsAdmitted===true && adamicViewConstructor(value) && (contract.Fields || []).every(field=>slot(value,field.Name,true)!==undefined || field.Optional && adamicViewStaticAbsent(value,field.Name));
  if(!admitted && (contract.Kind!==2 || value===null || typeof value!=='object' || (Array.isArray(value) && !adamicTupleObjects.has(value)) || value instanceof Map)) return false;
  if(contract.FixedTuple && (!Array.isArray(value) || !adamicTupleObjects.has(value) || value.length !== contract.Tuple.length)) return false;
  const fields=contract.Fields || [];
  const ownKind=fields.find(field=>field.Name==='kind' && !field.Optional && contracts[field.Contract-1]?.Kind===1 && [1,2,3].includes(contracts[field.Contract-1]?.Of));
  if(ownKind){const actual=slot(value,'kind',admitted);return actual!==undefined && matches(actual.value,ownKind.Contract,depth+1);}
  const tags=fields.filter(field=>!field.Optional && contracts[field.Contract-1]?.Kind===1 && contracts[field.Contract-1]?.Allowed?.length);
  if(tags.length) return tags.every(field=>{const actual=slot(value,field.Name,admitted);return actual!==undefined && matches(actual.value,field.Contract,depth+1);});
  // An optional field is absent where the object has no own key, or a class constructor holds nothing under the name.
  for(const field of fields){const actual=slot(value,field.Name,admitted);if(!(actual===undefined ? field.Optional && (admitted ? adamicViewStaticAbsent(value,field.Name) : !Object.hasOwn(value,field.Name)) : matches(actual.value,field.Contract,depth+1))) return false;}
  return true;
  } finally {if(reference){seen.delete(id);if(seen.size===0) active.delete(value);}}
 };
 if(element) return matches(value,id);
 if(contracts[id-1].FixedTuple && matches(value,id)) return id;
 for(const member of contracts[id-1].Members || []){if(matches(value,member,0,!callable(contracts[id-1]))) return member;}
 panic('field read failed: '+expression+' matches no member of '+declared+'; expected '+declared+', found '+(value===null?'null':value===undefined?'undefined':Array.isArray(value)?'array':value instanceof Map?'Map':adamicTypeOf(value)));
};
`

// Named handoff to shared union dispatch. The wrapper evaluates its operand once
// and every later field read still uses the shared readiness/type checks.
func (javascriptEmitter *emitter) viewUntaggedObjectUnion(property ir.Property, value string) string {
	if property.ViewType == "" && property.ViewContract > 0 {
		property.ViewType = javascriptEmitter.program.ViewContracts[property.ViewContract-1].Name
	}

	encoded, encodeError := json.Marshal(javascriptEmitter.program.ViewContracts)
	if encodeError != nil {
		// Invariant: a view contract holds strings, integers, booleans and literal numbers, which a literal type
		// spells only finite, so it always encodes as JSON.
		panic(encodeError)
	}
	return fmt.Sprintf(
		"((adamicUntaggedValue) => { %s; adamicUntaggedPlainSelect(adamicUntaggedValue, %s, %d, %s, %s); return adamicUntaggedValue; })(%s)",
		unionCallableShapeRuntime+
			viewUntaggedPlainRuntime+
			"; const adamicUntaggedCallableRecorded=(value)=>"+
			javascriptEmitter.unionCallableRecorded("value"),
		string(encoded),
		property.ViewContract,
		quote(property.View),
		quote(property.ViewType),
		value,
	)
}

func (javascriptEmitter *emitter) untaggedCallableUnionExpected(
	property ir.Property,
	recorded, fallback string,
) string {
	id := property.ViewContract
	if id <= 0 || int(id) > len(javascriptEmitter.program.ViewContracts) {
		return fallback
	}
	root := javascriptEmitter.program.ViewContracts[id-1]
	if root.Kind != ir.ViewUnion || root.Of != ir.Closure || len(root.Members) == 0 {
		return fallback
	}
	choices := []string{}
	for _, child := range root.Members {
		contract := javascriptEmitter.program.ViewContracts[child-1]
		if contract.Kind != ir.ViewCallable || contract.Result == 0 {
			continue
		}
		parameters := make([]ir.Type, len(contract.Parameters))
		masks := make([]uint16, len(parameters)+1)
		known := true
		for index, parameter := range contract.Parameters {
			parameters[index] = javascriptEmitter.program.ViewContracts[parameter-1].Of
			masks[index] = javascriptEmitter.program.ViewContracts[parameter-1].RepresentationMask
			known = known && parameters[index] != 0
		}
		result := javascriptEmitter.program.ViewContracts[contract.Result-1].Of
		if !known || result == 0 {
			continue
		}
		choices = append(choices, unionCallableSignature(parameters, result, root.Name, masks))
	}
	return "((recorded)=>{const choices=[" +
		strings.Join(choices, ",") +
		"];return choices.find(expected=>adamicViewCallableSignaturesMatch(recorded,expected)) || choices[0];})(" +
		recorded +
		")"
}

func (javascriptEmitter *emitter) untaggedCallableRecorded(property ir.Property, recorded, expected string) string {
	id := property.ViewContract
	if id <= 0 || int(id) > len(javascriptEmitter.program.ViewContracts) {
		return recorded
	}
	root := javascriptEmitter.program.ViewContracts[id-1]
	if root.Kind != ir.ViewUnion || root.Of != ir.Closure {
		return recorded
	}
	functions := []int{}
	certified := false
	for _, member := range root.Members {
		contract := javascriptEmitter.program.ViewContracts[member-1]
		certified = certified || contract.ProducerCertified
		functions = append(functions, contract.Functions...)
	}
	if !certified {
		return recorded
	}
	encoded, encodeError := json.Marshal(functions)
	if encodeError != nil {
		// Invariant: a list of integers always encodes as JSON.
		panic(encodeError)
	}
	return "((recorded)=>!adamicViewCallableSignaturesMatch(recorded," +
		expected +
		") || " +
		string(encoded) +
		".includes(recorded?.function) ? recorded : undefined)(" +
		recorded +
		")"
}
