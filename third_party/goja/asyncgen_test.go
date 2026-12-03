package goja

import "testing"

func testAsyncGen(t *testing.T, src, want string) {
	t.Helper()
	testAsyncFunc(src, asciiString(want), t)
}

func TestAsyncGenDeclarationBasic(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield 1; yield 2; return 3; }
var it = g();
var r = [await it.next(), await it.next(), await it.next(), await it.next()];
return JSON.stringify(r);
`, "[{\"value\":1,\"done\":false},{\"value\":2,\"done\":false},{\"value\":3,\"done\":true},{\"done\":true}]")
}

func TestAsyncGenExpressionAnonymousAndNamed(t *testing.T) {
	testAsyncGen(t, `
var f = async function* () { yield 'a'; };
var h = async function* named() { yield typeof named; };
var r = [(await f().next()).value, (await h().next()).value, f.name, h.name];
return JSON.stringify(r);
`, "[\"a\",\"function\",\"f\",\"named\"]")
}

func TestAsyncGenObjectMethods(t *testing.T) {
	testAsyncGen(t, `
var o = { v: 7, async *m() { yield this.v; }, async *['c' + 1]() { yield 'computed'; }, async *[Symbol.iterator]() {} };
var r = [(await o.m().next()).value, (await o.c1().next()).value, o.m.name, o.c1.name];
return JSON.stringify(r);
`, "[7,\"computed\",\"m\",\"c1\"]")
}

func TestAsyncGenClassMethods(t *testing.T) {
	testAsyncGen(t, `
class C {
  constructor() { this.v = 'inst'; }
  async *m() { yield this.v; }
  static async *s() { yield 'static'; }
  static async *['k' + 1]() { yield 'computed'; }
  async *#p() { yield 'private'; }
  async *callPrivate() { yield* this.#p(); }
  static async *#sp() { yield 'staticPrivate'; }
  static async *callSp() { yield* C.#sp(); }
}
var c = new C();
var r = [
  (await c.m().next()).value,
  (await C.s().next()).value,
  (await C.k1().next()).value,
  (await c.callPrivate().next()).value,
  (await C.callSp().next()).value,
  Object.getPrototypeOf(c.m) === Object.getPrototypeOf(async function*(){}),
  C.prototype.hasOwnProperty('m'), C.hasOwnProperty('s'),
  c.m.hasOwnProperty('prototype')
];
return JSON.stringify(r);
`, "[\"inst\",\"static\",\"computed\",\"private\",\"staticPrivate\",true,true,true,true]")
}

func TestAsyncGenClassSuperHomeObject(t *testing.T) {
	testAsyncGen(t, `
class B { async *base() { yield 'base'; } }
class D extends B { async *base() { yield* super.base(); yield 'derived'; } }
var out = [];
for await (var x of new D().base()) out.push(x);
var o = { __proto__: { async *m() { yield 'proto'; } }, async *m() { yield* super.m(); } };
for await (var y of o.m()) out.push(y);
return JSON.stringify(out);
`, "[\"base\",\"derived\",\"proto\"]")
}

func TestAsyncGenPrototypeChain(t *testing.T) {
	testAsyncGen(t, `
var AsyncGeneratorFunction = Object.getPrototypeOf(async function* () {}).constructor;
var AGFProto = AsyncGeneratorFunction.prototype;
var AGProto = AGFProto.prototype;
var AsyncIteratorProto = Object.getPrototypeOf(AGProto);
async function* g() {}
var it = g();
var d = function (o, k) { var x = Object.getOwnPropertyDescriptor(o, k); return x && [!!x.writable, !!x.enumerable, !!x.configurable]; };
var r = [
  Object.getPrototypeOf(g) === AGFProto,
  Object.getPrototypeOf(AGFProto) === Function.prototype,
  Object.getPrototypeOf(AsyncGeneratorFunction) === Function,
  AGFProto.constructor === AsyncGeneratorFunction,
  AGProto.constructor === AGFProto,
  Object.getPrototypeOf(it) === g.prototype,
  Object.getPrototypeOf(g.prototype) === AGProto,
  g.prototype.hasOwnProperty('constructor'),
  d(g, 'prototype'),
  d(AGFProto, 'prototype'), d(AGFProto, 'constructor'),
  d(AGProto, 'constructor'), d(AGProto, 'next'), d(AGProto, 'return'), d(AGProto, 'throw'),
  d(AGProto, Symbol.toStringTag),
  d(AsyncGeneratorFunction, 'prototype'),
  AGProto[Symbol.toStringTag], AGFProto[Symbol.toStringTag],
  Object.prototype.toString.call(it), Object.prototype.toString.call(g),
  AsyncGeneratorFunction.name, AsyncGeneratorFunction.length,
  AGProto.next.length, AGProto.return.length, AGProto.throw.length,
  AGProto.next.name, AGProto.return.name, AGProto.throw.name,
  typeof AsyncIteratorProto[Symbol.asyncIterator],
  AsyncIteratorProto[Symbol.asyncIterator].name,
  d(AsyncIteratorProto, Symbol.asyncIterator),
  Object.getPrototypeOf(AsyncIteratorProto) === Object.prototype,
  it[Symbol.asyncIterator]() === it,
  it instanceof g, typeof g,
  Object.getPrototypeOf(async function* () {}) === AGFProto,
  Object.getPrototypeOf(Object.getPrototypeOf(async function () {})) === Function.prototype,
  AGFProto !== Object.getPrototypeOf(async function () {}),
  Object.getPrototypeOf(async function* () {}) !== Object.getPrototypeOf(function* () {})
];
return JSON.stringify(r);
`, "[true,true,true,true,true,true,true,false,[true,false,false],[false,false,true],[false,false,true],[false,false,true],[true,false,true],[true,false,true],[true,false,true],[false,false,true],[false,false,false],\"AsyncGenerator\",\"AsyncGeneratorFunction\",\"[object AsyncGenerator]\",\"[object AsyncGeneratorFunction]\",\"AsyncGeneratorFunction\",1,1,1,1,\"next\",\"return\",\"throw\",\"function\",\"[Symbol.asyncIterator]\",[true,false,true],true,true,true,\"function\",true,true,true,true]")
}

func TestAsyncGenNotConstructible(t *testing.T) {
	testAsyncGen(t, `
async function* g() {}
var o = { async *m() {} };
var errs = [];
try { new g(); } catch (e) { errs.push(e.constructor.name); }
try { new o.m(); } catch (e) { errs.push(e.constructor.name); }
return JSON.stringify(errs);
`, "[\"TypeError\",\"TypeError\"]")
}

func TestAsyncGenCustomPrototype(t *testing.T) {
	testAsyncGen(t, `
async function* g() {}
var p = { tag: 'custom' };
g.prototype = p;
var it = g();
var a = Object.getPrototypeOf(it) === p;
g.prototype = null;
var AGProto = Object.getPrototypeOf(Object.getPrototypeOf(async function* () {})).prototype;
var b = Object.getPrototypeOf(g()) === AGProto;
return JSON.stringify([a, b]);
`, "[true,false]")
}

func TestAsyncGenAsyncGeneratorFunctionConstructor(t *testing.T) {
	testAsyncGen(t, `
var AGF = Object.getPrototypeOf(async function* () {}).constructor;
var f = new AGF('a', 'b', 'yield a; yield await b; return a + b;');
var g = AGF('x', 'yield x * 2');
var out = [];
for await (var v of f(1, Promise.resolve(2))) out.push(v);
var it = f(3, 4);
out.push((await g(21).next()).value);
out.push(Object.getPrototypeOf(f) === AGF.prototype, f.name, f.length, g.length);
out.push(String(f).indexOf('async function* anonymous') === 0);
return JSON.stringify(out);
`, "[1,2,42,true,\"anonymous\",2,1,true]")
}

func TestAsyncGenMethodsReturnPromises(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield 1; }
var it = g();
var r = [it.next() instanceof Promise, it.return(1) instanceof Promise, it.throw(new Error('x')).catch(function () {}) instanceof Promise, it.next() instanceof Promise];
return JSON.stringify(r);
`, "[true,true,true,true]")
}

func TestAsyncGenIncompatibleReceiver(t *testing.T) {
	testAsyncGen(t, `
var AGProto = Object.getPrototypeOf(async function* () {}).prototype;
function* sync() {}
var out = [];
for (var m of ['next', 'return', 'throw']) {
  for (var recv of [{}, undefined, 1, sync(), AGProto]) {
    var p = AGProto[m].call(recv, 1);
    var isP = p instanceof Promise;
    try { await p; out.push('resolved'); } catch (e) { out.push(isP + ':' + e.constructor.name); }
  }
}
return JSON.stringify(out);
`, "[\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\",\"true:TypeError\"]")
}

func TestAsyncGenQueueThreeNextsNotAwaited(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  log.push('start');
  var a = yield 1; log.push('a=' + a);
  var b = yield 2; log.push('b=' + b);
  var c = yield 3; log.push('c=' + c);
  return 'end';
}
var it = g();
var p1 = it.next('ignored'), p2 = it.next('x'), p3 = it.next('y'), p4 = it.next('z'), p5 = it.next('after');
log.push('sync-done');
p1.then(function (v) { log.push('p1:' + JSON.stringify(v)); });
p2.then(function (v) { log.push('p2:' + JSON.stringify(v)); });
p3.then(function (v) { log.push('p3:' + JSON.stringify(v)); });
p4.then(function (v) { log.push('p4:' + JSON.stringify(v)); });
p5.then(function (v) { log.push('p5:' + JSON.stringify(v)); });
await Promise.all([p1, p2, p3, p4, p5]);
return JSON.stringify(log);
`, "[\"start\",\"sync-done\",\"a=x\",\"p1:{\\\"value\\\":1,\\\"done\\\":false}\",\"b=y\",\"p2:{\\\"value\\\":2,\\\"done\\\":false}\",\"c=z\",\"p3:{\\\"value\\\":3,\\\"done\\\":false}\",\"p4:{\\\"value\\\":\\\"end\\\",\\\"done\\\":true}\",\"p5:{\\\"done\\\":true}\"]")
}

func TestAsyncGenQueueMixedRequests(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try {
    log.push('s');
    yield 1;
    log.push('after1');
    yield 2;
    log.push('after2');
  } catch (e) {
    log.push('caught:' + e);
    yield 'recovered';
  } finally {
    log.push('finally');
  }
  return 'done';
}
var it = g();
var ps = [it.next(), it.throw('boom'), it.next(), it.return('R'), it.next(), it.throw('late')];
var out = [];
for (var i = 0; i < ps.length; i++) {
  try { out.push(JSON.stringify(await ps[i])); } catch (e) { out.push('rej:' + e); }
}
return JSON.stringify([out, log]);
`, "[[\"{\\\"value\\\":1,\\\"done\\\":false}\",\"{\\\"value\\\":\\\"recovered\\\",\\\"done\\\":false}\",\"{\\\"value\\\":\\\"done\\\",\\\"done\\\":true}\",\"{\\\"value\\\":\\\"R\\\",\\\"done\\\":true}\",\"{\\\"done\\\":true}\",\"rej:late\"],[\"s\",\"caught:boom\",\"finally\"]]")
}

func TestAsyncGenQueueSelfCallInsideBody(t *testing.T) {
	testAsyncGen(t, `
var log = [];
var it;
async function* g() {
  var p = it.next();
  log.push('queued');
  yield 'first';
  log.push('resumed');
  yield 'second';
  p.then(function (v) { log.push('inner:' + JSON.stringify(v)); });
}
it = g();
var a = await it.next();
var b = await it.next();
var c = await it.next();
return JSON.stringify([a, b, c, log]);
`, "[{\"value\":\"first\",\"done\":false},{\"done\":true},{\"done\":true},[\"queued\",\"resumed\",\"inner:{\\\"value\\\":\\\"second\\\",\\\"done\\\":false}\"]]")
}

func TestAsyncGenManyQueuedNexts(t *testing.T) {
	testAsyncGen(t, `
async function* g() { for (var i = 0; i < 2000; i++) yield i; }
var it = g();
var ps = [];
for (var i = 0; i < 2100; i++) ps.push(it.next());
var rs = await Promise.all(ps);
var sum = 0, done = 0;
for (var r of rs) { if (r.done) done++; else sum += r.value; }
return JSON.stringify([sum, done, rs[0].value, rs[1999].value, rs[2000].done]);
`, "[1999000,100,0,1999,true]")
}

func TestAsyncGenAwaitInBody(t *testing.T) {
	testAsyncGen(t, `
async function* g() {
  var a = await Promise.resolve(10);
  var b = await new Promise(function (res) { res(5); });
  yield a + b;
  var c = await 7;
  return c;
}
var it = g();
return JSON.stringify([await it.next(), await it.next(), await it.next()]);
`, "[{\"value\":15,\"done\":false},{\"value\":7,\"done\":true},{\"done\":true}]")
}

func TestAsyncGenAwaitRejectionCaughtInBody(t *testing.T) {
	testAsyncGen(t, `
async function* g() {
  try { await Promise.reject(new Error('nope')); } catch (e) { yield 'caught:' + e.message; }
  await Promise.reject(new Error('fatal'));
  yield 'unreachable';
}
var it = g();
var a = await it.next();
var b; try { await it.next(); } catch (e) { b = 'rejected:' + e.message; }
var c = await it.next();
return JSON.stringify([a, b, c]);
`, "[{\"value\":\"caught:nope\",\"done\":false},\"rejected:fatal\",{\"done\":true}]")
}

func TestAsyncGenYieldAwaitsOperand(t *testing.T) {
	testAsyncGen(t, `
async function* g() {
  var x = yield Promise.resolve('p');
  var y = yield { then: function (r) { r('thenable'); } };
  yield undefined;
  yield;
}
var it = g();
var r = [(await it.next()).value, (await it.next()).value, (await it.next()).value, (await it.next()).value];
return JSON.stringify(r.map(function (v) { return v === undefined ? 'undef' : v; }));
`, "[\"p\",\"thenable\",\"undef\",\"undef\"]")
}

func TestAsyncGenYieldRejectedPromiseThrowsIntoBody(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try { yield Promise.reject('r1'); } catch (e) { log.push('caught:' + e); }
  yield 'after';
  yield Promise.reject('r2');
  log.push('unreachable');
}
var it = g();
var a = await it.next();
var b; try { await it.next(); await it.next(); } catch (e) { b = 'rej:' + e; }
var c = await it.next();
return JSON.stringify([a, b, c, log]);
`, "[{\"value\":\"after\",\"done\":false},\"rej:r2\",{\"done\":true},[\"caught:r1\"]]")
}

func TestAsyncGenAwaitYieldAlternateOrdering(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  log.push('g1');
  await null; log.push('g2');
  yield 'a'; log.push('g3');
  await null; log.push('g4');
  yield 'b'; log.push('g5');
  await null;
  log.push('g6');
}
var it = g();
var done = (async function () {
  for (var i = 0; i < 4; i++) { var r = await it.next(); log.push('c:' + JSON.stringify(r)); }
})();
Promise.resolve().then(function () { log.push('t1'); }).then(function () { log.push('t2'); }).then(function () { log.push('t3'); }).then(function () { log.push('t4'); }).then(function () { log.push('t5'); }).then(function () { log.push('t6'); }).then(function () { log.push('t7'); });
await done;
await null; await null; await null;
return JSON.stringify(log);
`, "[\"g1\",\"g2\",\"t1\",\"t2\",\"c:{\\\"value\\\":\\\"a\\\",\\\"done\\\":false}\",\"g3\",\"t3\",\"g4\",\"t4\",\"t5\",\"c:{\\\"value\\\":\\\"b\\\",\\\"done\\\":false}\",\"g5\",\"t6\",\"g6\",\"t7\",\"c:{\\\"done\\\":true}\",\"c:{\\\"done\\\":true}\"]")
}

func TestAsyncGenTickOrderThenCallbacks(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { yield 1; }
var it = g();
it.next().then(function () { log.push('n1'); });
Promise.resolve().then(function () { log.push('a'); }).then(function () { log.push('b'); }).then(function () { log.push('c'); }).then(function () { log.push('d'); });
it.next().then(function () { log.push('n2'); });
await new Promise(function (r) { Promise.resolve().then().then().then().then().then().then().then().then(r); });
return JSON.stringify(log);
`, "[\"a\",\"n1\",\"n2\",\"b\",\"c\",\"d\"]")
}

func TestAsyncGenReturnStatementAwaits(t *testing.T) {
	testAsyncGen(t, `
async function* a() { return Promise.resolve('awaited'); }
async function* b() { return { then: function (r) { r('thenable'); } }; }
async function* c() { return Promise.reject('rej'); }
async function* d() { try { return Promise.reject('inner'); } catch (e) { yield 'caught:' + e; return 'ret'; } }
async function* e() { try { return 'x'; } finally { yield 'from-finally'; } }
async function* f() { var fn = () => { return Promise.resolve('arrow'); }; return fn(); }
var out = [];
out.push(await a().next(), await b().next());
try { await c().next(); } catch (x) { out.push('rejected:' + x); }
var it = d(); out.push(await it.next(), await it.next());
it = e(); out.push(await it.next(), await it.next());
var r = await f().next(); out.push(r.value instanceof Promise ? 'promise' : r.value);
return JSON.stringify(out);
`, "[{\"value\":\"awaited\",\"done\":true},{\"value\":\"thenable\",\"done\":true},\"rejected:rej\",{\"value\":\"caught:inner\",\"done\":false},{\"value\":\"ret\",\"done\":true},{\"value\":\"from-finally\",\"done\":false},{\"value\":\"x\",\"done\":true},\"arrow\"]")
}

func TestAsyncGenReturnMethodAtStartAndCompleted(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { log.push('body'); yield 1; }
var it = g();
var r1 = await it.return('early');
var r2 = await it.next();
var r3 = await it.return(Promise.resolve('p'));
var it2 = g();
var r4; try { await it2.return(Promise.reject('bad')); } catch (e) { r4 = 'rej:' + e; }
var r5 = await it2.next();
var r6; try { await it2.return({ get then() { throw 'getter'; } }); } catch (e) { r6 = 'rej:' + e; }
return JSON.stringify([r1, r2, r3, r4, r5, r6, log]);
`, "[{\"value\":\"early\",\"done\":true},{\"done\":true},{\"value\":\"p\",\"done\":true},\"rej:bad\",{\"done\":true},\"rej:getter\",[]]")
}

func TestAsyncGenReturnAtYieldRunsFinally(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try { log.push('try'); yield 1; log.push('unreachable'); }
  finally { log.push('finally'); }
}
var it = g();
await it.next();
var r = await it.return('bye');
var s = await it.next();
return JSON.stringify([r, s, log]);
`, "[{\"value\":\"bye\",\"done\":true},{\"done\":true},[\"try\",\"finally\"]]")
}

func TestAsyncGenReturnAtYieldNestedFinallyOrder(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try {
    try { yield 1; } finally { log.push('inner'); await null; log.push('inner-after-await'); }
  } finally { log.push('outer'); }
}
var it = g();
await it.next();
var r = await it.return('v');
return JSON.stringify([r, log]);
`, "[{\"value\":\"v\",\"done\":true},[\"inner\",\"inner-after-await\",\"outer\"]]")
}

func TestAsyncGenReturnAtYieldFinallyYields(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try { yield 1; } finally { log.push('f1'); yield 'in-finally'; log.push('f2'); }
  log.push('unreachable');
}
var it = g();
await it.next();
var r1 = await it.return('R');
var r2 = await it.next();
var r3 = await it.next();
return JSON.stringify([r1, r2, r3, log]);
`, "[{\"value\":\"in-finally\",\"done\":false},{\"value\":\"R\",\"done\":true},{\"done\":true},[\"f1\",\"f2\"]]")
}

func TestAsyncGenReturnAtYieldFinallyOverrides(t *testing.T) {
	testAsyncGen(t, `
async function* a() { try { yield 1; } finally { return 'override'; } }
async function* b() { try { yield 1; } finally { throw new Error('from-finally'); } }
async function* c() { try { yield 1; } finally { await Promise.reject('await-rej'); } }
var out = [];
var it = a(); await it.next(); out.push(await it.return('orig'));
it = b(); await it.next();
try { await it.return('orig'); } catch (e) { out.push('rej:' + e.message); }
out.push(await it.next());
it = c(); await it.next();
try { await it.return('orig'); } catch (e) { out.push('rej:' + e); }
return JSON.stringify(out);
`, "[{\"value\":\"override\",\"done\":true},\"rej:from-finally\",{\"done\":true},\"rej:await-rej\"]")
}

func TestAsyncGenReturnValueAwaitedAtYield(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try { yield 1; } finally { log.push('fin'); }
}
var it = g(); await it.next();
var r1 = await it.return(Promise.resolve('resolved'));
async function* h() {
  try { yield 1; } catch (e) { log.push('caught:' + e); yield 'recovered'; }
}
it = h(); await it.next();
var r2 = await it.return(Promise.reject('rejected-value'));
var r3 = await it.next();
return JSON.stringify([r1, r2, r3, log]);
`, "[{\"value\":\"resolved\",\"done\":true},{\"value\":\"recovered\",\"done\":false},{\"done\":true},[\"fin\",\"caught:rejected-value\"]]")
}

func TestAsyncGenReturnIntoCatchOnlyTryNotCaught(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  try { yield 1; } catch (e) { log.push('should-not-run'); }
  log.push('unreachable');
}
var it = g(); await it.next();
var r = await it.return('x');
return JSON.stringify([r, log]);
`, "[{\"value\":\"x\",\"done\":true},[]]")
}

func TestAsyncGenThrowAtStart(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { log.push('body'); yield 1; }
var it = g();
var out;
try { await it.throw(new Error('early')); } catch (e) { out = 'rej:' + e.message; }
var after = await it.next();
return JSON.stringify([out, after, log]);
`, "[\"rej:early\",{\"done\":true},[]]")
}

func TestAsyncGenThrowAtYield(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  while (true) {
    try { yield 'y'; } catch (e) { log.push('caught:' + e); yield 'handled:' + e; }
  }
}
var it = g();
var a = await it.next();
var b = await it.throw('t1');
var c = await it.next();
var d = await it.throw('t2');
return JSON.stringify([a, b, c, d, log]);
`, "[{\"value\":\"y\",\"done\":false},{\"value\":\"handled:t1\",\"done\":false},{\"value\":\"y\",\"done\":false},{\"value\":\"handled:t2\",\"done\":false},[\"caught:t1\",\"caught:t2\"]]")
}

func TestAsyncGenThrowUncaughtCompletes(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield 1; yield 2; }
var it = g();
await it.next();
var out = [];
try { await it.throw(new Error('uncaught')); } catch (e) { out.push('rej:' + e.message); }
out.push(await it.next());
try { await it.throw('again'); } catch (e) { out.push('rej:' + e); }
out.push(await it.return('r'));
return JSON.stringify(out);
`, "[\"rej:uncaught\",{\"done\":true},\"rej:again\",{\"value\":\"r\",\"done\":true}]")
}

func TestAsyncGenBodyErrorRejectsAndCompletes(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { yield 1; log.push('before'); throw new Error('body'); }
var it = g();
var a = await it.next();
var b; try { await it.next(); } catch (e) { b = 'rej:' + e.message; }
var c = await it.next();
return JSON.stringify([a, b, c, log]);
`, "[{\"value\":1,\"done\":false},\"rej:body\",{\"done\":true},[\"before\"]]")
}

func TestAsyncGenBodyErrorWithQueuedRequests(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield 1; throw new Error('boom'); }
var it = g();
var ps = [it.next(), it.next(), it.next(), it.return('r'), it.next()];
var out = [];
for (var p of ps) { try { out.push(JSON.stringify(await p)); } catch (e) { out.push('rej:' + e.message); } }
return JSON.stringify(out);
`, "[\"{\\\"value\\\":1,\\\"done\\\":false}\",\"rej:boom\",\"{\\\"done\\\":true}\",\"{\\\"value\\\":\\\"r\\\",\\\"done\\\":true}\",\"{\\\"done\\\":true}\"]")
}

func TestAsyncGenParameterErrorThrowsSynchronously(t *testing.T) {
	testAsyncGen(t, `
function boom() { throw new Error('param'); }
async function* g(a = boom()) { yield a; }
var out = [];
try { g(); out.push('no throw'); } catch (e) { out.push('sync:' + e.message); }
var h = async function* (a, b = a + 1, ...rest) { yield [a, b, rest.length, arguments.length]; };
out.push((await h(1, undefined, 3, 4).next()).value);
return JSON.stringify(out);
`, "[\"sync:param\",[1,2,2,4]]")
}

func TestAsyncGenThisArgumentsClosure(t *testing.T) {
	testAsyncGen(t, `
var counter = 0;
async function* g(a, b) {
  counter++;
  yield [this && this.tag, arguments.length, a, b, typeof counter];
}
var obj = { tag: 'T', g: g };
var r = [(await obj.g(1, 2, 3).next()).value, (await g.call({ tag: 'C' }, 9).next()).value];
return JSON.stringify(r);
`, "[[\"T\",3,1,2,\"number\"],[\"C\",1,9,null,\"number\"]]")
}

func TestAsyncGenArrowAndNestedFunctionsInside(t *testing.T) {
	testAsyncGen(t, `
async function* g() {
  var arrow = () => 5;
  var inner = async () => { await null; return 6; };
  var nested = async function () { return 7; };
  function plain() { return 8; }
  yield [arrow(), await inner(), await nested(), plain()];
  const lazy = async () => { return Promise.resolve('lazy'); };
  return lazy();
}
var it = g();
return JSON.stringify([await it.next(), await it.next()]);
`, "[{\"value\":[5,6,7,8],\"done\":false},{\"value\":\"lazy\",\"done\":true}]")
}

func TestAsyncGenYieldStarAsyncGenerator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* inner() {
  try {
    var a = yield 'i1'; log.push('inner got ' + a);
    var b = yield 'i2'; log.push('inner got ' + b);
    return 'inner-result';
  } finally { log.push('inner-finally'); }
}
async function* outer() {
  var r = yield* inner();
  log.push('outer got ' + r);
  var z = yield 'o1';
  log.push('outer z ' + z);
  return 'outer-result';
}
var it = outer();
var rs = [await it.next('x0'), await it.next('x1'), await it.next('x2'), await it.next('x3'), await it.next('x4')];
return JSON.stringify([rs, log]);
`, "[[{\"value\":\"i1\",\"done\":false},{\"value\":\"i2\",\"done\":false},{\"value\":\"o1\",\"done\":false},{\"value\":\"outer-result\",\"done\":true},{\"done\":true}],[\"inner got x1\",\"inner got x2\",\"inner-finally\",\"outer got inner-result\",\"outer z x3\"]]")
}

func TestAsyncGenYieldStarReturnDelegated(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* inner() {
  try { yield 'i1'; yield 'i2'; } finally { log.push('inner-finally'); }
}
async function* outer() {
  try { yield* inner(); } finally { log.push('outer-finally'); }
}
var it = outer();
var a = await it.next();
var b = await it.return('R');
var c = await it.next();
return JSON.stringify([a, b, c, log]);
`, "[{\"value\":\"i1\",\"done\":false},{\"value\":\"R\",\"done\":true},{\"done\":true},[\"inner-finally\",\"outer-finally\"]]")
}

func TestAsyncGenYieldStarThrowDelegated(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* inner() {
  try { yield 'i1'; } catch (e) { log.push('inner caught ' + e); yield 'i-recovered'; return 'inner-ret'; }
}
async function* outer() {
  var r = yield* inner();
  log.push('outer r=' + r);
  yield 'o-after';
}
var it = outer();
var rs = [await it.next(), await it.throw('T'), await it.next(), await it.next()];
return JSON.stringify([rs, log]);
`, "[[{\"value\":\"i1\",\"done\":false},{\"value\":\"i-recovered\",\"done\":false},{\"value\":\"o-after\",\"done\":false},{\"done\":true}],[\"inner caught T\",\"outer r=inner-ret\"]]")
}

func TestAsyncGenYieldStarSyncIterables(t *testing.T) {
	testAsyncGen(t, `
function* sg() { var x = yield 1; yield 'got:' + x; return 'sync-ret'; }
async function* g() {
  yield* [10, Promise.resolve(20)];
  yield* 'ab';
  var r = yield* sg();
  yield 'r=' + r;
}
var out = [];
var it = g();
var r = await it.next();
while (!r.done) { out.push(r.value); r = await it.next('N'); }
return JSON.stringify(out);
`, "[10,20,\"a\",\"b\",1,\"got:N\",\"r=sync-ret\"]")
}

func TestAsyncGenYieldStarSyncThrowAndReturn(t *testing.T) {
	testAsyncGen(t, `
var log = [];
function mk(withThrow) {
  var i = 0;
  var iter = {
    next: function (v) { log.push('next:' + v); return { value: i++, done: i > 3 }; },
    return: function (v) { log.push('return:' + v); return { value: 'closed', done: true }; }
  };
  if (withThrow) iter.throw = function (e) { log.push('throw:' + e); return { value: 'thrown', done: false }; };
  return { [Symbol.iterator]: function () { return iter; } };
}
async function* g(src) { try { yield* src; } catch (e) { yield 'caught:' + (e instanceof TypeError ? 'TypeError' : e); } }
var it = g(mk(true));
var r1 = [await it.next(), await it.throw('E1'), await it.return('R1')];
it = g(mk(false));
var r2 = [await it.next(), await it.throw('E2')];
return JSON.stringify([r1, r2, log]);
`, "[[{\"value\":0,\"done\":false},{\"value\":\"thrown\",\"done\":false},{\"value\":\"closed\",\"done\":true}],[{\"value\":0,\"done\":false},{\"value\":\"caught:TypeError\",\"done\":false}],[\"next:undefined\",\"throw:E1\",\"return:R1\",\"next:undefined\",\"return:undefined\"]]")
}

func TestAsyncGenYieldStarCustomAsyncIterator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
function iterable() {
  var n = 0;
  return {
    [Symbol.asyncIterator]() { return this; },
    next(v) { log.push('next(' + arguments.length + '):' + v); n++; return Promise.resolve({ value: 'v' + n, done: n > 2 }); },
    return(v) { log.push('return(' + arguments.length + '):' + v); return Promise.resolve({ value: 'rv', done: true }); },
    throw(e) { log.push('throw(' + arguments.length + '):' + e); return Promise.resolve({ value: 'tv', done: false }); }
  };
}
async function* g() { var r = yield* iterable(); yield 'r=' + r; }
var it = g();
var out = [await it.next('a'), await it.next('b'), await it.next('c'), await it.next('d')];
it = g();
await it.next();
out.push(await it.throw('T'));
out.push(await it.return('RR'));
return JSON.stringify([out, log]);
`, "[[{\"value\":\"v1\",\"done\":false},{\"value\":\"v2\",\"done\":false},{\"value\":\"r=v3\",\"done\":false},{\"done\":true},{\"value\":\"tv\",\"done\":false},{\"value\":\"rv\",\"done\":true}],[\"next(1):undefined\",\"next(1):b\",\"next(1):c\",\"next(1):undefined\",\"throw(1):T\",\"return(1):RR\"]]")
}

func TestAsyncGenYieldStarReturnMissingReturnMethod(t *testing.T) {
	testAsyncGen(t, `
var log = [];
var iterable = { [Symbol.asyncIterator]() { return { next() { return Promise.resolve({ value: 1, done: false }); } }; } };
async function* g() { try { yield* iterable; } finally { log.push('fin'); } }
var it = g();
await it.next();
var r = await it.return(Promise.resolve('RV'));
return JSON.stringify([r, log]);
`, "[{\"value\":\"RV\",\"done\":true},[\"fin\"]]")
}

func TestAsyncGenYieldStarThrowMissingClosesIterator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
var iterable = { [Symbol.asyncIterator]() { return {
  next() { return Promise.resolve({ value: 1, done: false }); },
  return() { log.push('closed'); return Promise.resolve({}); }
}; } };
async function* g() { try { yield* iterable; } catch (e) { yield e.constructor.name; } }
var it = g();
await it.next();
var r = await it.throw('x');
return JSON.stringify([r, log]);
`, "[{\"value\":\"TypeError\",\"done\":false},[\"closed\"]]")
}

func TestAsyncGenYieldStarNotIterableAndBadResults(t *testing.T) {
	testAsyncGen(t, `
async function* a() { try { yield* 5; } catch (e) { yield e.constructor.name; } }
async function* b() { try { yield* { [Symbol.asyncIterator]() { return { next() { return 5; } }; } }; } catch (e) { yield e.constructor.name; } }
async function* c() { try { yield* { [Symbol.asyncIterator]() { return { next() { return Promise.reject('nrej'); } }; } }; } catch (e) { yield 'caught:' + e; } }
async function* d() { try { yield* { [Symbol.asyncIterator]() { return {}; } }; } catch (e) { yield e.constructor.name; } }
var out = [];
for (var f of [a, b, c, d]) out.push((await f().next()).value);
return JSON.stringify(out);
`, "[\"TypeError\",\"TypeError\",\"caught:nrej\",\"TypeError\"]")
}

func TestAsyncGenYieldStarRecursive(t *testing.T) {
	testAsyncGen(t, `
async function* walk(n) { if (n > 0) { yield n; yield* walk(n - 1); } }
var out = [];
for await (var x of walk(30)) out.push(x);
return JSON.stringify([out.length, out[0], out[29]]);
`, "[30,30,1]")
}

func TestAsyncGenForAwaitOverAsyncGenerator(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield 1; yield Promise.resolve(2); await null; yield 3; }
var out = [];
for await (var x of g()) out.push(x);
for await (var y of [Promise.resolve('a'), 'b']) out.push(y);
return JSON.stringify(out);
`, "[1,2,3,\"a\",\"b\"]")
}

func TestAsyncGenForAwaitBreakClosesGenerator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { try { yield 1; yield 2; yield 3; } finally { log.push('finally'); await null; log.push('finally-after-await'); } }
for await (var x of g()) { log.push('x' + x); if (x === 2) break; }
log.push('after');
return JSON.stringify(log);
`, "[\"x1\",\"x2\",\"finally\",\"finally-after-await\",\"after\"]")
}

func TestAsyncGenForAwaitThrowInBodyClosesGenerator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { try { yield 1; yield 2; } finally { log.push('finally'); } }
try { for await (var x of g()) { throw new Error('body'); } } catch (e) { log.push('caught:' + e.message); }
return JSON.stringify(log);
`, "[\"finally\",\"caught:body\"]")
}

func TestAsyncGenForAwaitInsideAsyncGeneratorReturnCloses(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* src() { try { yield 'a'; yield 'b'; yield 'c'; } finally { log.push('src-finally'); await null; log.push('src-finally-done'); } }
async function* mid() {
  try {
    for await (var x of src()) { yield x.toUpperCase(); }
  } finally { log.push('mid-finally'); }
}
var it = mid();
var a = await it.next();
var b = await it.return('R');
var c = await it.next();
return JSON.stringify([a, b, c, log]);
`, "[{\"value\":\"A\",\"done\":false},{\"value\":\"R\",\"done\":true},{\"done\":true},[\"src-finally\",\"src-finally-done\",\"mid-finally\"]]")
}

func TestAsyncGenForAwaitInsideAsyncGeneratorThrowCloses(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* src() { try { yield 'a'; yield 'b'; } finally { log.push('src-finally'); } }
async function* mid() {
  try { for await (var x of src()) { yield x; } } catch (e) { log.push('mid-caught:' + e); yield 'recovered'; }
}
var it = mid();
await it.next();
var r = await it.throw('T');
return JSON.stringify([r, log]);
`, "[{\"value\":\"recovered\",\"done\":false},[\"src-finally\",\"mid-caught:T\"]]")
}

func TestAsyncGenForAwaitNestedReturnOrder(t *testing.T) {
	testAsyncGen(t, `
var log = [];
function mk(name) {
  return { [Symbol.asyncIterator]() { var i = 0; return {
    next() { return Promise.resolve({ value: name + i++, done: false }); },
    return() { log.push('close:' + name); return Promise.resolve({}); }
  }; } };
}
async function* g() {
  for await (var a of mk('A')) {
    try {
      for await (var b of mk('B')) { yield a + b; }
    } finally { log.push('try-finally'); }
  }
}
var it = g();
var r = await it.next();
var q = await it.return('x');
return JSON.stringify([r, q, log]);
`, "[{\"value\":\"A0B0\",\"done\":false},{\"value\":\"x\",\"done\":true},[\"close:B\",\"try-finally\",\"close:A\"]]")
}

func TestAsyncGenForAwaitReturnWithoutReturnMethodAndErrors(t *testing.T) {
	testAsyncGen(t, `
var log = [];
var noReturn = { [Symbol.asyncIterator]() { return { next() { return Promise.resolve({ value: 1, done: false }); } }; } };
var badReturn = { [Symbol.asyncIterator]() { return { next() { return Promise.resolve({ value: 1, done: false }); }, return() { return Promise.reject('close-fail'); } }; } };
var nonObjReturn = { [Symbol.asyncIterator]() { return { next() { return Promise.resolve({ value: 1, done: false }); }, return() { return 5; } }; } };
async function* g(src) { for await (var x of src) { yield x; } }
var it = g(noReturn); await it.next();
var out = [await it.return('ok')];
it = g(badReturn); await it.next();
try { await it.return('ignored'); } catch (e) { out.push('rej:' + e); }
it = g(nonObjReturn); await it.next();
try { await it.return('ignored'); } catch (e) { out.push('rej:' + e.constructor.name); }
return JSON.stringify(out);
`, "[{\"value\":\"ok\",\"done\":true},\"rej:close-fail\",\"rej:TypeError\"]")
}

func TestAsyncGenBreakAndContinueInForAwaitInsideAsyncGenerator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  outer: for await (var a of [1, 2, 3]) {
    for await (var b of [10, 20, 30]) {
      if (b === 20) continue outer;
      if (a === 3) break outer;
      yield a * b;
    }
  }
  return 'end';
}
var out = [];
for await (var v of g()) out.push(v);
return JSON.stringify(out);
`, "[10,20]")
}

func TestAsyncGenYieldInExpressionsAndControlFlow(t *testing.T) {
	testAsyncGen(t, `
async function* g() {
  var a = (yield 1) + (yield 2);
  var o = { k: yield 3, [yield 4]: 5 };
  var arr = [yield 6, ...(yield 7)];
  if (yield 8) { yield 'then'; } else { yield 'else'; }
  for (var i = 0; i < 2; i++) yield 'loop' + i;
  switch (yield 9) { case 'case': yield 'matched'; }
  return [a, o, arr];
}
var it = g();
var out = [], inputs = [undefined, 10, 20, 'K', 'key', 'six', 'seven-arr', ['s'], true, 'x', 'y', 'z', 'case', 'q'];
var r, i = 0;
while (!(r = await it.next(inputs[i++])).done) out.push(r.value);
out.push(r.value);
return JSON.stringify(out);
`, "[1,2,3,4,6,7,8,\"then\",\"loop0\",\"loop1\",9,[30,{\"k\":\"K\",\"key\":5},[\"six\",\"s\",\"e\",\"v\",\"e\",\"n\",\"-\",\"a\",\"r\",\"r\"]]]")
}

func TestAsyncGenSyncGeneratorAndAsyncFunctionUnaffected(t *testing.T) {
	testAsyncGen(t, `
function* sg() { var x = yield 1; return x; }
async function af() { await null; return 'af'; }
var s = sg(); s.next();
var out = [s.next('sync').value, await af()];
async function* ag() { yield* sg(); }
var it = ag();
out.push((await it.next()).value, (await it.next('via-ag')).value);
return JSON.stringify(out);
`, "[\"sync\",\"af\",1,null]")
}

func TestAsyncGenFunctionToStringAndLength(t *testing.T) {
	testAsyncGen(t, `
async function* named(a, b, c) { yield 1; }
var o = { async *m(x) {} };
return JSON.stringify([String(named), named.length, named.name, String(o.m), o.m.length, o.m.name]);
`, "[\"async function* named(a, b, c) { yield 1; }\",3,\"named\",\"async *m(x) {}\",1,\"m\"]")
}

func TestAsyncGenPromiseRejectionTrackingNoLeakOnCompletedQueue(t *testing.T) {
	testAsyncGen(t, `
async function* g() { throw new Error('first'); }
var it = g();
var out = [];
var p1 = it.next(), p2 = it.throw('second'), p3 = it.next();
for (var p of [p1, p2, p3]) { try { out.push(JSON.stringify(await p)); } catch (e) { out.push('rej:' + (e.message || e)); } }
return JSON.stringify(out);
`, "[\"rej:first\",\"rej:second\",\"{\\\"done\\\":true}\"]")
}

func TestAsyncGenAwaitingReturnStateQueuesRequests(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() { yield 1; }
var it = g();
await it.next();
await it.next();
var p1 = it.return(new Promise(function (r) { Promise.resolve().then(function () { Promise.resolve().then(function () { r('late'); }); }); }));
var p2 = it.next();
var p3 = it.throw('thr');
var out = [];
p1.then(function (v) { out.push('p1:' + JSON.stringify(v)); });
p2.then(function (v) { out.push('p2:' + JSON.stringify(v)); });
p3.catch(function (v) { out.push('p3:' + v); });
await Promise.allSettled([p1, p2, p3]);
return JSON.stringify(out);
`, "[\"p1:{\\\"value\\\":\\\"late\\\",\\\"done\\\":true}\",\"p2:{\\\"done\\\":true}\",\"p3:thr\"]")
}

func TestAsyncGenGeneratorResumedByNestedAsyncGenerator(t *testing.T) {
	testAsyncGen(t, `
async function* a() { yield 'a1'; yield 'a2'; }
async function* b() {
  var ia = a();
  var x = await ia.next();
  yield x.value;
  var y = await ia.next();
  yield y.value;
  yield (await ia.next()).done;
}
var out = [];
for await (var v of b()) out.push(v);
return JSON.stringify(out);
`, "[\"a1\",\"a2\",true]")
}

func TestAsyncGenDestructuringAndSpreadOfYieldedValues(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield [1, 2]; yield { a: 1, b: 2 }; }
var out = [];
for await (var [x, y] of g()) { out.push(x, y); break; }
for await (var { a } of (async function* () { yield { a: 'A' }; })()) out.push(a);
return JSON.stringify(out);
`, "[1,2,\"A\"]")
}

func TestAsyncGenLabelledAndTryFinallyControlFlowInsideBody(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  for (var i = 0; i < 3; i++) {
    try {
      if (i === 1) continue;
      yield i;
    } finally { log.push('f' + i); }
  }
  try { return 'r'; } finally { log.push('final'); }
}
var out = [];
for await (var v of g()) out.push(v);
return JSON.stringify([out, log]);
`, "[[0,2],[\"f0\",\"f1\",\"f2\",\"final\"]]")
}

func TestAsyncGenReturnThenFinallyWithAwaitInLoop(t *testing.T) {
	testAsyncGen(t, `
var log = [];
async function* g() {
  for (var i = 0; ; i++) {
    try { yield i; } finally { await null; log.push('cleanup' + i); }
  }
}
var it = g();
await it.next(); await it.next();
var r = await it.return('stop');
return JSON.stringify([r, log]);
`, "[{\"value\":\"stop\",\"done\":true},[\"cleanup0\",\"cleanup1\"]]")
}

func TestAsyncGenSyncForOfInsideAsyncGeneratorReturnClosesIterator(t *testing.T) {
	testAsyncGen(t, `
var log = [];
var iterable = { [Symbol.iterator]() { var i = 0; return {
  next() { return { value: i++, done: false }; },
  return() { log.push('sync-close'); return {}; }
}; } };
async function* g() { for (var x of iterable) yield x; }
var it = g();
await it.next();
var r = await it.return('x');
return JSON.stringify([r, log]);
`, "[{\"value\":\"x\",\"done\":true},[\"sync-close\"]]")
}

func TestAsyncGenGetterOnThenDuringResolveDoesNotBreakQueue(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield { get then() { return undefined; } }; yield 2; }
var it = g();
var a = await it.next(), b = await it.next();
return JSON.stringify([typeof a.value, b]);
`, "[\"object\",{\"value\":2,\"done\":false}]")
}

func TestAsyncGenExceptionInsideReactionDoesNotLeak(t *testing.T) {
	testAsyncGen(t, `
async function* g() { yield 1; }
var it = g();
var p = it.next();
var q = it.next();
var r = it.next();
return JSON.stringify([await p, await q, await r]);
`, "[{\"value\":1,\"done\":false},{\"done\":true},{\"done\":true}]")
}

func TestAsyncGenSyntax(t *testing.T) {
	cases := []struct {
		src string
		ok  bool
	}{
		{"async function* g() { var yield; }", false},
		{"async function* g() { var await; }", false},
		{"async function* g(a = yield) {}", false},
		{"async function* g(a = await 1) {}", false},
		{"async function* g() { function f() { yield 1; } }", false},
		{"async function* g() { function f() { await 1; } }", false},
		{"async function* g() { (() => { yield 1; }); }", false},
		{"async function* g() { yield\n* 1 }", false},
		{"async function* g() { yield\n1 }", true},
		{"async function* g() { await yield 1; }", false},
		{"async function* g() { yield await 1; }", true},
		{"async function* g() { yield yield 1; }", true},
		{"async function* g() { yield* yield* g(); }", true},
		{"async function* g() { for await (var x of y) {} }", true},
		{"async function* g() { 'use strict'; }", true},
		{"async function* g(a, a) {}", true},
		{"async function* g() { super.x; }", false},
		{"class C { async *m() { super.x; } }", true},
		{"class C { async *constructor() {} }", false},
		{"class C { static async *prototype() {} }", false},
		{"class C { get async *x() {} }", false},
		{"({ async *get() {} })", true},
		{"({ async * *x() {} })", false},
		{"({ async\n*x() {} })", false},
		{"var o = { async *[1+1]() {} }", true},
		{"async function* yield() {}", true},
		{"(async function* yield() {})", false},
		{"(async function* await() {})", false},
		{"async function* await() {}", true},
		{"async function* g() { new.target; }", true},
		{"async function* g() { return await 1; }", true},
		{"label: async function* g() {}", false},
		{"if (1) async function* g() {}", false},
	}
	for _, c := range cases {
		_, err := Compile("", c.src, false)
		if c.ok && err != nil {
			t.Errorf("%q: unexpected error: %v", c.src, err)
		} else if !c.ok && err == nil {
			t.Errorf("%q: expected a syntax error", c.src)
		}
	}
}
