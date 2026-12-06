package markdown_inline

import (
	"bytes"
	"runtime"
	"sync"
	"testing"
	"time"
)

var inlineSharedOnce sync.Once
var inlineSharedRun func(*testing.T, int)

func sharedInlineShards(test *testing.T) func(*testing.T, int) {
	test.Helper()
	inlineSharedOnce.Do(func() {
		start := time.Now()
		data := collectInlineCorpus(test)
		inlineSharedRun = prepareInlineShards(
			test,
			data.paths,
			data.texts,
			data.files,
			data.generatedEnd,
			data.selected,
		)
		test.Logf("shared setup: %.6fs", time.Since(start).Seconds())
	})
	if inlineSharedRun == nil {
		test.Fatal("shared setup failed")
	}
	return inlineSharedRun
}

// The unit's own budget begins only after it has fetched its products. Over budget fails this shard
// alone. Exiting the process here would end the whole test process, failing every other parallel shard in the
// unit, so a hang is bounded by each child command's own 60 s limit (bounded) instead.
func runInlineUnit(test *testing.T, ordinal int) {
	run := sharedInlineShards(test)
	startInlineClock()
	start := time.Now()
	// Stopped when run returns, and deferred too for a run that ends in test.Fatal or test.Skip, so nothing logs after
	// the test has finished.
	watch := watchInlineUnit(test, start)
	defer watch()
	run(test, ordinal)
	watch()
	elapsed := time.Since(start)
	test.Logf("own work: %.6fs", elapsed.Seconds())
	for _, tick := range inlineLateTicks(start, time.Now()) {
		test.Logf(
			"the process's 1 s clock ticked %.1fs late, arriving %.1fs into this test's own work: the whole process stopped running for that long",
			tick.late.Seconds(),
			tick.at.Sub(start).Seconds(),
		)
	}
	if elapsed > 60*time.Second {
		test.Errorf("cooked: %s exceeded its own 60-second budget (%.3fs)", test.Name(), elapsed.Seconds())
	}
}

// Diagnostics for a test that runs long, log-only (#z9pt5mn). On Oct 16 eight shards that take about 1 s each sat
// 60 s in one Cloud unit while nothing else in its process finished and the box ran on. Two signals tell apart what
// could do that. A 1 s clock in the process notes every tick that arrives more than 5 s late: only a stop of the
// whole process from outside (a freeze, a cgroup stalled in reclaim, `SIGSTOP`) delays it, since its goroutine needs
// nothing the tests hold. A test still running at 45 s of its own work dumps, once a process, the stack of every
// goroutine that isn't waiting to start, which names a lock the tests share (Go's fork lock, if a child's exec hangs)
// or the work a test is doing.
const inlineWatchAfter = 45 * time.Second

const inlineClockLate = 5 * time.Second

type inlineLateTick struct {
	at   time.Time
	late time.Duration
}

var inlineClock struct {
	once sync.Once
	sync.Mutex
	late []inlineLateTick
}

func startInlineClock() {
	inlineClock.once.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Second)
			last := time.Now()
			for range ticker.C {
				now := time.Now()
				if late := now.Sub(last) - time.Second; late > inlineClockLate {
					inlineClock.Lock()
					inlineClock.late = append(inlineClock.late, inlineLateTick{at: now, late: late})
					inlineClock.Unlock()
				}
				last = now
			}
		}()
	})
}

// inlineLateTicks are the late ticks that arrived between start and end.
func inlineLateTicks(start, end time.Time) []inlineLateTick {
	inlineClock.Lock()
	defer inlineClock.Unlock()
	var ticks []inlineLateTick
	for _, tick := range inlineClock.late {
		if !tick.at.Before(start) && !tick.at.After(end) {
			ticks = append(ticks, tick)
		}
	}
	return ticks
}

var inlineDumpOnce sync.Once

// watchInlineUnit logs, if the test is still running inlineWatchAfter into its own work, that it is, and the first
// such test in the process logs the goroutines' stacks, unless the watch itself fired late. It returns the function
// that stops the watch, after which nothing logs.
func watchInlineUnit(test *testing.T, start time.Time) func() {
	var mutex sync.Mutex
	finished := false
	timer := time.AfterFunc(inlineWatchAfter, func() {
		mutex.Lock()
		defer mutex.Unlock()
		if finished {
			return
		}
		elapsed := time.Since(start)
		test.Logf("still running %.1fs into its own work", elapsed.Seconds())
		// A watch that fires late was stopped with the whole process (the clock logs how long), and the stacks now
		// would show only what runs after it, so it leaves them out.
		if late := elapsed - inlineWatchAfter; late > inlineClockLate {
			test.Logf(
				"this watch fired %.1fs late, so the whole process was stopped: no goroutine dump",
				late.Seconds(),
			)
			return
		}
		inlineDumpOnce.Do(func() { test.Logf("goroutines not waiting to start:\n%s", inlineStacks()) })
	})
	return func() {
		mutex.Lock()
		finished = true
		mutex.Unlock()
		timer.Stop()
	}
}

// inlineStacks is every goroutine's stack but those of tests paused in t.Parallel, about 2,000 of them, which only
// wait for their turn.
func inlineStacks() []byte {
	buffer := make([]byte, 64<<20)
	buffer = buffer[:runtime.Stack(buffer, true)]
	var kept [][]byte
	for _, stack := range bytes.Split(buffer, []byte("\n\n")) {
		if !bytes.Contains(stack, []byte("testing.(*T).Parallel")) {
			kept = append(kept, stack)
		}
	}
	return bytes.Join(kept, []byte("\n\n"))
}

func TestMarkdownInline_0000(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 0)
}
func TestMarkdownInline_0001(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 1)
}
func TestMarkdownInline_0002(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 2)
}
func TestMarkdownInline_0003(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 3)
}
func TestMarkdownInline_0004(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 4)
}
func TestMarkdownInline_0005(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 5)
}
func TestMarkdownInline_0006(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 6)
}
func TestMarkdownInline_0007(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 7)
}
func TestMarkdownInline_0008(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 8)
}
func TestMarkdownInline_0009(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 9)
}
func TestMarkdownInline_0010(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 10)
}
func TestMarkdownInline_0011(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 11)
}
func TestMarkdownInline_0012(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 12)
}
func TestMarkdownInline_0013(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 13)
}
func TestMarkdownInline_0014(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 14)
}
func TestMarkdownInline_0015(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 15)
}
func TestMarkdownInline_0016(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 16)
}
func TestMarkdownInline_0017(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 17)
}
func TestMarkdownInline_0018(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 18)
}
func TestMarkdownInline_0019(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 19)
}
func TestMarkdownInline_0020(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 20)
}
func TestMarkdownInline_0021(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 21)
}
func TestMarkdownInline_0022(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 22)
}
func TestMarkdownInline_0023(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 23)
}
func TestMarkdownInline_0024(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 24)
}
func TestMarkdownInline_0025(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 25)
}
func TestMarkdownInline_0026(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 26)
}
func TestMarkdownInline_0027(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 27)
}
func TestMarkdownInline_0028(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 28)
}
func TestMarkdownInline_0029(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 29)
}
func TestMarkdownInline_0030(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 30)
}
func TestMarkdownInline_0031(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 31)
}
func TestMarkdownInline_0032(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 32)
}
func TestMarkdownInline_0033(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 33)
}
func TestMarkdownInline_0034(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 34)
}
func TestMarkdownInline_0035(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 35)
}
func TestMarkdownInline_0036(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 36)
}
func TestMarkdownInline_0037(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 37)
}
func TestMarkdownInline_0038(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 38)
}
func TestMarkdownInline_0039(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 39)
}
func TestMarkdownInline_0040(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 40)
}
func TestMarkdownInline_0041(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 41)
}
func TestMarkdownInline_0042(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 42)
}
func TestMarkdownInline_0043(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 43)
}
func TestMarkdownInline_0044(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 44)
}
func TestMarkdownInline_0045(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 45)
}
func TestMarkdownInline_0046(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 46)
}
func TestMarkdownInline_0047(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 47)
}
func TestMarkdownInline_0048(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 48)
}
func TestMarkdownInline_0049(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 49)
}
func TestMarkdownInline_0050(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 50)
}
func TestMarkdownInline_0051(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 51)
}
func TestMarkdownInline_0052(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 52)
}
func TestMarkdownInline_0053(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 53)
}
func TestMarkdownInline_0054(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 54)
}
func TestMarkdownInline_0055(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 55)
}
func TestMarkdownInline_0056(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 56)
}
func TestMarkdownInline_0057(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 57)
}
func TestMarkdownInline_0058(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 58)
}
func TestMarkdownInline_0059(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 59)
}
func TestMarkdownInline_0060(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 60)
}
func TestMarkdownInline_0061(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 61)
}
func TestMarkdownInline_0062(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 62)
}
func TestMarkdownInline_0063(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 63)
}
func TestMarkdownInline_0064(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 64)
}
func TestMarkdownInline_0065(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 65)
}
func TestMarkdownInline_0066(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 66)
}
func TestMarkdownInline_0067(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 67)
}
func TestMarkdownInline_0068(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 68)
}
func TestMarkdownInline_0069(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 69)
}
func TestMarkdownInline_0070(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 70)
}
func TestMarkdownInline_0071(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 71)
}
func TestMarkdownInline_0072(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 72)
}
func TestMarkdownInline_0073(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 73)
}
func TestMarkdownInline_0074(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 74)
}
func TestMarkdownInline_0075(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 75)
}
func TestMarkdownInline_0076(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 76)
}
func TestMarkdownInline_0077(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 77)
}
func TestMarkdownInline_0078(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 78)
}
func TestMarkdownInline_0079(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 79)
}
func TestMarkdownInline_0080(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 80)
}
func TestMarkdownInline_0081(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 81)
}
func TestMarkdownInline_0082(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 82)
}
func TestMarkdownInline_0083(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 83)
}
func TestMarkdownInline_0084(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 84)
}
func TestMarkdownInline_0085(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 85)
}
func TestMarkdownInline_0086(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 86)
}
func TestMarkdownInline_0087(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 87)
}
func TestMarkdownInline_0088(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 88)
}
func TestMarkdownInline_0089(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 89)
}
func TestMarkdownInline_0090(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 90)
}
func TestMarkdownInline_0091(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 91)
}
func TestMarkdownInline_0092(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 92)
}
func TestMarkdownInline_0093(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 93)
}
func TestMarkdownInline_0094(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 94)
}
func TestMarkdownInline_0095(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 95)
}
func TestMarkdownInline_0096(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 96)
}
func TestMarkdownInline_0097(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 97)
}
func TestMarkdownInline_0098(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 98)
}
func TestMarkdownInline_0099(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 99)
}
func TestMarkdownInline_0100(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 100)
}
func TestMarkdownInline_0101(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 101)
}
func TestMarkdownInline_0102(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 102)
}
func TestMarkdownInline_0103(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 103)
}
func TestMarkdownInline_0104(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 104)
}
func TestMarkdownInline_0105(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 105)
}
func TestMarkdownInline_0106(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 106)
}
func TestMarkdownInline_0107(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 107)
}
func TestMarkdownInline_0108(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 108)
}
func TestMarkdownInline_0109(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 109)
}
func TestMarkdownInline_0110(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 110)
}
func TestMarkdownInline_0111(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 111)
}
func TestMarkdownInline_0112(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 112)
}
func TestMarkdownInline_0113(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 113)
}
func TestMarkdownInline_0114(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 114)
}
func TestMarkdownInline_0115(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 115)
}
func TestMarkdownInline_0116(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 116)
}
func TestMarkdownInline_0117(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 117)
}
func TestMarkdownInline_0118(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 118)
}
func TestMarkdownInline_0119(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 119)
}
func TestMarkdownInline_0120(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 120)
}
func TestMarkdownInline_0121(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 121)
}
func TestMarkdownInline_0122(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 122)
}
func TestMarkdownInline_0123(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 123)
}
func TestMarkdownInline_0124(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 124)
}
func TestMarkdownInline_0125(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 125)
}
func TestMarkdownInline_0126(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 126)
}
func TestMarkdownInline_0127(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 127)
}
func TestMarkdownInline_0128(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 128)
}
func TestMarkdownInline_0129(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 129)
}
func TestMarkdownInline_0130(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 130)
}
func TestMarkdownInline_0131(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 131)
}
func TestMarkdownInline_0132(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 132)
}
func TestMarkdownInline_0133(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 133)
}
func TestMarkdownInline_0134(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 134)
}
func TestMarkdownInline_0135(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 135)
}
func TestMarkdownInline_0136(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 136)
}
func TestMarkdownInline_0137(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 137)
}
func TestMarkdownInline_0138(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 138)
}
func TestMarkdownInline_0139(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 139)
}
func TestMarkdownInline_0140(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 140)
}
func TestMarkdownInline_0141(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 141)
}
func TestMarkdownInline_0142(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 142)
}
func TestMarkdownInline_0143(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 143)
}
func TestMarkdownInline_0144(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 144)
}
func TestMarkdownInline_0145(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 145)
}
func TestMarkdownInline_0146(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 146)
}
func TestMarkdownInline_0147(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 147)
}
func TestMarkdownInline_0148(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 148)
}
func TestMarkdownInline_0149(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 149)
}
func TestMarkdownInline_0150(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 150)
}
func TestMarkdownInline_0151(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 151)
}
func TestMarkdownInline_0152(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 152)
}
func TestMarkdownInline_0153(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 153)
}
func TestMarkdownInline_0154(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 154)
}
func TestMarkdownInline_0155(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 155)
}
func TestMarkdownInline_0156(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 156)
}
func TestMarkdownInline_0157(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 157)
}
func TestMarkdownInline_0158(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 158)
}
func TestMarkdownInline_0159(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 159)
}
func TestMarkdownInline_0160(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 160)
}
func TestMarkdownInline_0161(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 161)
}
func TestMarkdownInline_0162(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 162)
}
func TestMarkdownInline_0163(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 163)
}
func TestMarkdownInline_0164(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 164)
}
func TestMarkdownInline_0165(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 165)
}
func TestMarkdownInline_0166(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 166)
}
func TestMarkdownInline_0167(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 167)
}
func TestMarkdownInline_0168(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 168)
}
func TestMarkdownInline_0169(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 169)
}
func TestMarkdownInline_0170(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 170)
}
func TestMarkdownInline_0171(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 171)
}
func TestMarkdownInline_0172(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 172)
}
func TestMarkdownInline_0173(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 173)
}
func TestMarkdownInline_0174(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 174)
}
func TestMarkdownInline_0175(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 175)
}
func TestMarkdownInline_0176(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 176)
}
func TestMarkdownInline_0177(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 177)
}
func TestMarkdownInline_0178(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 178)
}
func TestMarkdownInline_0179(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 179)
}
func TestMarkdownInline_0180(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 180)
}
func TestMarkdownInline_0181(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 181)
}
func TestMarkdownInline_0182(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 182)
}
func TestMarkdownInline_0183(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 183)
}
func TestMarkdownInline_0184(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 184)
}
func TestMarkdownInline_0185(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 185)
}
func TestMarkdownInline_0186(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 186)
}
func TestMarkdownInline_0187(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 187)
}
func TestMarkdownInline_0188(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 188)
}
func TestMarkdownInline_0189(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 189)
}
func TestMarkdownInline_0190(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 190)
}
func TestMarkdownInline_0191(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 191)
}
func TestMarkdownInline_0192(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 192)
}
func TestMarkdownInline_0193(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 193)
}
func TestMarkdownInline_0194(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 194)
}
func TestMarkdownInline_0195(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 195)
}
func TestMarkdownInline_0196(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 196)
}
func TestMarkdownInline_0197(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 197)
}
func TestMarkdownInline_0198(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 198)
}
func TestMarkdownInline_0199(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 199)
}
func TestMarkdownInline_0200(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 200)
}
func TestMarkdownInline_0201(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 201)
}
func TestMarkdownInline_0202(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 202)
}
func TestMarkdownInline_0203(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 203)
}
func TestMarkdownInline_0204(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 204)
}
func TestMarkdownInline_0205(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 205)
}
func TestMarkdownInline_0206(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 206)
}
func TestMarkdownInline_0207(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 207)
}
func TestMarkdownInline_0208(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 208)
}
func TestMarkdownInline_0209(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 209)
}
func TestMarkdownInline_0210(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 210)
}
func TestMarkdownInline_0211(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 211)
}
func TestMarkdownInline_0212(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 212)
}
func TestMarkdownInline_0213(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 213)
}
func TestMarkdownInline_0214(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 214)
}
func TestMarkdownInline_0215(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 215)
}
func TestMarkdownInline_0216(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 216)
}
func TestMarkdownInline_0217(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 217)
}
func TestMarkdownInline_0218(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 218)
}
func TestMarkdownInline_0219(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 219)
}
func TestMarkdownInline_0220(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 220)
}
func TestMarkdownInline_0221(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 221)
}
func TestMarkdownInline_0222(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 222)
}
func TestMarkdownInline_0223(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 223)
}
func TestMarkdownInline_0224(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 224)
}
func TestMarkdownInline_0225(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 225)
}
func TestMarkdownInline_0226(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 226)
}
func TestMarkdownInline_0227(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 227)
}
func TestMarkdownInline_0228(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 228)
}
func TestMarkdownInline_0229(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 229)
}
func TestMarkdownInline_0230(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 230)
}
func TestMarkdownInline_0231(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 231)
}
func TestMarkdownInline_0232(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 232)
}
func TestMarkdownInline_0233(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 233)
}
func TestMarkdownInline_0234(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 234)
}
func TestMarkdownInline_0235(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 235)
}
func TestMarkdownInline_0236(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 236)
}
func TestMarkdownInline_0237(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 237)
}
func TestMarkdownInline_0238(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 238)
}
func TestMarkdownInline_0239(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 239)
}
func TestMarkdownInline_0240(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 240)
}
func TestMarkdownInline_0241(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 241)
}
func TestMarkdownInline_0242(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 242)
}
func TestMarkdownInline_0243(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 243)
}
func TestMarkdownInline_0244(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 244)
}
func TestMarkdownInline_0245(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 245)
}
func TestMarkdownInline_0246(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 246)
}
func TestMarkdownInline_0247(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 247)
}
func TestMarkdownInline_0248(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 248)
}
func TestMarkdownInline_0249(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 249)
}
func TestMarkdownInline_0250(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 250)
}
func TestMarkdownInline_0251(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 251)
}
func TestMarkdownInline_0252(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 252)
}
func TestMarkdownInline_0253(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 253)
}
func TestMarkdownInline_0254(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 254)
}
func TestMarkdownInline_0255(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 255)
}
func TestMarkdownInline_0256(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 256)
}
func TestMarkdownInline_0257(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 257)
}
func TestMarkdownInline_0258(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 258)
}
func TestMarkdownInline_0259(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 259)
}
func TestMarkdownInline_0260(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 260)
}
func TestMarkdownInline_0261(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 261)
}
func TestMarkdownInline_0262(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 262)
}
func TestMarkdownInline_0263(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 263)
}
func TestMarkdownInline_0264(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 264)
}
func TestMarkdownInline_0265(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 265)
}
func TestMarkdownInline_0266(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 266)
}
func TestMarkdownInline_0267(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 267)
}
func TestMarkdownInline_0268(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 268)
}
func TestMarkdownInline_0269(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 269)
}
func TestMarkdownInline_0270(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 270)
}
func TestMarkdownInline_0271(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 271)
}
func TestMarkdownInline_0272(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 272)
}
func TestMarkdownInline_0273(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 273)
}
func TestMarkdownInline_0274(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 274)
}
func TestMarkdownInline_0275(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 275)
}
func TestMarkdownInline_0276(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 276)
}
func TestMarkdownInline_0277(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 277)
}
func TestMarkdownInline_0278(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 278)
}
func TestMarkdownInline_0279(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 279)
}
func TestMarkdownInline_0280(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 280)
}
func TestMarkdownInline_0281(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 281)
}
func TestMarkdownInline_0282(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 282)
}
func TestMarkdownInline_0283(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 283)
}
func TestMarkdownInline_0284(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 284)
}
func TestMarkdownInline_0285(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 285)
}
func TestMarkdownInline_0286(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 286)
}
func TestMarkdownInline_0287(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 287)
}
func TestMarkdownInline_0288(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 288)
}
func TestMarkdownInline_0289(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 289)
}
func TestMarkdownInline_0290(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 290)
}
func TestMarkdownInline_0291(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 291)
}
func TestMarkdownInline_0292(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 292)
}
func TestMarkdownInline_0293(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 293)
}
func TestMarkdownInline_0294(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 294)
}
func TestMarkdownInline_0295(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 295)
}
func TestMarkdownInline_0296(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 296)
}
func TestMarkdownInline_0297(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 297)
}
func TestMarkdownInline_0298(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 298)
}
func TestMarkdownInline_0299(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 299)
}
func TestMarkdownInline_0300(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 300)
}
func TestMarkdownInline_0301(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 301)
}
func TestMarkdownInline_0302(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 302)
}
func TestMarkdownInline_0303(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 303)
}
func TestMarkdownInline_0304(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 304)
}
func TestMarkdownInline_0305(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 305)
}
func TestMarkdownInline_0306(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 306)
}
func TestMarkdownInline_0307(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 307)
}
func TestMarkdownInline_0308(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 308)
}
func TestMarkdownInline_0309(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 309)
}
func TestMarkdownInline_0310(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 310)
}
func TestMarkdownInline_0311(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 311)
}
func TestMarkdownInline_0312(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 312)
}
func TestMarkdownInline_0313(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 313)
}
func TestMarkdownInline_0314(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 314)
}
func TestMarkdownInline_0315(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 315)
}
func TestMarkdownInline_0316(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 316)
}
func TestMarkdownInline_0317(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 317)
}
func TestMarkdownInline_0318(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 318)
}
func TestMarkdownInline_0319(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 319)
}
func TestMarkdownInline_0320(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 320)
}
func TestMarkdownInline_0321(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 321)
}
func TestMarkdownInline_0322(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 322)
}
func TestMarkdownInline_0323(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 323)
}
func TestMarkdownInline_0324(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 324)
}
func TestMarkdownInline_0325(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 325)
}
func TestMarkdownInline_0326(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 326)
}
func TestMarkdownInline_0327(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 327)
}
func TestMarkdownInline_0328(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 328)
}
func TestMarkdownInline_0329(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 329)
}
func TestMarkdownInline_0330(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 330)
}
func TestMarkdownInline_0331(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 331)
}
func TestMarkdownInline_0332(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 332)
}
func TestMarkdownInline_0333(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 333)
}
func TestMarkdownInline_0334(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 334)
}
func TestMarkdownInline_0335(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 335)
}
func TestMarkdownInline_0336(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 336)
}
func TestMarkdownInline_0337(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 337)
}
func TestMarkdownInline_0338(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 338)
}
func TestMarkdownInline_0339(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 339)
}
func TestMarkdownInline_0340(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 340)
}
func TestMarkdownInline_0341(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 341)
}
func TestMarkdownInline_0342(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 342)
}
func TestMarkdownInline_0343(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 343)
}
func TestMarkdownInline_0344(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 344)
}
func TestMarkdownInline_0345(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 345)
}
func TestMarkdownInline_0346(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 346)
}
func TestMarkdownInline_0347(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 347)
}
func TestMarkdownInline_0348(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 348)
}
func TestMarkdownInline_0349(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 349)
}
func TestMarkdownInline_0350(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 350)
}
func TestMarkdownInline_0351(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 351)
}
func TestMarkdownInline_0352(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 352)
}
func TestMarkdownInline_0353(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 353)
}
func TestMarkdownInline_0354(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 354)
}
func TestMarkdownInline_0355(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 355)
}
func TestMarkdownInline_0356(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 356)
}
func TestMarkdownInline_0357(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 357)
}
func TestMarkdownInline_0358(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 358)
}
func TestMarkdownInline_0359(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 359)
}
func TestMarkdownInline_0360(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 360)
}
func TestMarkdownInline_0361(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 361)
}
func TestMarkdownInline_0362(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 362)
}
func TestMarkdownInline_0363(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 363)
}
func TestMarkdownInline_0364(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 364)
}
func TestMarkdownInline_0365(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 365)
}
func TestMarkdownInline_0366(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 366)
}
func TestMarkdownInline_0367(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 367)
}
func TestMarkdownInline_0368(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 368)
}
func TestMarkdownInline_0369(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 369)
}
func TestMarkdownInline_0370(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 370)
}
func TestMarkdownInline_0371(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 371)
}
func TestMarkdownInline_0372(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 372)
}
func TestMarkdownInline_0373(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 373)
}
func TestMarkdownInline_0374(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 374)
}
func TestMarkdownInline_0375(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 375)
}
func TestMarkdownInline_0376(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 376)
}
func TestMarkdownInline_0377(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 377)
}
func TestMarkdownInline_0378(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 378)
}
func TestMarkdownInline_0379(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 379)
}
func TestMarkdownInline_0380(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 380)
}
func TestMarkdownInline_0381(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 381)
}
func TestMarkdownInline_0382(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 382)
}
func TestMarkdownInline_0383(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 383)
}
func TestMarkdownInline_0384(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 384)
}
func TestMarkdownInline_0385(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 385)
}
func TestMarkdownInline_0386(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 386)
}
func TestMarkdownInline_0387(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 387)
}
func TestMarkdownInline_0388(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 388)
}
func TestMarkdownInline_0389(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 389)
}
func TestMarkdownInline_0390(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 390)
}
func TestMarkdownInline_0391(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 391)
}
func TestMarkdownInline_0392(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 392)
}
func TestMarkdownInline_0393(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 393)
}
func TestMarkdownInline_0394(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 394)
}
func TestMarkdownInline_0395(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 395)
}
func TestMarkdownInline_0396(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 396)
}
func TestMarkdownInline_0397(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 397)
}
func TestMarkdownInline_0398(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 398)
}
func TestMarkdownInline_0399(test *testing.T) {
	test.Parallel()
	runInlineUnit(test, 399)
}
