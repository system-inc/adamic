function none<T extends object>(take: (part: Partial<T>) => void): void {
    take({});
}
none<readonly string[]>((part: readonly (string | undefined)[]) => {
    console.log(String(part.slice(0, 1).length));
});
