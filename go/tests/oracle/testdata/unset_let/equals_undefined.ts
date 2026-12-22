interface Named {
    readonly size: number;
}
let cache: Named;
let made = 0;
function read(): Named {
    if(cache === undefined) {
        made += 1;
        cache = { size: 3 };
    }
    return cache;
}
console.log(String(read().size) + ' ' + String(read().size) + ' ' + String(made));
