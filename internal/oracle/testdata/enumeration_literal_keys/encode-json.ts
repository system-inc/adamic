import "./support/iterator.ts";
import { encodeJson } from "adamic:encoding/Json";
interface Row { one: number }
console.log(encodeJson<Row>({ one: 1 }));
