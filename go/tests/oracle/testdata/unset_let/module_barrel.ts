import { total } from './lib/barrel.ts';
import * as barrel from './lib/barrel.ts';
function show(): void {
    console.log(total === undefined ? 'no total' : 'total ' + String(total));
    console.log(barrel.held === undefined ? 'no held' : 'held ' + String(barrel.held.value));
}
show();
barrel.assign();
show();
