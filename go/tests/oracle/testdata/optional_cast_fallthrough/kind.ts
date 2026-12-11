interface Literal {
    kind: number;
}
interface TemplateLike extends Literal {
    rawText?: string;
}

function print(node: Literal, fallback: string): void {
    switch(node.kind) {
        case 1:
            console.log(String((node as TemplateLike).rawText ?? fallback));
    }
}

class LiteralValue implements Literal {
    kind: number;
    rawText?: string;

    constructor(kind: number, rawText?: string) {
        this.kind = kind;
        if(rawText !== undefined) {
            this.rawText = rawText;
        }
    }
}

const template: Literal = new LiteralValue(1, 'raw');
const plain: Literal = new LiteralValue(1);
print(template, 'fallback');
print(plain, 'fallback');
