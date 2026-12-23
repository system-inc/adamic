async function make(): Promise<{ readonly v: number }> {
    return { v: 1 };
}
async function read(from: Promise<{ readonly v: string | number }>): Promise<void> {
    console.log(String((await from).v));
}
await read(make());
