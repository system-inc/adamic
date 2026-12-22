async function run(): Promise<void> {
    let count: number;
    const show = (): void => {
        console.log('show ' + String(count));
    };
    await Promise.resolve();
    count = 7;
    show();
}
await run();
