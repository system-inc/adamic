function say(make: () => readonly number[] | string | null): string {
    return make() === null ? 'null' : 'there';
}
const make = (): readonly number[] | null => null;
console.log(say(make));
