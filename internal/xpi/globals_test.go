package xpi

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func timeoutCtx(t *testing.T, d time.Duration) (context.Context, context.CancelFunc) {
	t.Helper()
	return context.WithTimeout(context.Background(), d)
}

func evalAny(t *testing.T, p *Plugin, code string) any {
	t.Helper()
	ctx, cancel := timeoutCtx(t, 3*time.Second)
	defer cancel()
	v, err := p.postValue(ctx, func() (any, error) {
		r, err := p.rt.RunString(code)
		if err != nil {
			return nil, err
		}
		return r.Export(), nil
	})
	if err != nil {
		t.Fatalf("eval %q: %v", code, err)
	}
	return v
}

func TestGlobalsLoad(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `typeof URL + "," + typeof URLSearchParams + "," + typeof Intl.Segmenter +
		"," + typeof TextEncoder + "," + typeof TextDecoder + "," + typeof atob + "," + typeof btoa +
		"," + typeof AbortController + "," + typeof EventTarget + "," + typeof structuredClone +
		"," + typeof queueMicrotask + "," + typeof setInterval + "," + typeof requestAnimationFrame +
		"," + typeof crypto + "," + typeof performance + "," + typeof self + "," + typeof WeakRef +
		"," + typeof FinalizationRegistry + "," + typeof Temporal.Now.instant`)
	want := "function,function,function,function,function,function,function,function,function,function,function,function,function,object,object,object,function,function,function"
	if got != want {
		t.Fatalf("globals = %s\nwant      %s", got, want)
	}
}

func TestURLAbsolute(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var u = new URL("https://user:pw@example.com:8443/a/b.html?x=1&y=2#frag");
		return [u.href, u.protocol, u.host, u.hostname, u.port, u.pathname, u.search, u.hash,
			u.origin, u.username, u.password, u.searchParams.get("y"), String(u)].join("|");
	})()`)
	want := "https://user:pw@example.com:8443/a/b.html?x=1&y=2#frag|https:|example.com:8443|example.com|8443|/a/b.html|?x=1&y=2|#frag|https://example.com:8443|user|pw|2|https://user:pw@example.com:8443/a/b.html?x=1&y=2#frag"
	if got != want {
		t.Fatalf("url = %s\nwant  %s", got, want)
	}
}

func TestURLRelativeAndInvalid(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var a = new URL("../c/d?q=1", "https://example.com/a/b/index.html");
		var b = new URL("/root", "https://example.com/a/b");
		var c = new URL("//cdn.example.com/lib.js", "https://example.com/a");
		var d = new URL("page.html", "https://example.com/a/b/");
		var e = "no-error";
		try { new URL("not a url"); } catch (err) { e = err.name; }
		var f = "no-error";
		try { new URL("/x"); } catch (err) { f = err.name; }
		return [a.href, b.href, c.href, d.href, e, f].join("|");
	})()`)
	want := "https://example.com/a/c/d?q=1|https://example.com/root|https://cdn.example.com/lib.js|https://example.com/a/b/page.html|TypeError|TypeError"
	if got != want {
		t.Fatalf("url = %s\nwant  %s", got, want)
	}
}

func TestURLSearchParams(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var q = new URLSearchParams("a=1&b=hello+world&a=3&c=%E4%B8%AD");
		var out = [q.get("a"), q.getAll("a").length, q.get("b"), q.get("c"), q.has("zzz")].join("|");
		q.append("d", "x y");
		q.set("a", "9");
		q.delete("c");
		q.sort();
		out += "/" + q.toString();
		var u = new URL("https://example.com/p");
		u.searchParams.set("lang", "zh-CN");
		out += "/" + u.href + "/" + u.search;
		var pairs = [];
		q.forEach(function (v, k) { pairs.push(k + "=" + v); });
		out += "/" + pairs.join(",");
		return out;
	})()`)
	want := "1|2|hello world|中|false/a=9&b=hello+world&d=x+y/https://example.com/p?lang=zh-CN/?lang=zh-CN/a=9,b=hello world,d=x y"
	if got != want {
		t.Fatalf("params = %s\nwant   %s", got, want)
	}
}

func TestSegmenter(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var seg = new Intl.Segmenter(undefined, { granularity: "word" });
		var parts = [];
		for (var s of seg.segment("中文 test 42, ok")) {
			parts.push(s.segment + ":" + s.isWordLike + ":" + s.index);
		}
		var g = new Intl.Segmenter("zh-CN", { granularity: "grapheme" });
		var chars = [];
		for (var c of g.segment("中文a")) chars.push(c.segment);
		var sent = new Intl.Segmenter("zh-CN", { granularity: "sentence" });
		var sents = [];
		for (var x of sent.segment("你好。世界！ok")) sents.push(x.segment);
		return parts.join("|") + "/" + chars.join("+") + "/" + sents.join("~");
	})()`)
	want := "中:true:0|文:true:1| :false:2|test:true:3| :false:7|42:true:8|,:false:10| :false:11|ok:true:12/中+文+a/你好。~世界！~ok"
	if got != want {
		t.Fatalf("segmenter = %s\nwant      %s", got, want)
	}
}

func TestIntlFormatters(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var d = new Date(2026, 10, 9, 18, 7, 41);
		var dtf = new Intl.DateTimeFormat("zh-CN");
		var dtfParts = [];
		for (var part of dtf.formatToParts(d)) dtfParts.push(part.type);
		var num = new Intl.NumberFormat("zh-CN", { minimumFractionDigits: 2 });
		var pct = new Intl.NumberFormat("en-US", { style: "percent" });
		var cur = new Intl.NumberFormat("zh-CN", { style: "currency", currency: "CNY" });
		var col = new Intl.Collator("zh-CN", { numeric: true });
		var list = new Intl.ListFormat("zh-CN", { type: "conjunction" });
		var dn = new Intl.DisplayNames("zh-CN", { type: "region" });
		var loc = new Intl.Locale("zh-Hans-CN");
		return [dtf.format(d), dtfParts.join(","), dtf.resolvedOptions().locale,
			num.format(1234567.891), pct.format(0.256), cur.format(12.5),
			col.compare("a2", "a10"), col.compare("b", "a"), list.format(["甲", "乙", "丙"]),
			dn.of("US"), loc.language + "-" + loc.script + "-" + loc.region,
			new Intl.PluralRules("en").select(1), new Intl.PluralRules("zh-CN").select(2),
			num.resolvedOptions().maximumFractionDigits, col.resolvedOptions().sensitivity,
			list.resolvedOptions().type, dn.resolvedOptions().type, loc.resolvedOptions().locale,
			Intl.getCanonicalLocales("zh-cn")[0]].join("|");
	})()`)
	want := "2026/11/9|year,literal,month,literal,day|zh-CN|1,234,567.891|26%|¥12.50|-1|1|甲、乙和丙|美国|zh-Hans-CN|one|other|3|variant|conjunction|region|zh-Hans-CN|zh-CN"
	if got != want {
		t.Fatalf("intl = %s\nwant  %s", got, want)
	}
}

func TestTemporalNow(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var now = Temporal.Now.instant();
		var z = Temporal.Now.zonedDateTimeISO("Asia/Shanghai");
		var out = [
			typeof now.epochMilliseconds === "number" && Math.abs(now.epochMilliseconds - Date.now()) < 5000,
			typeof now.toString() === "string" && now.toString().indexOf("T") > 0,
			z.year > 2000,
			z.month >= 1 && z.month <= 12,
			z.hour >= 0 && z.hour <= 23,
			typeof z.toInstant().epochMilliseconds === "number",
			z.epochMilliseconds > 0,
		];
		return out.every(Boolean) + ":" + Temporal.Instant.from("2026-11-09T10:07:41Z").epochMilliseconds;
	})()`)
	want := fmt.Sprintf("true:%d", time.Date(2026, 11, 9, 10, 7, 41, 0, time.UTC).UnixMilli())
	if got != want {
		t.Fatalf("temporal = %s, want %s", got, want)
	}
}

func TestTextCodec(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var enc = new TextEncoder();
		var bytes = enc.encode("中a🙂");
		var dec = new TextDecoder();
		var round = dec.decode(bytes);
		var arr = [];
		for (var i = 0; i < bytes.length; i++) arr.push(bytes[i]);
		return [enc.encoding, arr.join(","), round, dec.decode(new Uint8Array([0xef,0xbb,0xbf,0x41])),
			dec.decode()].join("|");
	})()`)
	want := "utf-8|228,184,173,97,240,159,153,130|中a🙂|A|"
	if got != want {
		t.Fatalf("codec = %s\nwant  %s", got, want)
	}
}

func TestBase64(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `btoa("abc") + "|" + atob("YWJj") + "|" + atob(btoa("abcABC"))`)
	if got != "YWJj|abc|abcABC" {
		t.Fatalf("base64 = %s", got)
	}
}

func TestAbortControllerFiresEvent(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var c = new AbortController();
		var hits = [];
		c.signal.addEventListener("abort", function (ev) {
			hits.push(ev.type + ":" + (ev.target === c.signal) + ":" + c.signal.aborted);
		});
		c.signal.onabort = function () { hits.push("onabort"); };
		c.abort();
		c.abort();
		var timedOut = new AbortController();
		AbortSignal.timeout(5).addEventListener("abort", function () { timedOut.abort(); });
		globalThis.abortHits = hits.join("|");
		return String(hits.length);
	})()`)
	if got != "2" {
		t.Fatalf("abort hits = %s, want 2", got)
	}
	waitGlobal(t, p, "timedOut", "undefined")
	if v := evalString(t, p, `globalThis.abortHits`); v != "abort:true:true|onabort" {
		t.Fatalf("abort events = %s", v)
	}
}

func TestEventTargetDispatch(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var t = new EventTarget();
		var order = [];
		var handler = function (ev) { order.push("a:" + ev.detail); };
		t.addEventListener("ping", handler);
		t.addEventListener("ping", function () { order.push("once"); }, { once: true });
		t.dispatchEvent(new CustomEvent("ping", { detail: 7 }));
		t.removeEventListener("ping", handler);
		t.dispatchEvent(new CustomEvent("ping", { detail: 8 }));
		return order.join("|");
	})()`)
	if got != "a:7|once" {
		t.Fatalf("events = %s, want a:7|once", got)
	}
}

func TestStructuredClone(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var src = { a: 1, b: [1, 2], c: new Date(1000), d: { e: "x" } };
		src.self = src;
		var copy = structuredClone(src);
		var threw = "no";
		try { structuredClone({ f: function () {} }); } catch (e) { threw = e.name; }
		return [copy.a, copy.b.length, copy.c.getTime(), copy.d.e, copy.self === copy, threw].join("|");
	})()`)
	if got != "1|2|1000|x|true|DataCloneError" {
		t.Fatalf("clone = %s", got)
	}
}

func waitTicks(t *testing.T, p *Plugin, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	last := 0
	for time.Now().Before(deadline) {
		n, err := strconv.Atoi(evalString(t, p, "String(globalThis.ticks)"))
		if err == nil {
			last = n
			if n >= want {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("ticks = %d, want at least %d", last, want)
}

func TestSetIntervalRepeatsAndClears(t *testing.T) {
	p := startLoopPlugin(t)
	evalString(t, p, `(function () {
		globalThis.ticks = 0;
		globalThis.timerId = setInterval(function () { globalThis.ticks++; }, 5);
		return "ok";
	})()`)
	waitTicks(t, p, 3)
	evalString(t, p, `clearInterval(globalThis.timerId); globalThis.afterClear = 0;`)
	time.Sleep(30 * time.Millisecond)
	evalString(t, p, `globalThis.afterClear = globalThis.ticks;`)
	first := evalString(t, p, `String(globalThis.afterClear)`)
	time.Sleep(40 * time.Millisecond)
	second := evalString(t, p, `String(globalThis.ticks)`)
	evalString(t, p, `globalThis.cleared = String(globalThis.ticks === Number("`+first+`"))`)
	if first != second {
		t.Fatalf("interval kept firing: %s -> %s", first, second)
	}
	waitGlobal(t, p, "cleared", "true")
}

func TestQueueMicrotaskAndAnimationFrame(t *testing.T) {
	p := startLoopPlugin(t)
	evalString(t, p, `queueMicrotask(function () { globalThis.micro = "done"; }); "ok"`)
	waitGlobal(t, p, "micro", "done")
	evalString(t, p, `globalThis.frame = 0; requestAnimationFrame(function (ts) {
		globalThis.frame = typeof ts === "number" ? 1 : 0;
	}); "ok"`)
	waitGlobal(t, p, "frame", "1")
}

func TestCryptoAndPerformance(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var a = new Uint8Array(8);
		var same = crypto.getRandomValues(a) === a;
		var nonzero = false;
		for (var i = 0; i < a.length; i++) if (a[i] !== 0) nonzero = true;
		var r = new Uint32Array(2);
		crypto.getRandomValues(r);
		var uuid = crypto.randomUUID();
		return [same, nonzero, r[0] !== r[1], /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(uuid),
			performance.now() >= 0].join("|");
	})()`)
	if got != "true|true|true|true|true" {
		t.Fatalf("crypto = %s", got)
	}
}

func TestWeakRefAndRegistry(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var obj = { v: 1 };
		var ref = new WeakRef(obj);
		var reg = new FinalizationRegistry(function () {});
		reg.register(obj, "tag");
		reg.unregister(obj);
		return String(ref.deref() === obj);
	})()`)
	if got != "true" {
		t.Fatalf("weakref = %s", got)
	}
}

func TestSelfIsGlobal(t *testing.T) {
	p := startLoopPlugin(t)
	if got := evalString(t, p, `String(self === globalThis)`); got != "true" {
		t.Fatalf("self = %s", got)
	}
}

func TestGlobalsDoNotClobberExisting(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		globalThis.URL = function Sentinel() {};
		return typeof globalThis.URL;
	})()`)
	if got != "function" {
		t.Fatalf("URL = %s", got)
	}
}

func openXpi(t *testing.T, name string, lib Library) *Plugin {
	t.Helper()
	p, err := Open(filepath.Join(xpiDir(t), name, "plugin.xpi"), lib, filepath.Join(t.TempDir(), "prefs.json"))
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	t.Cleanup(p.Close)
	return p
}

func TestRealPluginsStartup(t *testing.T) {
	names := []string{
		"linter",
		"markdb-connect",
		"pdf2zh",
		"translate",
		"jasminum",
		"attanger",
		"notero",
		"reading-list",
		"shortdoi",
		"greenfrog",
		"actions-tags",
	}
	lib := newMemLibrary(&ItemData{
		ID:        1,
		Key:       "AAAA1111",
		LibraryID: 1,
		ItemType:  "journalArticle",
		Fields: map[string]string{
			"title":            "A paper",
			"DOI":              "10.1000/xyz123",
			"publicationTitle": "Journal of Tests",
			"date":             "2020-01-01",
		},
	})
	for _, name := range names {
		name := name
		t.Run(name, func(t *testing.T) {
			p := openXpi(t, name, lib)
			ctx, cancel := startupCtx(t)
			defer cancel()
			if err := p.Startup(ctx); err != nil {
				t.Fatalf("startup: %v\nmissing: %v\nlogs: %v", err, p.Missing(), lastLogs(p, 10))
			}
			t.Logf("registrations: %+v", p.Registrations())
			t.Logf("missing: %v", p.Missing())
			t.Logf("logs: %v", lastLogs(p, 8))
		})
	}
}

func lastLogs(p *Plugin, n int) []string {
	logs := p.Logs()
	if len(logs) > n {
		logs = logs[len(logs)-n:]
	}
	return logs
}

func TestConcurrentCallerModule(t *testing.T) {
	p := startLoopPlugin(t)
	evalString(t, p, `(function () {
		var C = ChromeUtils.importESModule("resource://zotero/concurrentCaller.mjs").ConcurrentCaller;
		globalThis.ccRan = 0;
		globalThis.ccErr = 0;
		var caller = new C({
			numConcurrent: 2,
			onError: function () { globalThis.ccErr++; }
		});
		for (var i = 0; i < 5; i++) {
			caller.start(function () { globalThis.ccRan++; });
		}
		caller.start(function () { throw new Error("boom"); }).catch(function () {});
		caller.wait().then(function () {
			globalThis.ccDone = globalThis.ccRan + ":" + globalThis.ccErr;
		});
		return "ok";
	})()`)
	waitGlobal(t, p, "ccDone", "5:1")
}

func TestUtilitiesPure(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var U = Zotero.Utilities;
		return [
			U.cleanDOI("doi: 10.1000/xyz "),
			U.cleanDOI("https://doi.org/10.1000/xyz"),
			U.cleanDOI("no doi here"),
			U.trimInternal("  a \n b  "),
			U.capitalizeTitle("the quick brown fox and the lazy dog"),
			U.htmlSpecialChars("<a> & \"b\"") ,
			U.unescapeHTML("&lt;a&gt; &amp; &quot;b&quot; &#39;c&#39;"),
			U.parseURL("https://example.com/a/b?x=1#h").path,
			U.parseURL("https://example.com/a/b?x=1#h").query,
			U.removeDiacritics("Café naïve"),
			U.capitalize("item"),
			U.sentenceCase("THE QUICK FOX"),
		].join("|");
	})()`)
	want := "10.1000/xyz|10.1000/xyz||a b|The Quick Brown Fox and the Lazy Dog|&lt;a&gt; &amp; &quot;b&quot;|<a> & \"b\" 'c'|/a/b|x=1|Cafe naive|Item|The quick fox"
	if got != want {
		t.Fatalf("utilities = %s\nwant      %s", got, want)
	}
}

func TestChromeLayer(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		var out = [];
		out.push(String(ChromeUtils.getGlobalForObject({}) === globalThis));
		out.push(String(Components.utils.getGlobalForObject({}) === globalThis));
		out.push(String(Cu.getGlobalForObject({}) === globalThis));
		var zoteroMod = ChromeUtils.importESModule("chrome://zotero/content/zotero.mjs");
		out.push(String(zoteroMod.Zotero && zoteroMod.Zotero.Items ? "zotero" : "bad"));
		var jsMod = ChromeUtils.import("resource://gre/modules/Services.jsm");
		out.push(String(jsMod.Services === Services));
		var cc = ChromeUtils.importESModule("resource://zotero/concurrentCaller.mjs");
		out.push(typeof cc.ConcurrentCaller);
		var consoleMod = ChromeUtils.importESModule("resource://gre/modules/Console.sys.mjs");
		out.push(typeof consoleMod.ConsoleAPI);
		var unknown = ChromeUtils.importESModule("resource://unknown/module.sys.mjs");
		out.push(typeof unknown);
		out.push(Zotero.locale, String(Zotero.isMac), String(Zotero.isWin), String(Zotero.isLinux));
		out.push(String(Zotero.ItemTreeManager.isCustomColumn("nope")));
		return out.join("|");
	})()`)
	want := "true|true|true|zotero|true|function|function|object|zh-CN|true|false|false|false"
	if got != want {
		t.Fatalf("chrome = %s\nwant   %s", got, want)
	}
	if miss := p.Missing(); !containsString(miss, "importESModule:resource://unknown/module.sys.mjs") {
		t.Fatalf("missing list = %v", miss)
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}
