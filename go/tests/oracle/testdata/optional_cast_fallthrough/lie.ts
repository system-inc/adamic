interface Type {
    flags: number;
}
interface TypeParameter extends Type {
    constraint?: Type;
    isThisType?: boolean;
}
interface WrongTypeParameter extends Type {
    isThisType: string;
}

function print(type: Type): void {
    if(type.flags & 1) {
        console.log(String((type as TypeParameter).isThisType ?? false));
    }
}

const malformed: WrongTypeParameter = { flags: 1, isThisType: 'wrong' };
print(malformed);
