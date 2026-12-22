class Held {
    value = 3;
}
namespace State {
    var held: Held;
    export function show(): void {
        console.log('show ' + String(held.value));
    }
    export function set(): void {
        held = new Held();
    }
}
console.log('before');
State.show();
State.set();
