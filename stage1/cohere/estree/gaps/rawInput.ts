import { fileStatus, readTextFile } from 'adamic:file-system/File';
import { panic } from 'adamic:process/Panic';
import { programArguments } from 'adamic:process/Arguments';
import { utf8Length } from 'adamic:text/Utf8';
const path = programArguments()[0] ?? panic('missing file');
const contents = readTextFile(path);
const status = fileStatus(path);
if(contents.kind === 'Failure' || status.kind === 'Failure') {
    panic('input failed');
}
console.log(`${status.size}:${utf8Length(contents.text)}:${contents.text}`);
