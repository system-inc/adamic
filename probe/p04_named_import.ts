import { count, set } from './lib/number.ts';
console.log(count === undefined ? 'unset' : 'set');
set();
console.log('show ' + String(count));
