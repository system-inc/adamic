type Wide = { readonly v: string | number };
function all(wides: readonly Wide[]): string {
    const mark = '!';
    function show({ v }: Wide): string {
        return String(v) + mark;
    }
    return wides.map(show).join();
}
console.log(all([{ v: 4660 }, { v: 'a' }]));
