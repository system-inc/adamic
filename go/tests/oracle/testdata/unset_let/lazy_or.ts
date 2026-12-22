interface Named {
    readonly size: number;
}
let cache: Named;
let made = 0;
function create(): Named {
    made += 1;
    return { size: 3 };
}
function read(): Named {
    return cache || (cache = create());
}
console.log(String(read().size) + ' ' + String(read().size) + ' ' + String(made));
