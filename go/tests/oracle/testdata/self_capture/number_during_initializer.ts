// The callback reads total while total is in its dead zone: Node throws a ReferenceError, which compute
// catches, so total is 5. Read without its readiness check, total's storage would give 0 and total 1.
function compute(callback: () => number): number {
    try {
        return callback();
    }
    catch {
        console.log('caught');
        return 5;
    }
}

function early(): string {
    const total: number = compute(() => total + 1);
    return String(total);
}
console.log(early());
