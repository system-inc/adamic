let count: number;
class Reader {
    first = count === undefined;
    read(): string {
        return count === undefined ? 'unset' : 'set ' + String(count);
    }
}
const early = new Reader();
console.log(String(early.first) + ' ' + early.read());
count = 7;
const late = new Reader();
console.log(String(late.first) + ' ' + late.read());
