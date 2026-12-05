// A text postcss 8.5.16 refused: the syntax error's message.
export class Refused {
    readonly kind = 'Refused';
    readonly message: string;
    constructor(message: string) {
        this.message = message;
    }
}
