let text: string;
function width(): number {
    return text?.length ?? -1;
}
function shown(): string {
    return text ?? 'none';
}
function either(): string {
    return text || 'empty';
}
function same(): boolean {
    return text === undefined;
}
console.log(String(width()) + shown() + either() + String(same()));
text = 'abc';
console.log(String(width()) + shown() + either() + String(same()));
