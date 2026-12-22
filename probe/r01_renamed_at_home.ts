import * as state from './lib/renamed.ts';
import { total, set } from './lib/renamed.ts';
console.log(total === undefined ? 'unset' : 'set');
console.log(state.total === undefined ? 'unset' : 'set');
set();
console.log(String(total) + ' ' + String(state.total));
