import { panic } from 'adamic:process/Panic';
const kind = 'text';
console.log(kind === 'text' ? 'T' : kind === 'line' ? 'L' : panic('unknown'));
