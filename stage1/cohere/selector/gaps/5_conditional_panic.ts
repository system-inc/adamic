import { panic } from 'adamic:process/Panic';
function read(text: string): string {
    return text === 'a' ? 'a' : panic('unknown');
}
console.log(read('a'));
