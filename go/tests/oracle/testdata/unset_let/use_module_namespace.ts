import * as state from './lib/state.ts';
console.log('before');
console.log(String(state.count));
state.assign();
