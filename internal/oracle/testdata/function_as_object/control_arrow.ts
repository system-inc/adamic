// A function seen as a function type stays a function: it lowers and agrees with Node.
type Run = () => void;
const fn: Run = function named(): void {
    console.log("called");
};
fn();
