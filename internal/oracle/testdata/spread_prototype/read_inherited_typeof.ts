interface Source {
    readonly label: string;
    readonly weight: number;
}
class Base {
    readonly label = 't';
    get weight(): number {
        return 20;
    }
}
class Sized extends Base {}
const built: Source = new Sized();
const copy: Source = { ...built };
console.log(typeof copy.weight + ' ' + String(copy.weight === undefined));
