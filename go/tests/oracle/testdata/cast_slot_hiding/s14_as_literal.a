interface Node {
    readonly kind: number;
}
interface Positioned {
    readonly kind: number;
    readonly name?: string;
}
const wide = { kind: 1, name: 5 };
function f(p: Positioned): string {
    return String(p.name ?? 'none');
}
console.log(f({ kind: 3, name: 6 } as Node));
