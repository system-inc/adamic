const collect = (...items: (string | number)[]): string =>
    items.map((item) => typeof item + ':' + String(item)).join(',');
const fixed: (a: string, b: number) => string = collect;
console.log(fixed('x', 2));
