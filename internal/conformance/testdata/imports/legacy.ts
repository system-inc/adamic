// Spec: A `.ts` file imports anything Adamic compiles.
// Expect: lowers
//
// A `.ts` module beside the `.a` cases (#8pmeaj0): it imports `node:` and a `.a`, both admitted in `.ts`.
import { argv } from "node:process";
import { shared } from "./shared.a";
export const legacy: string = "legacy " + shared;
console.log(argv.length > 0 ? legacy : "none");
