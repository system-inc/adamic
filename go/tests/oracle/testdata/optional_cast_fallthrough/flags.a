interface Type {
    flags: number;
}
interface TypeParameter extends Type {
    constraint?: Type;
    isThisType?: boolean;
}

function print(type: Type): void {
    if(type.flags & 1) {
        console.log(String((type as TypeParameter).isThisType ?? false));
    }
}

const parameter: TypeParameter = { flags: 1, isThisType: true };
const plain: Type = { flags: 1 };
print(parameter);
print(plain);
