async function read<T extends Promise<string | number>>(from: T): Promise<string> {
    const got = await from;
    return String(got);
}
async function make(): Promise<number> {
    return 4660;
}
console.log(await read<Promise<number>>(make()));
