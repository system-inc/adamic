package lower

import (
	"errors"
	"github.com/system-inc/adamic/go/compiler/ir"
	"strings"
	"testing"
)

const watchSource = `import * as fs from 'node:fs';
function observe(curr: fs.Stats, prev: fs.Stats): void { console.log(String(curr.mtimeMs) + " " + String(prev.size)); }
fs.watchFile('x', {persistent:true, interval:250}, observe);
fs.unwatchFile('x', observe);
fs.unwatchFile('x');`

func TestNodeWatchFilePollingForms(test *testing.T) {
	test.Parallel()
	program, lowerSourceError := lowerSource(test, watchSource)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
	if !program.HasPromises() {
		test.Fatal("watchFile must run the loop without an explicit Promise")
	}
	operations := map[string]int{}
	walk(program.Main, func(node any) bool {
		if call, ok := node.(ir.NodeFsFile); ok {
			operations[call.Operation]++
		}
		return true
	})
	if operations["host_watch_file"] != 1 || operations["host_unwatch_file"] != 2 {
		test.Fatal(operations)
	}
}
func TestNodeWatchFileOtherFormsRefused(test *testing.T) {
	test.Parallel()
	cases := []struct{ code, want string }{
		{`const watcher = fs.watchFile('x', {persistent:true, interval:5}, observe);`, "used as a value"},
		{`fs.watchFile('x', observe);`, "outside the stat-polling signature"},
		{
			`fs.watchFile('x', {persistent:true, interval:5, bigint:true}, (_c:fs.BigIntStats,_p:fs.BigIntStats):void=>{});`,
			"options",
		},
		{`fs.watchFile('x', {persistent:true, interval:5}, (_c:fs.Stats,_p:fs.Stats):number=>1);`, "listener outside"},
		{`fs.watchFile('x', {persistent:true, interval:5}, (_c:fs.Stats):void=>{});`, "listener outside"},
		{`fs.watchFile?.('x', {persistent:true, interval:5}, observe);`, "optional call"},
	}
	prefix := `import * as fs from 'node:fs'; function observe(_c:fs.Stats,_p:fs.Stats):void{}`
	for _, testCase := range cases {
		_, lowerSourceError := lowerSource(test, prefix+testCase.code)
		if lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), testCase.want) {
			test.Errorf("%s: want %q, got %v", testCase.code, testCase.want, lowerSourceError)
		}
	}
}

func TestNodeWatchFileTscCloseShape(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `import * as fs from 'node:fs';
 function start(path:string): {close:()=>void} {
 fs.watchFile(path,{persistent:true,interval:250}, changed);
 return {close:()=>fs.unwatchFile(path,changed)};
 function changed(curr:fs.Stats,prev:fs.Stats):void {console.log(path+String(curr.size-prev.size));}
 }
 start('x').close();`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
}
func TestNodeWatchFileVoidViewCannotHideOwnedResult(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `import * as fs from 'node:fs';
 function stringResult(_curr:fs.Stats,_prev:fs.Stats):string {return 'owned';}
 const listener:(curr:fs.Stats,prev:fs.Stats)=>void=stringResult;
 fs.watchFile('x',{persistent:true,interval:250},listener);`)
	if lowerSourceError == nil || !strings.Contains(lowerSourceError.Error(), "listener outside") {
		test.Fatal(lowerSourceError)
	}
}

func TestNodeWatchFileUsesLibrarySymbols(test *testing.T) {
	test.Parallel()
	for _, source := range []string{
		`import {watchFile as poll,unwatchFile as stop,Stats} from 'node:fs';
 function changed(_curr:Stats,_prev:Stats):void{}
 poll('x',{persistent:true,interval:250},changed);stop('x',changed);`,
		`function watchFile(text:string):string{return text;}console.log(watchFile('own'));`,
	} {
		if _, lowerSourceError := lowerSource(test, source); lowerSourceError != nil {
			test.Fatal(lowerSourceError)
		}
	}
}

func TestNodeWatchFileCallbackViews(test *testing.T) {
	test.Parallel()
	for _, parameter := range []struct{ name, of, want string }{
		{"h11", "{blocks:number}", "node:fs.StatsBase.blocks"},
		{"any", "any", "hides a host object"},
		{"unknown", "unknown", "hides a host object"},
	} {
		test.Run(parameter.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, `import * as fs from 'node:fs';
function changed(curr:`+parameter.of+`,prev:fs.Stats):void{}
fs.watchFile('x',{persistent:true,interval:10},changed);`)
			var notYet *NotYet
			if !errors.As(lowerSourceError, &notYet) ||
				!strings.Contains(notYet.What, parameter.want) ||
				!strings.Contains(notYet.Where, "main.a:3:") {
				test.Fatalf("want argument-located NotYet %q, got %v", parameter.want, lowerSourceError)
			}
		})
	}
}
func TestNodeWatchFileMtimeUnaryPlus(test *testing.T) {
	test.Parallel()
	_, lowerSourceError := lowerSource(test, `import * as fs from 'node:fs';
 function changed(curr:fs.Stats,prev:fs.Stats):void { console.log(String(+curr.mtime === 0) + " " + String(+prev.mtime === 0) + " " + String(+curr.mtime === +prev.mtime)); }
 fs.watchFile('x',{persistent:true,interval:10},changed);
 fs.unwatchFile('x',changed);`)
	if lowerSourceError != nil {
		test.Fatal(lowerSourceError)
	}
}

func TestNodeWatchFileOptionTypeRefusals(test *testing.T) {
	test.Parallel()
	prefix := `import * as fs from 'node:fs'; function observe(_curr:fs.Stats,_prev:fs.Stats):void{}`
	for _, probe := range []struct{ name, code, want string }{
		{
			"persistent",
			`fs.watchFile('x',{persistent:undefined,interval:5},observe);`,
			"node:fs.watchFile with a non-boolean persistent",
		},
		{
			"interval",
			`function start(interval:any):void {fs.watchFile('x',{persistent:true,interval:interval},observe);} start('x');`,
			"a member typed any (interval) related to number | undefined at the argument site",
		},
		{
			"absent",
			`fs.watchFile('x',{persistent:true},observe);`,
			"node:fs.watchFile outside {persistent, interval} options",
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			_, lowerSourceError := lowerSource(test, prefix+probe.code)
			var notYet *NotYet
			if !errors.As(lowerSourceError, &notYet) || notYet.What != probe.want {
				test.Fatalf("want exact NotYet %q, got %v", probe.want, lowerSourceError)
			}
		})
	}
}

// Literal undefined and a live optional number both reach the throwing host call.
func TestNodeWatchFileOptionalInterval(test *testing.T) {
	test.Parallel()
	prefix := `import * as fs from 'node:fs'; function observe(_curr:fs.Stats,_prev:fs.Stats):void{}`
	for _, probe := range []struct{ name, code string }{
		{"undefined", `fs.watchFile('x',{persistent:true,interval:undefined},observe);`},
		{
			"binding",
			`const interval:undefined = undefined; fs.watchFile('x',{persistent:true,interval:interval},observe);`,
		},
		{
			"optional",
			`function start(interval:number|undefined):void {fs.watchFile('x',{persistent:true,interval:interval},observe);} start(undefined);start(10);`,
		},
	} {
		test.Run(probe.name, func(test *testing.T) {
			test.Parallel()
			program, lowerSourceError := lowerSource(test, prefix+probe.code)
			if lowerSourceError != nil {
				test.Fatal(lowerSourceError)
			}
			found := false
			visit := func(node any) bool {
				if call, ok := node.(ir.NodeFsFile); ok && call.Operation == "host_watch_file" {
					found = true
					if call.Arguments[2].Type() != ir.MaybeNumber || !call.MayThrow() {
						test.Fatalf("optional interval must stay optional and throwing: %+v", call)
					}
				}
				return true
			}
			walk(program.Main, visit)
			for _, function := range program.Functions {
				walk(function.Body, visit)
			}
			if !found {
				test.Fatal("watchFile call missing")
			}
		})
	}
}
