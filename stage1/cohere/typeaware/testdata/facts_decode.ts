import { panic } from 'adamic:process/Panic';
import { programArguments } from 'adamic:process/Arguments';
import { types } from '../facts.ts';
const args = programArguments();
const facts = types(args[0] ?? panic('missing facts'), 'raw-type');
console.log(facts.root().flags.toString());
