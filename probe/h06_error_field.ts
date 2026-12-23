type Seen = { readonly message: string | number };
const seens: Seen[] = [];
seens.push(new Error('boom'));
const bare: { readonly message: number } = { message: 1 };
console.log(seens.map((one) => String(one.message)).join() + String(bare.message));
