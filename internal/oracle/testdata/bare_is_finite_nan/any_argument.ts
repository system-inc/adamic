// The one non-number the checker lets reach the global isNaN is a value typed any, refused where it's read (#8dytqgc).
const parsed = JSON.parse('"abc"');
console.log(`${isNaN(parsed)}`);
