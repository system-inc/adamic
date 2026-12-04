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
console.log('before');
try {
    try {
        const bound = value.weigh.bind(value);
        console.log(String(bound(2)));
    }
    finally {
        console.log('finally');
    }
}
catch(error) {
    if(error instanceof Error) {
        console.log(`${error.name}: ${error.message}`);
    }
}
console.log('after');
