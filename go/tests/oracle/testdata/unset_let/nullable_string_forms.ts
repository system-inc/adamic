let text: string | null;
function shown(): string {
    return text ?? 'none';
}
function either(): string {
    return text || 'empty';
}
function kind(): string {
    return text === undefined ? 'undefined' : text === null ? 'null' : 'text';
}
function put(to: string | null): string | null {
    return (text = to);
}
console.log(shown() + either() + kind());
console.log(put(null) === null ? 'null' : 'text');
console.log(shown() + either() + kind());
console.log(put('abc') ?? 'null');
console.log(shown() + either() + kind());
