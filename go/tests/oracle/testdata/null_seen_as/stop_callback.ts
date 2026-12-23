function say(one: readonly number[] | string | null): string {
    return one === null ? 'null' : 'there';
}
const list: readonly (readonly number[] | null)[] = [null];
console.log(list.map(say).join());
