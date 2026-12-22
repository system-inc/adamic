let count: number;
const show = (): void => {
    console.log(count === undefined ? 'unset' : 'set ' + String(count));
};
show();
[count] = [7];
show();
({ count } = { count: 8 });
show();
