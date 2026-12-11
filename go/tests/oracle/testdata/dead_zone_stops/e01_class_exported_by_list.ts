import { callBack } from './e01_class_exported_by_list/back.ts';
function make(): string {
    return new Late().label;
}
try {
    console.log(callBack());
}
catch(error) {
    if(error instanceof Error) console.log(`${error.name}|${error.message}`);
}
class Late {
    label = 'late';
}
console.log(callBack());
export { make as other };
