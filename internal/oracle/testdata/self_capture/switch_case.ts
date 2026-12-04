// A switch's lexical binding already has storage and a readiness cell from switchBindings, so a const in a case
// that captures itself keeps that one cell and is never declared a second time.
function depth(kind: number, start: number): number {
    switch(kind) {
        case 1:
            const down = (n: number): number => (n <= 0 ? 0 : down(n - 1) + 1);
            return down(start);
        default:
            return -1;
    }
}
console.log(`${String(depth(1, 4))} ${String(depth(2, 4))}`);
