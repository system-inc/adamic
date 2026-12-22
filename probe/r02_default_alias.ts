import count, { set } from './lib/defaulted.ts';
console.log(count === undefined ? 'unset' : 'set');
set();
console.log(String(count));
