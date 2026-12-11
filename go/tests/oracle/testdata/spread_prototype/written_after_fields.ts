interface Source {
    readonly label: string;
    readonly count: number;
    readonly weight: number;
}
class Sized {
    readonly label = 't';
    readonly count = 3;
    get weight(): number {
        return 20;
    }
}
function describe(source: Source): string {
    return source.label + ' ' + String(source.count) + ' ' + String(source.weight);
}
const honest: Source = { weight: 2, label: 'h', count: 1 };
const built: Source = new Sized();
const value: Source = { ...built, weight: built.weight + 1 };
console.log(value.label + ' ' + String(value.count));
console.log(describe(value));
console.log(describe(built));
console.log(describe(honest));
