function run(): void {
    const value: number = undefined!;
    try {
        console.log('before');
        console.log(`${value}`);
    }
    catch {
        console.log('caught');
    }
    finally {
        console.log('finally');
    }
}
run();
