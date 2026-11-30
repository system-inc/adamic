// Spec: A `.ts` file imports anything Adamic compiles.
// Expect: lowers
//
// A `.ts` module beside the `.a` cases (#8pmeaj0): it imports `node:` and a `.a`, both admitted in `.ts`.
import { join } from "node:path";
import { shared } from "./shared.a";
export const legacy: string = "legacy " + shared;
console.log(join("modules", legacy));
