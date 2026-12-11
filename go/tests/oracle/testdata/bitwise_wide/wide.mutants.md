# Mutants for bitwise.c's int64 road (#jwm9r60)

Each is one change to `to_uint32` in `go/compiler/native_runtime/c/bitwise.c`, and `TestBitwiseWideValuesAgreeWithNode` goes red on each, natively (J-av4k3sc). `TestNativeAgreesWithNode_bitwise_sweep` goes red on each too, so the wide pin is a second holder of this road, not its only one: it adds the low bits of values between 2^53 and 2^64, which the sweep's powers of two don't have, and holds them in the release build.

## W1: the range test dropped

```
if (value > -9223372036854775808.0 && value < 9223372036854775808.0) {   becomes   if (true) {
```

A value past 2^63 reaches the int64 conversion, which C leaves undefined: x86 gives `INT64_MIN`, whose low bits are zero, and UBSan reports a float cast overflow. Red on 1e19, -1e19, 1e20, -1e20 and 123456789012345680000, whose ToUint32 isn't zero.

## W2: the range widened to 2^64

```
value < 9223372036854775808.0   becomes   value < 18446744073709551616.0
```

Red on 1e19, which lies between 2^63 and 2^64.

## W3: an int32 conversion in place of the int64 one

```
return (uint32_t)(uint64_t)(int64_t)value;   becomes   return (uint32_t)(int32_t)value;
```

Red on 4294967301 and -4294967301, past int32's range and inside int64's, and on 2147483648.75.
