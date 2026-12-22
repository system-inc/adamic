import * as own from './module_itself.ts';
export let count: number;
function show(): void {
    console.log(own.count === undefined ? 'unset' : 'set ' + String(own.count));
}
show();
count = 7;
show();
