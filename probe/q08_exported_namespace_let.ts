namespace State {
    export let count: number;
    export function set(): void {
        count = 7;
    }
}
console.log('before');
console.log('show ' + String(State.count));
State.set();
