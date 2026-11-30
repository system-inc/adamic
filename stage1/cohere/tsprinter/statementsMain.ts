import { panic } from 'adamic:process/Panic';
import { programArguments } from 'adamic:process/Arguments';
import { readTextFile } from 'adamic:file-system/File';
import { formatFile } from './files.ts';
import { escaped, unescaped } from './transport.ts';
const args = programArguments();
const batch = args[0] === '--cases';
const input = readTextFile(
    args[batch ? 1 : 0] ?? panic('usage: statementsMain.ts <statement-file> | --cases <batch> [width]'),
);
if(input.kind === 'Failure') panic(input.message);
const settings = { printWidth: args[2] === undefined ? 120 : Number(args[2]), tabWidth: 4, useTabs: false };
if(batch) {
    for(const line of input.text.split('\n')) {
        if(line === '') continue;
        const result = formatFile(unescaped(line.slice(1)), settings);
        console.log(result.kind === 'Ok' ? `ok\t${escaped(result.text)}` : `notyet\t${result.reason}`);
    }
}
else {
    const result = formatFile(input.text, settings);
    if(result.kind === 'NotYet') panic(`printer slice not yet: ${result.reason}`);
    if(result.text !== '') console.log(result.text.slice(0, -1));
}
