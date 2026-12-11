interface Maybe {
    test?: (text: string) => boolean;
}
const u: unknown = /a/;
const m = u as Maybe;
console.log(String(m.test === undefined));
