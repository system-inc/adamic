function sum(limit: number): number {
    const step = (n: number, total: number): number => (n === 0 ? total : step(n - 1, total + n));
    return step(limit, 0);
}

let all = 0;
for(let index = 0; index < 50; index++) {
    all += sum(index);
}
console.log(String(all));
