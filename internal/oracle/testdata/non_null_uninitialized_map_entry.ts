const value: number = undefined!;
const map = new Map<string, number>([['value', value]]);
console.log(`${map.get('value')}`);
