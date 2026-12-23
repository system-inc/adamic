function show(): void {
    console.log(cache ? 'set' : 'unset');
}
try {
    show();
}
catch(error) {
    console.log(error instanceof Error ? error.message : 'other');
}
let cache: number;
show();
cache = 7;
show();
