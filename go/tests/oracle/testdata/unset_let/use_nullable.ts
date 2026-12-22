let text: string | null;
function read(): string | null {
    return text;
}
console.log('before');
console.log(read() === null ? 'null' : 'not null');
text = null;
