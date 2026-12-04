function run(): void {
    const value: number = undefined!;
    const read = (): number => value;
    console.log('before');
    console.log(`${read()}`);
}
run();
