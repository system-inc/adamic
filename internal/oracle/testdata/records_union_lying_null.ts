interface Options {
    outFile?: string;
    [name: string]: string | number | null | undefined;
}
const name = 'outFile';
const options: Options = { [name]: null };
console.log(String(options.outFile));
