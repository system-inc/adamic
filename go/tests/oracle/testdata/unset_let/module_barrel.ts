import { total, assign, nested } from './lib/barrel.ts';
function show(): void {
    console.log(total === undefined ? 'no total' : 'total ' + String(total));
    console.log(nested.held === undefined ? 'no held' : 'held ' + String(nested.held.value));
}
show();
assign();
show();
