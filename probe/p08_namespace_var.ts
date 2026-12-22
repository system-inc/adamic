namespace State {
    var count: number;
    export function show(): void {
        console.log('show ' + String(count));
    }
    export function set(): void {
        count = 7;
    }
}
State.show();
State.set();
State.show();
