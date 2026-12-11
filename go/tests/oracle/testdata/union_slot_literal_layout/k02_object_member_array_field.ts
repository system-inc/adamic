const v: { items: (number | string)[] } | string = { items: [0, 1] };
if(typeof v !== 'string') {
    const t = v.items;
    if(typeof t !== 'string') {
        t.push('c');
        for(const x of t) {
            console.log(String(x));
        }
    }
}
