interface Source {
    readonly label: string;
    readonly weight: number;
}
class Sized {
    readonly label = 't';
    get weight(): number {
        return 20;
    }
}
class Counter {
    readonly limit = 3;
    get total(): number {
        let sum = 0;
        for(let index = 0; index < this.limit; index++) {
            sum += index;
        }
        return sum;
    }
}
const built: Source = new Sized();
const copy: Source = { ...built };
console.log(`${typeof copy.weight} ${String(new Counter().total)}`);
