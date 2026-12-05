const o: { type: 'string' | (number | undefined)[] } = { type: [0, 1] };
const t = o.type;
if(typeof t !== 'string') {
    t.push(undefined);
    for(const x of t) {
        console.log(String(x));
    }
}
