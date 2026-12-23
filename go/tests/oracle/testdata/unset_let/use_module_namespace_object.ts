import * as state from './lib/state.ts';
console.log('before');
console.log(String(state.held.value));
state.assign();
