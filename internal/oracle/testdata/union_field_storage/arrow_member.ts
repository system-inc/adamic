interface A {
    type: string;
}
interface B {
    type: () => string;
}
function show(o: A | B): void {
    const t = o.type;
    console.log(typeof t === 'string' ? `string ${t}` : `function ${t()}`);
}
const plain: A = { type: 'plain' };
const arrow: B = { type: (): string => 'arrow' };
show(plain);
show(arrow);
