import * as state from './lib/state.ts';
function show(): void {
    console.log(state.describe());
    console.log(state.count === undefined ? 'no count' : 'count ' + String(state.count));
    console.log(state.held ? 'held ' + String(state.held.value) : 'no held');
    console.log(String(state.held?.value ?? 0));
}
show();
state.assign();
show();
