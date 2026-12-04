interface Host {
    exists: (path: string) => boolean;
    create: (path: string) => string;
}

function makeHost(known: string[]): Host {
    const host: Host = {
        exists(path: string): boolean {
            return known.includes(path);
        },
        create(path: string): string {
            return host.exists(path) ? `kept ${path}` : `made ${path}`;
        },
    };
    return host;
}

const host = makeHost(['a']);
console.log(host.create('a'));
console.log(host.create('b'));
