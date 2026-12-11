interface Contents {
    private: boolean;
}
interface PackageJson extends Contents {
    name?: string;
    version?: string;
}

function print(contents: Contents): void {
    const x = contents as PackageJson;
    console.log(String(typeof x.version === 'string'));
}

const manifest: PackageJson = { private: true, name: 'example', version: '1.0.0' };
const plain: Contents = { private: false };
print(manifest);
print(plain);
