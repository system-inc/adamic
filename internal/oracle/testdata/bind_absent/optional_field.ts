interface Weighs {
    readonly label: string;
    readonly weigh: (grams: number) => number;
}
class Scale {
    readonly label = 't';
    weigh(grams: number): number {
        return grams;
    }
}
const built: Weighs = new Scale();
const value: Weighs = { ...built };
const bound = value.weigh?.bind(value);
console.log(String(bound === undefined));
