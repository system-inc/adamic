let text: string | null;
function read(): string {
    return text === null ? 'null' : text;
}
text = null;
console.log(read());
text = 'x';
console.log(read());
