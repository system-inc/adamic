class Source {
    readonly label = 't';
    get weight(): number {
        return 20;
    }
}
function heavier(source: Source | readonly [number, number]): { readonly weight: number } {
    return { ...source, weight: 3 };
}
const built = new Source();
console.log(typeof built.weight + ' ' + String(heavier(built).weight));
console.log(String(heavier([1, 2]).weight));
console.log('end');
