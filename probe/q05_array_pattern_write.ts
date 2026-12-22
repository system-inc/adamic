let count: number;
const show = (): void => {
    console.log(count === undefined ? 'unset' : 'set ' + String(count));
};
const pair: [number] = [7];
const named = { count: 8 };
show();
[count] = pair;
show();
({ count } = named);
show();
