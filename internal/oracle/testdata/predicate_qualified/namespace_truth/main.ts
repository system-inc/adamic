type Value = number | string;
namespace Debug {
    export function assertNode(value: Value, test: (value: Value) => value is number): asserts value is number;
    export function assertNode(value: Value, test: (value: Value) => boolean): void;
    export function assertNode(value: Value, test: (value: Value) => boolean): void {
        console.log('called');
        if(!test(value)) throw new Error('bad input');
    }
}
function use(value: Value): void {
    Debug.assertNode(value, (x): x is number => typeof x === 'number');
    console.log('after');
}
use(7);
