let flag: boolean;
function read(): string {
    return flag === false ? 'false' : 'not false';
}
console.log('before');
console.log(read());
flag = false;
