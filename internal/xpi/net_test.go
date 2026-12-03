package xpi

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func netTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Reply", "yes")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"method":      r.Method,
			"path":        r.URL.Path,
			"query":       r.URL.RawQuery,
			"header":      r.Header.Get("X-Test"),
			"ua":          r.Header.Get("User-Agent"),
			"body":        string(body),
			"contentType": r.Header.Get("Content-Type"),
		})
	})
	mux.HandleFunc("/bin", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write([]byte{0, 1, 2, 255})
	})
	mux.HandleFunc("/status/", func(w http.ResponseWriter, r *http.Request) {
		code, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/status/"))
		w.WriteHeader(code)
		if code != 304 {
			io.WriteString(w, "nope")
		}
	})
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
		}
		io.WriteString(w, "late")
	})
	mux.HandleFunc("/redir", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/echo?from=redir", http.StatusFound)
	})
	mux.HandleFunc("/latin1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Write([]byte{0xe9})
	})
	mux.HandleFunc("/cookie", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("sid"); err == nil {
			w.Header().Set("X-Sid", c.Value)
		} else {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc123", Path: "/"})
			w.Header().Set("X-Sid", "set")
		}
		io.WriteString(w, "ok")
	})
	mux.HandleFunc("/multipart", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			w.WriteHeader(400)
			io.WriteString(w, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"a":     r.FormValue("a"),
			"b":     r.FormValue("b"),
			"ctype": r.Header.Get("Content-Type"),
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func netQuote(s string) string { return strconv.Quote(s) }

func TestZoteroHTTPRequestGET(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/echo?a=1", { headers: { "X-Test": "abc" }, responseType: "json" })
			.then(function (xhr) {
				globalThis.get1 = [xhr.status, xhr.response.method, xhr.response.query, xhr.response.header,
					xhr.response.ua, xhr.responseType, xhr.readyState, xhr.getResponseHeader("X-REPLY"),
					xhr.getResponseHeader("x-reply"), xhr.getAllResponseHeaders().indexOf("x-reply: yes") >= 0].join("|");
			})
			.catch(function (e) { globalThis.get1 = "err:" + e.name + ":" + e.message; }); "ok"`)
	waitGlobal(t, p, "get1", "200|GET|a=1|abc|Zotero/8.0|json|4|yes|yes|true")
}

func TestZoteroHTTPRequestPOST(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		Zotero.HTTP.request("POST", `+base+` + "/echo", { body: "a=1&b=2", responseType: "json" })
			.then(function (xhr) {
				globalThis.post1 = [xhr.status, xhr.response.method, xhr.response.body, xhr.response.contentType].join("|");
			})
			.catch(function (e) { globalThis.post1 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "post1", "200|POST|a=1&b=2|application/x-www-form-urlencoded")

	evalString(t, p, `
		Zotero.HTTP.request("POST", `+base+` + "/echo", { body: new Uint8Array([104, 105]), responseType: "json" })
			.then(function (xhr) { globalThis.post2 = [xhr.response.body, xhr.response.contentType].join("|"); })
			.catch(function (e) { globalThis.post2 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "post2", "hi|")
}

func TestZoteroHTTPRequestBinary(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/bin", { responseType: "arraybuffer" })
			.then(function (xhr) {
				var b = new Uint8Array(xhr.response);
				globalThis.bin1 = [xhr.status, b.length, b[0], b[1], b[2], b[3]].join("|");
			})
			.catch(function (e) { globalThis.bin1 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "bin1", "200|4|0|1|2|255")

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/bin", { responseType: "blob" })
			.then(function (xhr) {
				globalThis.blob1 = [xhr.response.size, xhr.response.type].join("|");
			})
			.catch(function (e) { globalThis.blob1 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "blob1", "4|application/octet-stream")
}

func TestZoteroHTTPResponseCharset(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/latin1", { responseCharset: "iso-8859-1" })
			.then(function (xhr) {
				globalThis.lat1 = [xhr.response.length, xhr.response.charCodeAt(0)].join("|");
			})
			.catch(function (e) { globalThis.lat1 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "lat1", "1|233")

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/latin1")
			.then(function (xhr) {
				globalThis.lat2 = [xhr.response.length, xhr.response.charCodeAt(0)].join("|");
			})
			.catch(function (e) { globalThis.lat2 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "lat2", "1|65533")
}

func TestZoteroHTTPRequestStatusErrors(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/status/404")
			.then(function () { globalThis.err404 = "resolved"; })
			.catch(function (e) {
				globalThis.err404 = [e.name, e.status, e.is4xx(), e.is5xx(), e.responseText,
					e.xmlhttp ? e.xmlhttp.status : -1, e instanceof Zotero.HTTP.UnexpectedStatusException].join("|");
			}); "ok"`)
	waitGlobal(t, p, "err404", "UnexpectedStatusException|404|true|false|nope|404|true")

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/status/500")
			.then(function () { globalThis.err500 = "resolved"; })
			.catch(function (e) { globalThis.err500 = [e.is4xx(), e.is5xx()].join("|"); }); "ok"`)
	waitGlobal(t, p, "err500", "false|true")

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/status/404", { successCodes: [404] })
			.then(function (xhr) { globalThis.sc404 = "ok:" + xhr.status; })
			.catch(function (e) { globalThis.sc404 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "sc404", "ok:404")

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/status/500", { successCodes: false })
			.then(function (xhr) { globalThis.scAll = "ok:" + xhr.status; })
			.catch(function (e) { globalThis.scAll = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "scAll", "ok:500")

	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/status/304")
			.then(function (xhr) { globalThis.sc304 = "ok:" + xhr.status; })
			.catch(function (e) { globalThis.sc304 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "sc304", "ok:304")
}

func TestZoteroHTTPRequestTimeout(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		Zotero.HTTP.request("GET", `+base+` + "/slow", { timeout: 50 })
			.then(function () { globalThis.tmo = "resolved"; })
			.catch(function (e) { globalThis.tmo = [e.name, e instanceof Zotero.HTTP.TimeoutException].join("|"); }); "ok"`)
	waitGlobal(t, p, "tmo", "TimeoutException|true")
}

func TestZoteroHTTPRequestNetworkError(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	dead := "http://" + l.Addr().String() + "/"
	l.Close()

	p := startLoopPlugin(t)
	evalString(t, p, `
		Zotero.HTTP.request("GET", `+netQuote(dead)+`)
			.then(function () { globalThis.net = "resolved"; })
			.catch(function (e) { globalThis.net = [e.name, e instanceof Zotero.HTTP.SecurityException].join("|"); }); "ok"`)
	waitGlobal(t, p, "net", "SecurityException|true")

	evalString(t, p, `globalThis.offline = String(Zotero.HTTP.browserIsOffline()); "ok"`)
	waitGlobal(t, p, "offline", "false")
}

func TestZoteroHTTPLegacyHelpers(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var got = Zotero.HTTP.doGet(`+base+` + "/echo?legacy=1", function (xhr) {
			globalThis.leg1 = [xhr.status, xhr.responseText.indexOf('"query":"legacy=1"') >= 0].join("|");
		}, null, null, { "X-Test": "lg" });
		globalThis.leg0 = typeof got.getAllResponseHeaders === "function";
		Zotero.HTTP.doPost(`+base+` + "/echo", "p=1", function (xhr) {
			globalThis.leg2 = [xhr.status, xhr.responseText.indexOf('"body":"p=1"') >= 0].join("|");
		});
		"ok"`)
	waitGlobal(t, p, "leg0", "true")
	waitGlobal(t, p, "leg1", "200|true")
	waitGlobal(t, p, "leg2", "200|true")
}

func TestFetchGET(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		fetch(`+base+` + "/echo?f=1", { headers: { "X-Test": "fh" } })
			.then(function (r) {
				return r.json().then(function (j) {
					globalThis.f1 = [r.ok, r.status, j.header, r.url.indexOf("/echo?f=1") > 0, r.redirected].join("|");
				});
			})
			.catch(function (e) { globalThis.f1 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "f1", "true|200|fh|true|false")
}

func TestFetchPOST(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		fetch(`+base+` + "/echo", { method: "POST", body: "hello", headers: { "X-Test": "fp" } })
			.then(function (r) { return r.json(); })
			.then(function (j) { globalThis.f2 = [j.method, j.body, j.contentType].join("|"); })
			.catch(function (e) { globalThis.f2 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "f2", "POST|hello|text/plain;charset=UTF-8")

	evalString(t, p, `
		fetch(`+base+` + "/echo", { method: "POST", body: new Blob(["blobdata"], { type: "application/x-thing" }) })
			.then(function (r) { return r.json(); })
			.then(function (j) { globalThis.f3 = [j.body, j.contentType].join("|"); })
			.catch(function (e) { globalThis.f3 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "f3", "blobdata|application/x-thing")

	evalString(t, p, `
		fetch(`+base+` + "/echo", { method: "POST", body: new URLSearchParams({ a: "1", b: "two words" }) })
			.then(function (r) { return r.json(); })
			.then(function (j) { globalThis.f4 = [j.body, j.contentType].join("|"); })
			.catch(function (e) { globalThis.f4 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "f4", "a=1&b=two+words|application/x-www-form-urlencoded;charset=UTF-8")
}

func TestFetchCookieJar(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		fetch(`+base+` + "/cookie")
			.then(function (r) { return r.headers.get("x-sid"); })
			.then(function (first) {
				return fetch(`+base+` + "/cookie").then(function (r) {
					globalThis.cookie1 = [first, r.headers.get("x-sid")].join("|");
				});
			})
			.catch(function (e) { globalThis.cookie1 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "cookie1", "set|abc123")

	evalString(t, p, `
		fetch(`+base+` + "/cookie", { credentials: "omit" })
			.then(function (r) { globalThis.cookie2 = r.headers.get("x-sid"); })
			.catch(function (e) { globalThis.cookie2 = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "cookie2", "set")
}

func TestFetchBinaryAndStream(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		fetch(`+base+` + "/bin")
			.then(function (r) {
				var ct = r.headers.get("content-type");
				return r.arrayBuffer().then(function (buf) {
					var b = new Uint8Array(buf);
					globalThis.fbin = [r.status, ct, b.length, b[0], b[3]].join("|");
				});
			})
			.catch(function (e) { globalThis.fbin = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "fbin", "200|application/octet-stream|4|0|255")

	evalString(t, p, `
		fetch(`+base+` + "/bin")
			.then(function (r) {
				var reader = r.body.getReader();
				var chunks = [];
				var step = function () {
					return reader.read().then(function (res) {
						if (res.done) {
							globalThis.fstream = [chunks.length, chunks[0].length, chunks[0][3]].join("|");
							return;
						}
						chunks.push(res.value);
						return step();
					});
				};
				return step();
			})
			.catch(function (e) { globalThis.fstream = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "fstream", "1|4|255")
}

func TestFetchMultipart(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var fd = new FormData();
		fd.append("a", "1");
		fd.append("b", "two words");
		fetch(`+base+` + "/multipart", { method: "POST", body: fd })
			.then(function (r) {
				if (!r.ok) throw new Error("status " + r.status);
				return r.json();
			})
			.then(function (j) {
				globalThis.fmp = [j.a, j.b, j.ctype.indexOf("multipart/form-data; boundary=") === 0].join("|");
			})
			.catch(function (e) { globalThis.fmp = "err:" + e.message; }); "ok"`)
	waitGlobal(t, p, "fmp", "1|two words|true")
}

func TestFetchRedirect(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		fetch(`+base+` + "/redir")
			.then(function (r) {
				globalThis.fredir = [r.status, r.redirected, r.url.indexOf("/echo?from=redir") > 0].join("|");
			})
			.catch(function (e) { globalThis.fredir = "err:" + e.name; }); "ok"`)
	waitGlobal(t, p, "fredir", "200|true|true")

	evalString(t, p, `
		fetch(`+base+` + "/redir", { redirect: "error" })
			.then(function () { globalThis.fredirErr = "resolved"; })
			.catch(function (e) { globalThis.fredirErr = e.name; }); "ok"`)
	waitGlobal(t, p, "fredirErr", "TypeError")
}

func TestFetchAbortSignal(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var sig = { aborted: false, _l: [],
			addEventListener: function (type, fn) { if (type === "abort") this._l.push(fn); },
			removeEventListener: function () {} };
		fetch(`+base+` + "/slow", { signal: sig })
			.then(function () { globalThis.fab = "resolved"; })
			.catch(function (e) { globalThis.fab = [e.name, e.code].join("|"); });
		setTimeout(function () {
			sig.aborted = true;
			sig._l.forEach(function (fn) { fn(); });
		}, 20);
		"ok"`)
	waitGlobal(t, p, "fab", "AbortError|20")
}

func TestFetchGlobals(t *testing.T) {
	p := startLoopPlugin(t)
	evalString(t, p, `
		globalThis.globs = [typeof fetch, typeof Headers, typeof Request, typeof Response,
			typeof FormData, typeof Blob, typeof File, typeof XMLHttpRequest].join(","); "ok"`)
	waitGlobal(t, p, "globs", "function,function,function,function,function,function,function,function")
}

func TestXMLHttpRequestGET(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var x = new XMLHttpRequest();
		var states = [];
		x.onreadystatechange = function () { states.push(x.readyState); };
		x.open("GET", `+base+` + "/echo?x=1", true);
		x.setRequestHeader("X-Test", "xh");
		x.onload = function () {
			globalThis.x1 = [x.status, x.readyState, x.responseText.indexOf('"header":"xh"') >= 0,
				states.join(","), x.getResponseHeader("x-reply"),
				x.getAllResponseHeaders().indexOf("x-reply") >= 0,
				x.responseURL.indexOf("/echo?x=1") > 0, x.statusText].join("|");
		};
		x.onerror = function () { globalThis.x1 = "error"; };
		x.send(null); "ok"`)
	waitGlobal(t, p, "x1", "200|4|true|1,2,3,4|yes|true|true|OK")
}

func TestXMLHttpRequestPOSTJSON(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var y = new XMLHttpRequest();
		y.open("POST", `+base+` + "/echo", true);
		y.responseType = "json";
		y.onload = function () { globalThis.x2 = [y.status, y.response.method, y.response.body].join("|"); };
		y.onerror = function () { globalThis.x2 = "error"; };
		y.send("k=v"); "ok"`)
	waitGlobal(t, p, "x2", "200|POST|k=v")
}

func TestXMLHttpRequestBinaryAndError(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var z = new XMLHttpRequest();
		z.open("GET", `+base+` + "/bin", true);
		z.responseType = "arraybuffer";
		z.onload = function () {
			var b = new Uint8Array(z.response);
			globalThis.x3 = [z.status, b.length, b[3]].join("|");
		};
		z.onerror = function () { globalThis.x3 = "error"; };
		z.send(null); "ok"`)
	waitGlobal(t, p, "x3", "200|4|255")

	evalString(t, p, `
		var w = new XMLHttpRequest();
		w.open("GET", `+base+` + "/status/500", true);
		w.onload = function () { globalThis.x4 = [w.status, w.statusText, w.responseText].join("|"); };
		w.onerror = function () { globalThis.x4 = "error"; };
		w.send(null); "ok"`)
	waitGlobal(t, p, "x4", "500|Internal Server Error|nope")
}

func TestXMLHttpRequestSync(t *testing.T) {
	srv := netTestServer(t)
	p := startLoopPlugin(t)
	base := netQuote(srv.URL)
	evalString(t, p, `
		var s = new XMLHttpRequest();
		s.open("GET", `+base+` + "/echo?sync=1", false);
		s.send(null);
		globalThis.x5 = [s.status, s.readyState, s.responseText.indexOf('"query":"sync=1"') >= 0].join("|"); "ok"`)
	waitGlobal(t, p, "x5", "200|4|true")
}

func TestCloseCancelsInflightRequest(t *testing.T) {
	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		canceled <- struct{}{}
	}))
	defer srv.Close()

	p := startLoopPlugin(t)
	evalString(t, p, `fetch(`+netQuote(srv.URL)+`).catch(function () {}); "ok"`)

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("请求没有发出去")
	}

	done := make(chan struct{})
	go func() {
		p.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close 死锁")
	}

	select {
	case <-canceled:
	case <-time.After(3 * time.Second):
		t.Fatal("Close 后请求未被取消")
	}
}
