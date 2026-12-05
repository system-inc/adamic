function callNow(callback: () => number): () => number {
    try {
        console.log(String(callback()));
    }
    catch {
        console.log('caught');
    }
    return () => 2;
}

function early(): string {
    const counter: () => number = callNow(() => counter());
    return String(counter());
}
console.log(early());
