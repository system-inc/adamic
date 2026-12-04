package javascript

// Mark the arrays that Node's regexp producers hand back, preserving their identity.
// A global String.match returns a list of strings instead of one match.
//
// The marks are set at the only four roads that hand a program a match today: exec, a non-global match, a matchAll
// iterator's next, and a for...of over one (javascript.go). Every other road to a match is refused by lowering, each
// one a lift that must mark too, or its match's indices read as any array's (#gt5pbfe, Runtime Performance's
// match-roads census at 2c4d07e4): an array spread of the iterator and a spread into call arguments (collections.go's
// "iterating a value", emitter_arguments_length.go's "a call spreading something other than an array"), Array.from
// (from.go), destructuring the iterator or a for...of binding (collections.go, object.go), new Set over it,
// an explicit [Symbol.iterator]() call (iteration.go), a structural view naming next (optional_widening.go),
// yield* (generators.go), a bracket call of next (prototype.go), and RegExp's [Symbol.match] and [Symbol.matchAll]
// (element_access_fields.go).
const regexpMatchRuntime = `
const adamicRegExpMatches = new WeakSet();
const adamicRegExpMatch = match => {
 if (match !== null) adamicRegExpMatches.add(match);
 return match;
};
const adamicRegExpMatchString = (input, regexp) => {
 const result = input.match(regexp);
 return regexp.global ? result : adamicRegExpMatch(result);
};
const adamicRegExpMatchNext = step => {
 if (!step.done) adamicRegExpMatch(step.value);
 return step;
};
`
