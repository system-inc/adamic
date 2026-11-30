import { panic } from 'adamic:process/Panic';
import { programArguments } from 'adamic:process/Arguments';
import { tsgoProgram, tsgoRelease, tsgoInspect } from 'adamic:bridge/Tsgo';
const args = programArguments();
const program = tsgoProgram(args[0] ?? panic('config'), [args[1] ?? panic('file')]);
tsgoRelease(program);
console.log(tsgoInspect(program, args[1] ?? panic('file'), 0, 2, 'PrefixUnaryExpression', 'type'));
