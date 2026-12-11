function make(): string | (number | string)[] {
    return [0, 1];
}
const t = make();
if(typeof t !== 'string') {
    t.push('c');
    for(const x of t) {
        console.log(String(x));
    }
}
