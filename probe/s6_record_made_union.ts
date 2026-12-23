function some<T extends object>(give: boolean): Partial<T> | undefined {
    const made = {};
    return give ? made : undefined;
}
const got: Partial<Record<string, number>> | undefined = some<Record<string, number>>(true);
const key = ['a', 'b'].join('');
console.log(String(got?.[key] ?? 7));
