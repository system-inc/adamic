let step: () => number;
const run = (): number => step.call(undefined);
console.log('before');
try {
    console.log(String(run()));
}
catch(error) {
    console.log(error instanceof TypeError ? 'TypeError' : 'other');
}
step = () => 7;
console.log(String(run()));
