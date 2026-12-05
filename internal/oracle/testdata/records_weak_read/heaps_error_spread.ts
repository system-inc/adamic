const error = new Error('detail');
const copy = { ...error };
console.log(String(Object.keys(copy).length));
