import { programArguments } from 'adamic:process/Arguments';
const count = programArguments().length + 1;
try {
    console.log('a'.repeat(count));
}
catch(error) {
    if(error instanceof Error) {
        console.log(error.message);
    }
}
