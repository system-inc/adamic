// Spec: Every relative import carries its file's extension
// Expect: refused carry its file's extension
//
// tsc's bundler resolution finds ./legacy.ts from "./legacy", so only Adamic refuses it (#8pmeaj0): one path,
// one file, and the purity boundary visible at the top of the file.
import { legacy } from "./legacy";
console.log(legacy);
