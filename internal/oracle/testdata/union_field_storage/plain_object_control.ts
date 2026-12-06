interface A {
    readonly field: { readonly name: string; readonly a: number };
}
interface B {
    readonly field: { readonly name: string; readonly b: number };
}
function show(value: A | B): void {
    console.log(value.field.name);
}
const a: A = { field: { name: 'a', a: 1 } };
const b: B = { field: { name: 'b', b: 2 } };
show(a);
show(b);
