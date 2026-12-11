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
class Sized extends Base {
    override get weight(): number {
        return 30;
    }
}
function show(source: Source): void {
    console.log(typeof source.weight + ' ' + `${source.weight}` + ' ' + String(source.weight ?? 0));
}
const base: Source = new Base();
const built: Source = new Sized();
const copy: Source = { ...built };
show(base);
show(built);
show(copy);
