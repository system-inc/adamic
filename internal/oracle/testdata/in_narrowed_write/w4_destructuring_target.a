interface Plain {
    readonly name: string;
}
const real = { name: 'n', extra: 5 };
const view: Plain = real;
if('extra' in view) {
    ({ extra: view.extra } = { extra: 'x' });
}
console.log(String(real.extra + 1));
