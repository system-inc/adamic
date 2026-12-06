const a: unknown[] = ['a'];
const b: unknown[] = ['b', a];
a.push(b);
console.log('after');
