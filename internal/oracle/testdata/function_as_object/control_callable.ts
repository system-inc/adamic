// A function seen as an interface with a call signature is a function view, left as it was.
interface Callable {
    (): void;
}
function call(c: Callable): void {
    c();
}
call(function named(): void {
    console.log('called');
});
