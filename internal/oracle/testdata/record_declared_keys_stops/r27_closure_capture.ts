interface Options {
    outFile?: string;
    [name: string]: string | number | undefined;
}
type Dict = Record<string, string | number | undefined>;
function key(): string {
    return 'outFile';
}
const name: string = key();
const options: Options = {};
const d: Dict = options;
const later = function(): void {
    d.outFile = 3;
};
later();
console.log(typeof options.outFile);
