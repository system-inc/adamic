let v: string | (number | string)[] = 'x';
v = [0, 1];
const t: string | (number | string)[] = v;
if(typeof t !== 'string') {
    t.push('c');
    for(const x of t) {
        console.log(String(x));
    }
}
