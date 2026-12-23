type Id = string & { readonly __id: 'id' };
function none<T>(): { readonly v: Partial<T> } {
    return { v: {} };
}
const got: { readonly v: Partial<Id> } = none<Id>();
console.log(String(got.v.length ?? 7));
