import { total, set } from './lib/barrel.ts';
console.log(total === undefined ? 'unset' : 'set');
set();
console.log('show ' + String(total));
