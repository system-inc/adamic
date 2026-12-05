const collect = (...items: (string | number)[]): string =>
    items.map((item) => typeof item + ':' + String(item)).join(',');
const viewed: (...values: number[]) => string = collect;
console.log(viewed(1, 2));
