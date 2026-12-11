class Early {
    label = new Late().label;
}
class Late {
    label = 'late';
}
console.log(new Early().label);
