/// <reference path="./ref.d.ts" />
function decorate(..._args: unknown[]): void {}
const key = 'computed';
@decorate
class Example {
    @decorate
    [key]() {
        return fromReference;
    }
}
export { Example };
