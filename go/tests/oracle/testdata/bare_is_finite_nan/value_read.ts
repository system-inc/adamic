// The global isNaN read as a value, not called, keeps the stop it had before its call lowered (#8dytqgc).
const test = isNaN;
console.log(`${test(1)}`);
