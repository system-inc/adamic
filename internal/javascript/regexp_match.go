package javascript

// Mark the arrays that Node's regexp producers hand back, preserving their identity.
// A global String.match returns a list of strings instead of one match.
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
