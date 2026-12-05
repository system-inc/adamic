package javascript

// Node retains real functions; compiled function values use the closure calling convention.
// One adapter per closure preserves unwatchFile's listener identity.
const nodeWatchFileRuntime = `const adamicWatchFileListeners = new WeakMap();
const adamicWatchFileListener = callback => {
 if (!adamicWatchFileListeners.has(callback)) {
  adamicWatchFileListeners.set(callback, (curr, prev) => adamicCall(callback, [curr, prev]));
 }
 return adamicWatchFileListeners.get(callback);
};
`

// setTimeout called from source is Node's own, its Timeout Node's, and its callback a function in
// the closure calling convention, handed the extra arguments Node hands it. A delay Node warns for
// (NaN, negative or past 2^31 - 1 ms) is Node's own too, its warning and its 1 ms, which native's
// timer provider writes in the same words (timers_impl.h, #zhgmbwz).
// clearTimeout is Node's own after native's check (#995spev): an object that isn't a Timeout, known
// by the prototype a probe timer has, but holds a truthy own _onTimeout stops before Node would
// unenroll it.
const nodeTimersRuntime = `const adamicSetTimeout = (callback, delay, values) => {
 return globalThis.setTimeout((...handed) => { adamicCall(callback, handed); }, delay, ...values);
};
const adamicTimeoutPrototype = (() => { const probe = globalThis.setTimeout(() => {}, 1); globalThis.clearTimeout(probe); return Object.getPrototypeOf(probe); })();
const adamicClearTimeout = (value) => {
 if (typeof value === 'object' && value !== null && Object.getPrototypeOf(value) !== adamicTimeoutPrototype && Object.hasOwn(value, '_onTimeout') && value._onTimeout) panic("clearTimeout of an object that isn't a timer but holds _onTimeout isn't built yet; pass clearTimeout only what setTimeout or setInterval returned, or undefined");
 globalThis.clearTimeout(value);
};
`

// fs.watch's FSWatcher stand-in: Node's watcher behind an object whose close and on are own
// closures in the closure calling convention, as native's shape holds them, given a prototype that
// isn't Object's so a run-time key read stops on it as native's host shape does. One adapter per
// listener keeps its identity, as watchFile's does, and hands it Node's own arguments. recursive,
// and on through a view with another event or after close, stop by name, as native's do; the
// direct on("error"), which lowering recognized, is Node's own after close too.
const nodeWatchRuntime = `const adamicFSWatchListeners = new WeakMap();
const adamicFSWatchListener = callback => {
 if (!adamicFSWatchListeners.has(callback)) {
  adamicFSWatchListeners.set(callback, (...values) => adamicCall(callback, values));
 }
 return adamicFSWatchListeners.get(callback);
};
const adamicFSWatchOns = new WeakMap();
class AdamicFSWatcher {
 constructor(watcher) {
  let closed = false;
  const on = callback => { watcher.on('error', adamicFSWatchListener(callback)); return this; };
  this.close = {code: () => { closed = true; watcher.close(); }};
  this.on = {code: (closure, values) => {
   if (values[0] !== 'error') panic("NotYet: FSWatcher.on with an event other than 'error'");
   if (closed) panic('NotYet: FSWatcher.on through a structural view after close');
   return on(values[1]);
  }};
  adamicFSWatchOns.set(this, on);
 }
}
const adamicFSWatch = (path, persistent, recursive, callback) => {
 if (recursive) panic('NotYet: fs.watch with recursive: true');
 return new AdamicFSWatcher(adamicNodeFSFile.watch(path, {persistent}, adamicFSWatchListener(callback)));
};
const adamicFSWatchOn = (watcher, callback) => adamicFSWatchOns.get(watcher)(callback);
`
