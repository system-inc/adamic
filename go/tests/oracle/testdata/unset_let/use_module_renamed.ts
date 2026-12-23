// The module never reads held itself, so only its import here says it may be read unset.
import { kept, assign } from './lib/barrel.ts';
console.log('before');
console.log(String(kept.value));
assign();
