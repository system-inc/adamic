function collect(): string {
    const made: Array<() => number> = [];
    for (let index = 0; index < 3; index++) {
        const countdown = (n: number): number => n <= 0 ? index : countdown(n - 1);
        made.push(() => countdown(index));
    }
    let out = "";
    for (const each of made) {
        out += String(each()) + " ";
    }
    return out;
}
console.log(collect());
