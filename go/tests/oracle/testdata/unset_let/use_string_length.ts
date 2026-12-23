let text: string;
function read(): number {
    return text.length;
}
console.log('before');
console.log(String(read()));
text = 'set';
