interface Type {
    readonly flags: number;
}
interface TypeParameter {
    readonly flags: number | string;
    label: string;
    isThisType?: boolean;
}

function print(type: Type): void {
    console.log(String((type as TypeParameter).isThisType ?? false));
}

const plain: Type = { flags: 1 };
print(plain);
