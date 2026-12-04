// A Map's value asserted present, then pushed through ?.
const m = new Map<string, number[]>([['k', [1]]]);
const got = m.get('k')!;
console.log(String(got?.push(2)));
