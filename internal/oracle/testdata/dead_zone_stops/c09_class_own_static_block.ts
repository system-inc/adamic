class Late {
    readonly label = 'late';
    static {
        console.log(new Late().label);
    }
}
console.log(String(new Late() instanceof Late));
