function say(one: (() => string) | null): string {
    return one === null ? 'null' : one();
}
function back(one: (() => string) | string | null): (() => string) | null {
    return typeof one === 'string' ? null : one;
}
console.log(say(back(null)) + say(back(() => 'called')));
