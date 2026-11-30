type A = number | string;
const nums: number[] = [1, 2];
const strs: string[] = ["a", "b"];
const show = (...rest: A[]): void => { for (const value of rest) console.log(typeof value + ":" + String(value)); };
show(...strs);
const lead = (first: A, ...rest: number[]): void => { console.log(typeof first + ":" + String(first) + ":" + String(rest.length)); };
const pick = nums.length > 1 ? lead : show;
pick(7, ...nums);
