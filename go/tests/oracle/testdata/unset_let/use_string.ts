let text: string;
function read(): string {
    return 'show ' + text;
}
console.log('before');
console.log(read());
text = 'set';
