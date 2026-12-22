import * as state from './lib/object.ts';
console.log('before');
try {
    console.log(String(state.held.value));
}
catch(error) {
    console.log(error instanceof TypeError ? 'TypeError' : 'other');
}
state.set();
console.log(String(state.held.value));
