import * as state from './lib/both.ts';
console.log(state.describe());
state.set();
console.log(state.describe() + ' ' + String(state.count));
