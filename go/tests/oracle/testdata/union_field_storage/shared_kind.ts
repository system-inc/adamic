interface A {
    readonly field: Uint8Array;
}
interface B {
    readonly field: Int32Array;
}
function show(value: A | B): void {
    console.log(String(value.field.length));
}
const a: A = { field: new Uint8Array(1) };
const b: B = { field: new Int32Array(2) };
show(a);
show(b);
