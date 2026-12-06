function show(t: string | (number | string)[]): void {
    if(typeof t !== 'string') {
        t.push('c');
        for(const x of t) {
            console.log(String(x));
        }
    }
}
show([0, 1]);
