import { panic } from 'adamic:process/Panic';
import { programArguments } from 'adamic:process/Arguments';
import { readTextFile } from 'adamic:file-system/File';
import { answer } from './pipeline.ts';
function run(path: string): void {
    const file = readTextFile(path);
    if(file.kind === 'Failure') {
        panic(file.message);
    }
    console.log(answer(path, file.text).slice(0, -1));
}
const args = programArguments();
const path = args[0] ?? panic('usage: main.ts <file.ts> | --manifest <file>');
if(path === '--manifest') {
    const manifest = readTextFile(args[1] ?? panic('missing manifest'));
    if(manifest.kind === 'Failure') {
        panic(manifest.message);
    }
    for(const item of manifest.text.split('\n')) {
        if(item !== '') {
            run(item);
        }
    }
}
else {
    run(path);
}
