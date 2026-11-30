// The global isNaN of a value typed any coerces it first, as Number(x) does, which stops by name (#8dytqgc).
const parsed = JSON.parse('"abc"');
console.log(`${isNaN(parsed)}`);
