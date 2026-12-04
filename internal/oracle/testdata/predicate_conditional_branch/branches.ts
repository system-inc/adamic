/*
 * tsc's nodeCanBeDecorated and isValidESSymbolDeclaration (utilities.ts, #tpym95j): a checked predicate's
 * answer is a conditional's branch, and the conditional is an && or || operand. The checker narrows nothing
 * by a conditional's value, so the call is read wherever the conditional stands. false_read reads the false
 * answer inside the branch, where its check holds. isS and isE are unproven but honest, and the program
 * agrees with Node.
 */
interface Expression {
    readonly kind: 'E';
    readonly e: number;
}
interface Statement {
    readonly kind: 'S';
    readonly s: string;
}
type Node = Expression | Statement;
const kinds: string[] = ['S'];
// Unproven: the prover can't read a list, so each call is checked.
function isS(n: Node): n is Statement {
    return kinds.includes(n.kind);
}
function isE(n: Node): n is Expression {
    return !kinds.includes(n.kind);
}
function decorated(n: Node, ready: boolean, legacy: boolean): boolean {
    return ready && (legacy ? isS(n) : isE(n) && n.e > 0);
}
function symbol(n: Node, m: Node): boolean {
    return (isS(n) ? n.s.length > 0 && isE(m) : false) || m.kind === 'S';
}
function condition(n: Node, flag: boolean): string {
    if(flag ? isS(n) : false) {
        return n.kind;
    }
    return 'none';
}
function falseRead(n: Node, flag: boolean): number {
    if(flag ? isS(n) || n.e > 0 : false) {
        return 1;
    }
    return 0;
}
const nodes: Node[] = [
    { kind: 'E', e: 1 },
    { kind: 'E', e: -1 },
    { kind: 'S', s: 'x' },
    { kind: 'S', s: '' },
];
for(const n of nodes) {
    for(const m of nodes) {
        console.log(`${String(decorated(n, true, false))} ${String(decorated(n, true, true))} ${String(symbol(n, m))}`);
    }
    console.log(
        `${condition(n, true)} ${condition(n, false)} ${String(falseRead(n, true))} ${String(falseRead(n, false))}`,
    );
}
