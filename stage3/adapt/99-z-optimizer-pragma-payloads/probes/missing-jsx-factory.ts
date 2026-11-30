interface FragmentPragma {
    name: "jsxfrag";
    arguments: { factory?: string };
}

function parseFactory(factory: string): string {
    return "parsed: " + factory;
}

// getJsxFragmentFactoryEntity returns from the pragma-present branch even
// when recovery left the factory key absent.
function getFragmentFactory(pragma: FragmentPragma | undefined, configured: string): string | undefined {
    if (pragma !== undefined) {
        return pragma.arguments.factory === undefined ? undefined : parseFactory(pragma.arguments.factory);
    }
    return parseFactory(configured);
}

const recovered: FragmentPragma = { name: "jsxfrag", arguments: {} };
console.log(String(getFragmentFactory(recovered, "fallback")));
const explicit: FragmentPragma = { name: "jsxfrag", arguments: { factory: "Fragment" } };
console.log(String(getFragmentFactory(explicit, "fallback")));
console.log(String(getFragmentFactory(undefined, "fallback")));
