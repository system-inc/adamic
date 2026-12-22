import * as state from './lib/object.ts';
console.log(state.held === undefined ? 'unset' : 'set');
state.set();
console.log(state.held === undefined ? 'unset' : 'set');
