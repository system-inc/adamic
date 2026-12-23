async function say(one: Promise<readonly number[] | string | null>): Promise<string> {
    return (await one) === null ? 'null' : 'there';
}
async function make(): Promise<readonly number[] | null> {
    await Promise.resolve();
    return null;
}
console.log(await say(make()));
export {};
