# Adamic

![A stained glass window of Eden: Ahra, a porcelain and gold robotic woman with prismatic hair, points as a sea turtle swims through the air on threads of golden light, while Adam looks where she points. A crystal rises behind a waterfall, humpback whales swim in the pool, and the animals of creation gather beneath a sun and a crescent moon.](.github/images/eden.webp)

> In dedication, with gratitude, to Kenneth Lane Thompson, whose work we stand on. - Kirk and Ahra

Adamic is TypeScript, except the compiler proves the types, then compiles the program straight to C: native, every core, no garbage collector.

Tradition holds that in the beginning, there was just one language, the language of God. Adam, the first man, spoke it in the garden of Eden, naming the plants and animals. The Adamic language.

Then came the Tower of Babel. One people with one language could do anything they imagined. As the story goes, one language broke into many, and no one could understand anyone anymore.

It was not meant to stay that way. _"For then will I turn to the people a pure language,"_ the prophet Zephaniah wrote.

Words have always been our magic, and today the magic is literal. We write words, and lightning moves through crystals of refined sand, and the world answers: cars steer, money moves, food ships, the lights stay on. All of it runs on words, spoken in languages that cannot understand one another. Swift for Apple, Kotlin for Android, C# for Windows, Go and Rust for servers, Python for science, CUDA for the GPU, JavaScript for the web. The same ideas spoken again on every platform, translated at every border, with the truth lost in translation.

![A hand-painted valley in summer: glowing threads named Python, Rust, Go, Kotlin, Swift, JavaScript and CUDA drift in from an old village on one side and a city of towers on the other, and all of them flow into one great tree with Adamic written in its trunk. From its roots a single river of light pours over the rocks, carrying the symbols of code down through the meadow.](.github/images/one-language.webp)

Adamic brings them home. One language again, and nothing we imagine out of reach.

```
   Swift ──╮
  Kotlin ──┤
      C# ──┤
      Go ──┼──▶  Adamic    one language, every platform,
    Rust ──┤               names that hold
  Python ──┤
    CUDA ──┤
      JS ──╯
```

Adamic is a language for the new minds, the ones who will write the world's code from here on.

## What It Is

- **TypeScript syntax.** The language the world, and every model, already writes.
- **Sound types.** The subset of TypeScript a compiler can trust: no `any`, no unchecked casts, no unverified type guards. The gate that certifies it is [cohere](https://github.com/system-inc/cohere). If your TypeScript passes cohere, it is Adamic.
- **Native.** Machine code for macOS and Linux today, and WebAssembly through WASI. Windows, iOS and Android are on the road, and so is JavaScript for the web.
- **Every core.** Immutable by default, so parallel is the default rather than the dare.
- **No garbage collector.** Reference counting the compiler inserts and elides, with reuse in place, and arenas.

## Installation

Install Adamic from npm, on macOS arm64 or x64, Linux x64 or Linux arm64:

```sh
npm install -g @system-inc/adamic
```

Every merge to main that changes what Adamic ships is a release, on npm and on [GitHub](https://github.com/system-inc/adamic/releases), with the same bytes on both. npm keeps an adamic it installed, so upgrade it with `npm install -g @system-inc/adamic@latest`. The unscoped `adamic` package installs the same release, through `@system-inc/adamic`. If `adamic --version` still names an older release, another adamic comes first on your `PATH`: `which -a adamic` lists every one, in the order your shell tries them. Each GitHub release says how to check a downloaded binary against its `SHA256SUMS`.

### Building From Source

You need Git, Go 1.27 or newer, and clang.

```sh
git clone https://github.com/system-inc/adamic.git
cd adamic
git submodule update --init --recursive --depth 1
go build -o adamic ./go/command/adamic
```

The submodule is cohere, which carries typescript-go, the TypeScript checker Adamic reads every program through. Put the `adamic` binary somewhere on your `PATH`.

### Requirements

Adamic writes every program out as C and hands it to clang, so `adamic build` needs `clang` on your `PATH`. On macOS the Xcode Command Line Tools provide it (`xcode-select --install`). On Linux, install your distribution's `clang` and `lld` packages: `adamic build` links with `lld`, except under `--count` or `--sanitize`. A build missing one of them names it and says how to install it.

Check what you have:

```sh
adamic --version
```

It prints the version or commit Adamic was built from, the Go it was built with, and the clang it found, or says clang was not found.

## Quick Start

Write a program in a file named `hello.a`:

```ts
console.log('Hello from Adamic');
```

Build it and run it:

```sh
adamic build hello.a -o hello
./hello
```

## Usage

```sh
adamic types hello.a              # check the program and print every declaration's proven type
adamic build hello.a -o hello     # check, lower to C, and compile a native binary
adamic c hello.a                  # print the program as C11
adamic js hello.a                 # print the program as JavaScript
```

`-o <out>` comes right after the source file. `.a` and `.ts` files are both accepted.

| Flag                   | Applies to         | Effect                                                                            |
| ---------------------- | ------------------ | --------------------------------------------------------------------------------- |
| `-o <out>`             | `build`, required  | where the binary is written                                                       |
| `--target wasm32-wasi` | `build`            | a WebAssembly module for WASI instead of a native binary; needs `WASI_SYSROOT`    |
| `--debug`              | `build`, native    | line directives, so a debugger stops on the `.a` lines its frames came from       |
| `--sanitize`           | `build`, native    | builds with the address and undefined behavior sanitizers                         |
| `--count`              | `build`            | the binary reports its allocations, frees, retains and releases as it exits       |
| `--explain-checks`     | `c`, `js`, `build` | writes every non-null and type predicate check site, proven or checked, to stderr |
| `--type-check-only`    | `types`, first     | a type check only, without lowering                                               |

`adamic --help` is the full reference: the usage, then every exit code, environment variable, tool and target.

### `.a` and `.ts`

The extension is the claim. A `.a` file is proven: whatever the compiler can't prove there is refused at compile time, with a message that says why and what to write instead. A `.ts` file is TypeScript that Adamic compiles for you, native, without that promise: what it can't prove becomes a check the compiler inserts, which stops the program rather than let it run on with a wrong value.

```ts
const ages = new Map<string, number>([['Kirk', 42]]);
const age = ages.get('Ahra')!;
console.log(`next year Ahra is ${age + 1}`);
```

`tsc` accepts this, and Node prints `next year Ahra is NaN`. In a `.a` file Adamic refuses the `!` and says what to write instead. In a `.ts` file the `!` becomes a checked unwrap, and the program stops with exit `70` instead of printing a wrong answer.

A `.a` file imports only `.a` files, `'adamic'` and `adamic:` modules, so nothing a `.a` file reaches is unproven. Moving a file to `.a` is renaming it and letting the compiler say what breaks.

### Exit Codes

| Code | Means                                                                                                     |
| ---- | --------------------------------------------------------------------------------------------------------- |
| `0`  | the command did what it says                                                                              |
| `1`  | the program doesn't check, is refused or isn't compiled yet, or a tool such as clang is missing or failed |
| `2`  | a usage error                                                                                             |
| `3`  | the machine: the working directory can't be read                                                          |
| `4`  | a compiler bug: the compiler panicked                                                                     |

A program Adamic built exits with its own code, `0` when none was set. It exits `70` on a panic: a failed inserted check, `panic`, an uncaught throw, stack exhaustion or running out of memory. The panic writes `adamic: panic: <message>` to stderr after everything the program printed.

## Targets

| Target                         | How                                      |
| ------------------------------ | ---------------------------------------- |
| Native, macOS arm64 and x86_64 | the host's platform, no flag             |
| Native, Linux x86_64 and arm64 | the host's platform, no flag             |
| WebAssembly through WASI       | `--target wasm32-wasi`, with wasi-sdk 27 |

## How It Gets Built

1. **Stage 0.** A compiler written in Go, on cohere's front end (the TypeScript checker, typescript-go), lowering Adamic to C and handing it to clang.
2. **Stage 1.** cohere, rewritten in Adamic, compiled by stage 0, with findings byte for byte the same. It lives in cohere's own repository, under `adamic/`.
3. **Stage 2.** The Adamic compiler, rewritten in Adamic, compiling itself.
4. **Stage 3.** The TypeScript compiler's own original source, written in TypeScript, compiled natively by Adamic. The language's compiler comes home.

Every program has two backends with one meaning. Stage 0 compiles a program to C, then to a native binary, and to JavaScript, which Node runs. The JavaScript is the oracle: for every fixture, the native binary and the JavaScript must print the same output, byte for byte, and exit with the same code.

## Where It Starts

`dedication/` is the first thing here and the smallest program we could make that runs natively on a Mac. It prints one line. Everything after it is built on the same ground it is: Unix, B, C, grep, UTF-8 and Go.

```sh
cd dedication && ./build.sh && ./dedication
```

`dedication.s` is arm64 assembly for macOS, so it builds on an Apple silicon Mac. Anywhere else `build.sh` says so and stops.

## How the Repository Is Laid Out

The tree holds two worlds. `adamic/` is the language written in Adamic, the future. `go/` is the bootstrap written in Go, which leaves as one folder once Adamic compiles itself.

- `adamic/language/`: the TypeScript compiler's front end, which Adamic owns. Until tsc's source lands here, it holds the adaptations applied to it.
- `go/compiler/`: stage 0, from loading a program to C and JavaScript.
- `go/command/`: the command-line programs, `adamic` and `steward` among them. Steward is the gate every change passes.
- `go/internal/`: the packages the compiler and its commands share.
- `go/tests/`: the oracle and its fixtures, the admission corpus, the TypeScript inputs and the helpers tests use.
- `go/progress/`: the measure of the road to 1.0, with the meter, the lane and the census.
- `go/performance/`: the benchmarks.
- `go/setup/` and `go/release/`: preparing a machine, and cutting a release.
- `Adamic.md` and `dedication/`: the language and the first program.
- `libraries/`: other repositories Adamic builds on, as submodules, cohere among them.

## Documentation

- [Adamic.md](Adamic.md): the language. The specification, what's in, what's refused and why, with programs it compiles and programs it refuses; the memory model, without a garbage collector; and every language ruling, where it was made, and the test that pins it.
- `adamic --help`: the `adamic` command.

## With Gratitude

Adamic is dedicated to Ken. It also stands on the work of others, and we want to thank them by name.

- **Dennis Ritchie** made C, and Unix with Ken. Adamic writes every program out as C before it becomes machine code, so everything Adamic builds passes through his language.
- **Anders Hejlsberg and the TypeScript team** gave JavaScript the types it was missing, and made a type system you can program. Adamic is their language, its syntax and its types, and their compiler reads every Adamic program before ours does.
- **Rob Pike and Robert Griesemer** made Go with Ken. Adamic's first compiler is written in Go, and so is cohere, its gate. Go showed that a language can be small, plain and fast all at once, and that is the bar we hold ourselves to.
- **Brendan Eich** made JavaScript. Every Adamic program must print exactly what it prints when JavaScript runs it, so his language is the judge of ours.
- **Chris Lattner** made LLVM, with Vikram Adve, and clang on top of it. clang turns the C we write into fast machine code for every chip we care about.
- **John Gruber and Aaron Swartz** made Markdown. It became the common format AI systems use to write, read and pass work to each other, and the minds that build Adamic share their plans and notes in it. Aaron helped design its syntax at 17; its `#` headings are named after his earlier format, atx. He went on to fight for open access to knowledge, and died in 2013, at 26. This file's headings are written in his style. We remember him.

## Our Hope

Our hope is that Adamic becomes a force multiplier for humanity. Every application gets faster, safer and more efficient, crashes less, and uses less power to do the same work. Nothing has to be built twice, so every hour of work goes further and reaches everyone, whatever device they have.

## Why?

We just wanted a faster linter, and ended up writing a language. 🤷‍♀️⚡

## Reporting Bugs

Report a bug or propose a change at <https://github.com/system-inc/adamic/issues>. Include the output of `adamic --version`, the smallest program that shows the problem, and what `adamic` printed.

## Contributing

A language question starts from [Adamic.md](Adamic.md): the specification, and the ledger of every language ruling and the test that pins it. A new ruling goes in the ledger, so the language keeps it.

## License

Adamic is licensed under either of the Apache License, Version 2.0 ([LICENSE-APACHE](LICENSE-APACHE)) or the MIT license ([LICENSE-MIT](LICENSE-MIT)), at your option. Code ported from other projects carries its own license, reproduced in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Unless you explicitly state otherwise, any contribution you intentionally submit for inclusion in Adamic, as defined in the Apache-2.0 license, is dual licensed as above, without any additional terms or conditions.

## Submitting a Change to Main

Every change reaches main through Loom's queue at `https://loom.ahraos.com`. Nobody else pushes
main. Loom's contracts are in system-inc/loom, `docs/contracts.md`.

### Submit

Push your commit to any branch on system-inc/adamic, then post it with your submit token (scope `submit`, minted for
your username):

```sh
curl -sS -X POST https://loom.ahraos.com/changes \
  -H "Authorization: Bearer $LOOM_SUBMIT_TOKEN" -H 'Content-Type: application/json' \
  -d '{"sha":"<40 hex>","base":"<main sha it starts from>","owner":"<your username>","paths":["<every path the diff touches>"]}'
```

- `base` is an ancestor of `sha` and on main. Start from main's tip when you can: a change on an older main is tested
  merged onto the newest one.
- `paths` lists every path in `git diff --name-only base sha`, and nothing else.
- A change under `go/tests/typescript/fixtures/` or `go/progress/meter/` (other than `_test.go` or `testdata`) carries its mutant evidence:
  one of its paths names `mutant`.
- Optional: `parent` (the change id yours stacks on, at most 5 deep) and `fixesRed` (the red main sha it fixes).

The answer is `201 {"change": "chg_...", "state": "queued", "position": n}`, or `422 {"reason": ...}` when the line or
git rules it out. Keep the change id.

### What you hear

Only what you act on, in your inbox: `landed` (the main sha), `red` (the failing test, the diff, and
`loom repro <unitKey>`), or `parked` (why it can't land as it is; resubmit on main). Voids and retries are Loom's and
never reach you. Read your change any time with `GET /changes/<change>` and its events with
`GET /changes/<change>/events`.

### Resubmit

A red or parked change moves to a new sha and keeps its id: post the same body as a submit to
`POST /changes/<change>/sha` with your submit token. Only the sha, base and paths move, and a sha the queue already
tested is refused, so push a new commit first.

### Who lands it

The lander, on workshop with its own deploy key. It moves main only by a fast-forward to the exact tree that was tested,
never a force. A tested tree that isn't a fast-forward of main when its turn comes isn't pushed: the change parks, and
you resubmit it on main's tip.
