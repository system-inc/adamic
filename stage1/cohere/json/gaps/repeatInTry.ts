import { programArguments } from 'adamic:process/Arguments';
const count = programArguments().length;
try {
	console.log('x'.repeat(count));
} catch (error) {
	console.log(error instanceof Error ? error.message : '?');
}
