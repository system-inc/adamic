# Mutants for sha256.a (#jwm9r60)

Each is one change to `sha256.a`, and `TestSha256AgreesWithNode` goes red on Node's run of `corpus.a` before any backend is asked, since Node's lines are held to crypto/sha256's. Each was run on Node over a `.ts` copy of `sha256.a` and `corpus.a`, every line compared with `createHash('sha256')` over the same inputs; the red and green lines below are what that run printed, by the length each line starts with. The unmutated copy matched all 17 lines.

## M1: a round constant wrong

Round constant 17 off by one, in the third row of `roundConstants`:

```
0xe49b69c1, 0xefbe4786, ...   becomes   0xe49b69c1, 0xefbe4787, ...
```

Expected: every line red, the empty input's too, since every input runs all 64 rounds of at least one block.

Observed: 0, 1, 3, 55, 56, 57, 63, 64, 65, 119, 120, 127, 128, 129, 1000, 3000000 and the 448-bit message (56) red; none green.

## M2: the second padding block dropped

The tail always padded into one block, so a tail of 56 to 63 bytes has its 0x80 and its last bytes overwritten by the length:

```
const tailLength = remaining < 56 ? 64 : 128;   becomes   const tailLength = 64;
```

Expected: red exactly where the tail (the length modulo 64) is 56 to 63: 56, 57, 63, 120 (tail 56), 127 (tail 63) and the 448-bit message (56 bytes). Green: 0, 1, 3, 55, 64, 65, 128, 129, 1000 (tail 40), 3000000 (tail 0), and 119, whose tail is 55, the longest one block holds, so it pads in one block either way.

Observed: exactly those red, exactly those green.

## M3: the length's low word in bytes, not bits

```
const lowBits = (length * 8) >>> 0;   becomes   const lowBits = length >>> 0;
```

Expected: every line red but the empty input's, whose length is 0 in bytes and in bits alike.

Observed: every line red but 0, which is green.

## The high word, held by reading

Dropping `writeWord(tail, tailLength - 8, highBits);` changes nothing below 2^29 bytes: the bit count's high word is `Math.floor(length / 536870912)`, which is 0 for every input under 512 MB, and the tail is zeros there already. Run, it left all 17 lines green. No corpus line can catch it without hashing 512 MB, so it is held by reading: the high word is the bit count divided by 2^32, which is the byte count divided by 2^29, written big-endian before the low word as FIPS 180-4, 5.1.1 lays out the 64-bit length. Once, by hand on Node and never in the oracle: the unmutated code agreed with createHash at 536870911, 536870912 and 536870977 bytes, and with the high word dropped it still agreed at 536870911 and differed at 536870912, the first length whose bit count needs it.
