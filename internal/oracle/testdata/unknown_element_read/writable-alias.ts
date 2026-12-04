const numbers: number[] = [1, 2];
const writable: (number | string)[] = numbers;
writable[0] = 'written';
const view: readonly unknown[] = numbers;
console.log(`${typeof view[0]} ${String(view[0])}`);
