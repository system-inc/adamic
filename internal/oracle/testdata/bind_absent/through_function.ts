interface Weighs {
    readonly label: string;
    weigh: (grams: number) => number;
}
class Scale {
    readonly label = 't';
    weigh(grams: number): number {
        return grams;
    }
}
const built: Weighs = new Scale();
const value: Weighs = { ...built };
function bindOf(held: Weighs): (grams: number) => number {
    const bound = held.weigh.bind(held);
    console.log('bound');
    return bound;
}
console.log('before');
try {
    console.log(String(bindOf(value)(2)));
}
catch(error) {
    if(error instanceof Error) {
        console.log(`${error.name}: ${error.message}`);
    }
}
console.log('after');
console.log(String(bindOf(built)(3)));
