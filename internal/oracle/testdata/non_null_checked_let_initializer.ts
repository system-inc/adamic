function show(value: number | undefined): void {
    console.log('before');
    const stored: number = value!;
    console.log(String(stored));
}
show(undefined);
