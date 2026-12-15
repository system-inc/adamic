package main

// reference is what --help prints after the usage: what a built program exits with, what the command and a built
// program read from the environment, the tools a build runs and the targets it makes. The command's own exit codes are
// run's (main.go). Each line here is a fact the code it names keeps; a change that moves one changes it here.
const reference = `exit codes, adamic:
  0  done; --help, --version, and upgrade at the latest release, which changes nothing
  1  the program doesn't check, is refused or isn't compiled yet; a target refuses an option; a tool is missing
     or clang failed; upgrade refused or failed; the output couldn't be written
  2  usage error
  3  the working directory can't be read, so a relative -o has nowhere to go
  4  the compiler panicked: stderr gets "adamic: compiler bug: <value>" and the stack

exit codes, a program adamic built:
  0, or its own   it finished; main returns the stored exit code, 0 when none was set
  70              a panic: an uncaught throw, a failed inserted check, stack exhaustion, out of memory, an index
                  written out of range; stderr gets "adamic: panic: <message>" after what the program printed
  70, silently    stdout or stderr couldn't be written, or a closed standard descriptor couldn't be reopened
  a signal        a catchable stop signal flushes output and re-raises; SIGPIPE, SIGXFSZ and SIGUSR1 are ignored
  SIGABRT         an internal async-loop failure
  --sanitize      ASan and UBSan exit with their own defaults
  adamic js output stops the same way, exit 70, only where its 'adamic' import resolves to the oracle's module.

environment, adamic build:
  PATH                          where clang, llvm-ar and ar, and on Linux ld.lld, are found; a build names a
                                missing one and how to install it before it compiles
  ADAMIC_TOOLS                  <ADAMIC_TOOLS>/bin then <ADAMIC_TOOLS>/go/bin are searched before PATH
  ADAMIC_SANDBOX=1              no fallback to PATH, and ADAMIC_BUILD_CACHE_DIR must be set
  GOOS, GOARCH                  the platform a native build is for, this process's own when unset; another
                                platform's darwin or linux build is refused until its SDK or sysroot is pinned
  WASI_SYSROOT                  required for --target wasm32-wasi; the SDK's clang is taken from beside it
  ADAMIC_BUILD_CACHE_DIR        where the compiled runtime is cached (default: the user cache, adamic-build)
  ADAMIC_BUILD_OUTPUT_DIR       a separate directory to write cache entries to
  ADAMIC_CC_JOBSERVER           a FIFO every clang call takes a token from first
  ADAMIC_NATIVE_SPLIT=1         builds the program as split C units instead of one file
  ADAMIC_NATIVE_JOBS            split builds: parallel clang jobs (default 1)
  ADAMIC_GATE_UNCACHED=1        split builds: bypass the unit cache
  ADAMIC_NATIVE_UNIT_CHECK      split builds: compile every unit taken from the cache again to check its bytes
                                (default: one hit in 20)
  ADAMIC_NATIVE_UNIT_CACHE=off  split builds: every unit compiles uncached
  ADAMIC_BUILD_LOG              appends a line per clang compile, build and archive step
  TMPDIR                        where build directories are made
  clang and ar run under a fixed environment: CPATH, SDKROOT and DYLD_* never reach them, and CC doesn't choose
  the compiler.

environment, adamic upgrade:
  ADAMIC_INSTALL_ROOT  the install root, <root>/<version>/adamic (default $HOME/.local/share/adamic)
  ADAMIC_BIN           the directory of the adamic link (default $HOME/.local/bin)
  ADAMIC_RELEASES      the releases address (default https://github.com/system-inc/adamic/releases)
  an adamic npm installed, one under node_modules, is npm's: upgrade refuses it and names
                       npm install -g @system-inc/adamic@latest

environment, a program adamic built:
  ADAMIC_THREADS                            worker threads, 1 to 4096; anything else panics (70)
  ADAMIC_LEAK_CHECK                         an intentional exit writes "adamic: intentional exit: status N"
  ADAMIC_TSGO_PROFILE, ADAMIC_TSGO_TIMING   tsgo builds: checker profiling and timing
  TMPDIR, TMP, TEMP                         os.tmpdir()

toolchain (adamic ships none; it runs what it finds):
  clang                 build, native; its version isn't checked (go/setup/setup.sh installs 20.1.8)
  lld                   build on Linux, through clang's -fuse-ld=lld
  llvm-ar, else ar      the runtime archive
  wasi-sdk 27           --target wasm32-wasi, found by WASI_SYSROOT; any other SDK's clang is refused by name
  a tsgo archive        --tsgo, built with go build -buildmode=c-archive ./go/compiler/bridge/typescript_go/archive
  Node 24               running adamic js output; adamic itself never runs it
  clang flags: -std=c11 -Wall -Wextra -Werror -pedantic -ffp-contract=off -fno-optimize-sibling-calls on every
  build; native adds --target=<triple> -pthread, wasm32-wasi --target=wasm32-wasi --sysroot=$WASI_SYSROOT; then
  --sanitize -O1 -g, wasm32-wasi -Oz, everything else -O2, and -flto=thin on a native build with neither --count
  nor --sanitize.

targets:
  native Linux x86_64 and arm64, native macOS arm64 and x86_64: chosen by GOOS and GOARCH, the host's own only
  wasm32-wasi: --target wasm32-wasi, the only --target accepted
  JavaScript: adamic js
  tsgo-linked native: --tsgo <archive>
  There is no Windows, iOS, Android or embedded target.`
