const v: (number | string)[][] | string = [[0, 1]];
if(typeof v !== 'string') {
    const t = v[0];
    if(t !== undefined) {
        t.push('c');
        for(const x of t) {
            console.log(String(x));
        }
    }
}
