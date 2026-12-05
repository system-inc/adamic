interface Type {
    flags: number;
}
interface TypeParameter {
    flags: number | string;
    isThisType?: boolean;
}

function print(type: Type): void {
    console.log(String((type as TypeParameter).isThisType ?? false));
}

const plain: Type = { flags: 1 };
print(plain);
