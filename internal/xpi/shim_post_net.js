(function () {
  var X = __xpiInternals;
  var H = X.H;
  var noop = X.noop;
  var Zotero = X.Zotero;

  var netSeq = 0;

  function nextNetId() {
    netSeq++;
    return "net-" + netSeq;
  }

  function logError(where, e) {
    H.log("error", where + ": " + (e && e.message ? e.message : String(e)));
  }

  function urlString(u) {
    if (u === null || u === undefined) return "";
    if (typeof u === "string") return u;
    if (u.href !== undefined) return String(u.href);
    if (u.spec !== undefined) return String(u.spec);
    return String(u);
  }

  function isArrayBuffer(v) {
    return !!v && typeof v === "object" && typeof v.byteLength === "number" && v.buffer === undefined;
  }

  function utf8Encode(str) {
    str = String(str);
    var out = new Uint8Array(str.length * 3);
    var n = 0;
    for (var i = 0; i < str.length; i++) {
      var c = str.charCodeAt(i);
      if (c < 0x80) {
        out[n++] = c;
      } else if (c < 0x800) {
        out[n++] = 0xc0 | (c >> 6);
        out[n++] = 0x80 | (c & 63);
      } else if (c >= 0xd800 && c <= 0xdbff && i + 1 < str.length) {
        var next = str.charCodeAt(i + 1);
        if ((next & 0xfc00) === 0xdc00) {
          var cp = 0x10000 + ((c - 0xd800) << 10) + (next - 0xdc00);
          i++;
          out[n++] = 0xf0 | (cp >> 18);
          out[n++] = 0x80 | ((cp >> 12) & 63);
          out[n++] = 0x80 | ((cp >> 6) & 63);
          out[n++] = 0x80 | (cp & 63);
        } else {
          out[n++] = 0xe0 | (c >> 12);
          out[n++] = 0x80 | ((c >> 6) & 63);
          out[n++] = 0x80 | (c & 63);
        }
      } else {
        out[n++] = 0xe0 | (c >> 12);
        out[n++] = 0x80 | ((c >> 6) & 63);
        out[n++] = 0x80 | (c & 63);
      }
    }
    return out.subarray(0, n);
  }

  function utf8Decode(bytes) {
    var out = [];
    var chunk = [];
    var i = 0;
    var len = bytes.length;
    while (i < len) {
      var b = bytes[i++];
      var cp;
      if (b < 0x80) {
        cp = b;
      } else if (b >= 0xc0 && b < 0xe0 && i < len) {
        cp = ((b & 31) << 6) | (bytes[i++] & 63);
      } else if (b >= 0xe0 && b < 0xf0 && i + 1 < len) {
        cp = ((b & 15) << 12) | ((bytes[i++] & 63) << 6) | (bytes[i++] & 63);
      } else if (b >= 0xf0 && i + 2 < len) {
        cp = ((b & 7) << 18) | ((bytes[i++] & 63) << 12) | ((bytes[i++] & 63) << 6) | (bytes[i++] & 63);
      } else {
        cp = 0xfffd;
      }
      if (cp > 0xffff) {
        cp -= 0x10000;
        chunk.push(0xd800 + (cp >> 10), 0xdc00 + (cp & 1023));
      } else {
        chunk.push(cp);
      }
      if (chunk.length >= 4096) {
        out.push(String.fromCharCode.apply(null, chunk));
        chunk = [];
      }
    }
    if (chunk.length) out.push(String.fromCharCode.apply(null, chunk));
    return out.join("");
  }

  function latin1Decode(bytes) {
    var out = [];
    var chunk = [];
    for (var i = 0; i < bytes.length; i++) {
      chunk.push(bytes[i]);
      if (chunk.length >= 4096) {
        out.push(String.fromCharCode.apply(null, chunk));
        chunk = [];
      }
    }
    if (chunk.length) out.push(String.fromCharCode.apply(null, chunk));
    return out.join("");
  }

  function isLatin1(charset) {
    charset = String(charset || "").toLowerCase();
    return !!charset && charset !== "utf-8" && charset !== "utf8" && charset !== "us-ascii" && charset !== "ascii";
  }

  function decodeText(bytes, charset) {
    if (!bytes || !bytes.length) return "";
    if (isLatin1(charset)) return latin1Decode(bytes);
    return utf8Decode(bytes);
  }

  function concatBytes(list) {
    var total = 0;
    var i;
    for (i = 0; i < list.length; i++) total += list[i].length;
    var out = new Uint8Array(total);
    var off = 0;
    for (i = 0; i < list.length; i++) {
      out.set(list[i], off);
      off += list[i].length;
    }
    return out;
  }

  function toBytes(v) {
    if (v === null || v === undefined) return null;
    if (v instanceof Uint8Array) return v;
    if (isArrayBuffer(v)) return new Uint8Array(v);
    if (typeof v === "object" && v.buffer && typeof v.byteOffset === "number" && typeof v.byteLength === "number") {
      return new Uint8Array(v.buffer, v.byteOffset, v.byteLength);
    }
    if (v instanceof FormData) return v._encode().body;
    if (v instanceof Blob) return v._data;
    if (isSearchParams(v)) return utf8Encode(v.toString());
    return utf8Encode(String(v));
  }

  function bytesToArrayBuffer(bytes) {
    return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength);
  }

  function Headers(init) {
    if (!(this instanceof Headers)) return new Headers(init);
    this._list = [];
    if (!init) return;
    if (init instanceof Headers) {
      var pairs = init._pairs();
      for (var i = 0; i < pairs.length; i++) this.append(pairs[i][0], pairs[i][1]);
      return;
    }
    if (Array.isArray(init)) {
      for (var j = 0; j < init.length; j++) this.append(init[j][0], init[j][1]);
      return;
    }
    var keys = Object.keys(init);
    for (var k = 0; k < keys.length; k++) {
      var val = init[keys[k]];
      if (val === undefined || val === null) continue;
      if (Array.isArray(val)) {
        for (var m = 0; m < val.length; m++) this.append(keys[k], val[m]);
      } else {
        this.append(keys[k], val);
      }
    }
  }

  Headers.prototype.append = function (name, value) {
    this._list.push([String(name).toLowerCase(), String(value)]);
  };

  Headers.prototype.set = function (name, value) {
    var key = String(name).toLowerCase();
    var kept = [];
    for (var i = 0; i < this._list.length; i++) {
      if (this._list[i][0] !== key) kept.push(this._list[i]);
    }
    kept.push([key, String(value)]);
    this._list = kept;
  };

  Headers.prototype.get = function (name) {
    var key = String(name).toLowerCase();
    var out = [];
    for (var i = 0; i < this._list.length; i++) {
      if (this._list[i][0] === key) out.push(this._list[i][1]);
    }
    return out.length ? out.join(", ") : null;
  };

  Headers.prototype.has = function (name) {
    var key = String(name).toLowerCase();
    for (var i = 0; i < this._list.length; i++) {
      if (this._list[i][0] === key) return true;
    }
    return false;
  };

  Headers.prototype.delete = function (name) {
    var key = String(name).toLowerCase();
    var kept = [];
    for (var i = 0; i < this._list.length; i++) {
      if (this._list[i][0] !== key) kept.push(this._list[i]);
    }
    this._list = kept;
  };

  Headers.prototype._pairs = function () {
    var out = [];
    for (var i = 0; i < this._list.length; i++) out.push([this._list[i][0], this._list[i][1]]);
    return out;
  };

  Headers.prototype._object = function () {
    var out = {};
    for (var i = 0; i < this._list.length; i++) {
      var name = this._list[i][0];
      var value = this._list[i][1];
      out[name] = out[name] === undefined ? value : out[name] + ", " + value;
    }
    return out;
  };

  Headers.prototype.forEach = function (callback, thisArg) {
    for (var i = 0; i < this._list.length; i++) {
      callback.call(thisArg, this._list[i][1], this._list[i][0], this);
    }
  };

  Headers.prototype.entries = function () {
    return this._pairs();
  };

  Headers.prototype.keys = function () {
    var out = [];
    for (var i = 0; i < this._list.length; i++) out.push(this._list[i][0]);
    return out;
  };

  Headers.prototype.values = function () {
    var out = [];
    for (var i = 0; i < this._list.length; i++) out.push(this._list[i][1]);
    return out;
  };

  function Blob(parts, options) {
    if (!(this instanceof Blob)) return new Blob(parts, options);
    var list = [];
    if (parts) {
      for (var i = 0; i < parts.length; i++) {
        var bytes = toBytes(parts[i]);
        if (bytes) list.push(bytes);
      }
    }
    this._data = concatBytes(list);
    this.size = this._data.length;
    this.type = options && options.type ? String(options.type).toLowerCase() : "";
  }

  Blob.prototype.slice = function (start, end, type) {
    var bytes = this._data;
    var from = start === undefined ? 0 : Number(start);
    var to = end === undefined ? bytes.length : Number(end);
    if (from < 0) from = Math.max(bytes.length + from, 0);
    if (to < 0) to = Math.max(bytes.length + to, 0);
    from = Math.min(from, bytes.length);
    to = Math.min(to, bytes.length);
    if (to < from) to = from;
    return new Blob([bytes.subarray(from, to)], { type: type === undefined ? this.type : type });
  };

  Blob.prototype.text = function () {
    return Promise.resolve(utf8Decode(this._data));
  };

  Blob.prototype.arrayBuffer = function () {
    return Promise.resolve(bytesToArrayBuffer(this._data));
  };

  Blob.prototype.stream = function () {
    return makeStream(this._data);
  };

  function File(parts, name, options) {
    if (!(this instanceof File)) return new File(parts, name, options);
    Blob.call(this, parts, options);
    this.name = String(name);
    this.lastModified = options && options.lastModified !== undefined ? Number(options.lastModified) : Date.now();
  }

  File.prototype = Object.create(Blob.prototype);
  File.prototype.constructor = File;

  function FileReader() {
    if (!(this instanceof FileReader)) return new FileReader();
    this.readyState = 0;
    this.result = null;
    this.error = null;
    this.onload = null;
    this.onloadstart = null;
    this.onloadend = null;
    this.onerror = null;
    this.onabort = null;
    this.onprogress = null;
    this._listeners = {};
    this._aborted = false;
  }

  FileReader.EMPTY = 0;
  FileReader.LOADING = 1;
  FileReader.DONE = 2;

  FileReader.prototype.addEventListener = function (type, fn) {
    if (typeof fn !== "function") return;
    var list = this._listeners[type] || (this._listeners[type] = []);
    if (list.indexOf(fn) < 0) list.push(fn);
  };

  FileReader.prototype.removeEventListener = function (type, fn) {
    var list = this._listeners[type];
    if (!list) return;
    var i = list.indexOf(fn);
    if (i >= 0) list.splice(i, 1);
  };

  FileReader.prototype._fire = function (type) {
    var ev = { type: type, target: this, currentTarget: this, loaded: 0, total: 0, lengthComputable: false };
    var h = this["on" + type];
    if (typeof h === "function") h.call(this, ev);
    var list = (this._listeners[type] || []).slice();
    for (var i = 0; i < list.length; i++) list[i].call(this, ev);
  };

  FileReader.prototype._read = function (blob, convert) {
    if (this.readyState === 1) throw new Error("InvalidStateError: FileReader is already reading");
    var self = this;
    self.readyState = 1;
    self.result = null;
    self.error = null;
    self._aborted = false;
    setTimeout(function () {
      if (self._aborted) return;
      self._fire("loadstart");
      try {
        var bytes = blob instanceof Blob ? blob._data : toBytes(blob);
        if (!bytes) throw new TypeError("FileReader: argument is not a Blob");
        self.result = convert(bytes, blob);
        self.readyState = 2;
        self._fire("progress");
        self._fire("load");
      } catch (e) {
        self.readyState = 2;
        self.error = e;
        self._fire("error");
      }
      self._fire("loadend");
    }, 0);
  };

  function bytesToLatin1(bytes) {
    var out = "";
    for (var i = 0; i < bytes.length; i += 8192) {
      out += String.fromCharCode.apply(null, Array.prototype.slice.call(bytes.subarray(i, i + 8192)));
    }
    return out;
  }

  FileReader.prototype.readAsArrayBuffer = function (blob) {
    this._read(blob, function (bytes) {
      return bytesToArrayBuffer(bytes);
    });
  };

  FileReader.prototype.readAsText = function (blob) {
    this._read(blob, function (bytes) {
      return utf8Decode(bytes);
    });
  };

  FileReader.prototype.readAsBinaryString = function (blob) {
    this._read(blob, bytesToLatin1);
  };

  FileReader.prototype.readAsDataURL = function (blob) {
    this._read(blob, function (bytes, src) {
      var type = (src && src.type) || "application/octet-stream";
      return "data:" + type + ";base64," + globalThis.btoa(bytesToLatin1(bytes));
    });
  };

  FileReader.prototype.abort = function () {
    if (this.readyState !== 1) return;
    this._aborted = true;
    this.readyState = 2;
    this.result = null;
    this._fire("abort");
    this._fire("loadend");
  };

  function FormData() {
    if (!(this instanceof FormData)) return new FormData();
    this._entries = [];
  }

  FormData.prototype.append = function (name, value, filename) {
    this._entries.push(makeFormEntry(name, value, filename));
  };

  FormData.prototype.set = function (name, value, filename) {
    this.delete(name);
    this.append(name, value, filename);
  };

  FormData.prototype.delete = function (name) {
    var key = String(name);
    var kept = [];
    for (var i = 0; i < this._entries.length; i++) {
      if (this._entries[i].name !== key) kept.push(this._entries[i]);
    }
    this._entries = kept;
  };

  FormData.prototype.has = function (name) {
    return this.getAll(name).length > 0;
  };

  FormData.prototype.get = function (name) {
    var all = this.getAll(name);
    return all.length ? all[0] : null;
  };

  FormData.prototype.getAll = function (name) {
    var key = String(name);
    var out = [];
    for (var i = 0; i < this._entries.length; i++) {
      var entry = this._entries[i];
      if (entry.name !== key) continue;
      out.push(entry.blob ? new File([entry.blob], entry.filename, { type: entry.type }) : entry.text);
    }
    return out;
  };

  FormData.prototype.entries = function () {
    var out = [];
    for (var i = 0; i < this._entries.length; i++) {
      var entry = this._entries[i];
      out.push([entry.name, entry.blob ? new File([entry.blob], entry.filename, { type: entry.type }) : entry.text]);
    }
    return out;
  };

  FormData.prototype.keys = function () {
    var out = [];
    for (var i = 0; i < this._entries.length; i++) out.push(this._entries[i].name);
    return out;
  };

  FormData.prototype.values = function () {
    var out = [];
    var entries = this.entries();
    for (var i = 0; i < entries.length; i++) out.push(entries[i][1]);
    return out;
  };

  FormData.prototype.forEach = function (callback, thisArg) {
    var entries = this.entries();
    for (var i = 0; i < entries.length; i++) callback.call(thisArg, entries[i][1], entries[i][0], this);
  };

  function makeFormEntry(name, value, filename) {
    if (value instanceof Blob) {
      var fname = filename !== undefined ? String(filename) : value.name !== undefined ? String(value.name) : "blob";
      return {
        name: String(name),
        blob: value._data,
        filename: fname.replace(/"/g, "%22").replace(/[\r\n]/g, " "),
        type: value.type || "application/octet-stream",
      };
    }
    return { name: String(name), text: String(value) };
  }

  FormData.prototype._encode = function () {
    var boundary = "----ZoteroFormBoundary" + Math.random().toString(16).slice(2);
    var chunks = [];
    for (var i = 0; i < this._entries.length; i++) {
      var entry = this._entries[i];
      var head = "--" + boundary + "\r\nContent-Disposition: form-data; name=\"" +
        entry.name.replace(/"/g, "%22").replace(/[\r\n]/g, " ") + "\"";
      if (entry.blob) {
        head += "; filename=\"" + entry.filename + "\"\r\nContent-Type: " + entry.type + "\r\n\r\n";
        chunks.push(utf8Encode(head));
        chunks.push(entry.blob);
        chunks.push(utf8Encode("\r\n"));
      } else {
        head += "\r\n\r\n";
        chunks.push(utf8Encode(head));
        chunks.push(utf8Encode(entry.text));
        chunks.push(utf8Encode("\r\n"));
      }
    }
    chunks.push(utf8Encode("--" + boundary + "--\r\n"));
    return { body: concatBytes(chunks), contentType: "multipart/form-data; boundary=" + boundary };
  };

  function isSearchParams(v) {
    return v instanceof URLSearchParamsC || (typeof globalThis.URLSearchParams === "function" && v instanceof globalThis.URLSearchParams);
  }

  function URLSearchParamsC(init) {
    if (!(this instanceof URLSearchParamsC)) return new URLSearchParamsC(init);
    this._pairs = [];
    if (init === undefined || init === null) return;
    if (typeof init === "string") {
      var src = init.charAt(0) === "?" ? init.slice(1) : init;
      if (!src) return;
      var parts = src.split("&");
      for (var i = 0; i < parts.length; i++) {
        if (!parts[i]) continue;
        var eq = parts[i].indexOf("=");
        if (eq < 0) this._pairs.push([decodeURIComponent(parts[i].replace(/\+/g, " ")), ""]);
        else this._pairs.push([
          decodeURIComponent(parts[i].slice(0, eq).replace(/\+/g, " ")),
          decodeURIComponent(parts[i].slice(eq + 1).replace(/\+/g, " ")),
        ]);
      }
      return;
    }
    if (init instanceof URLSearchParamsC) {
      for (var j = 0; j < init._pairs.length; j++) this._pairs.push([init._pairs[j][0], init._pairs[j][1]]);
      return;
    }
    if (typeof init === "object") {
      var keys = Object.keys(init);
      for (var k = 0; k < keys.length; k++) this._pairs.push([keys[k], String(init[keys[k]])]);
    }
  }

  URLSearchParamsC.prototype.append = function (name, value) {
    this._pairs.push([String(name), String(value)]);
  };

  URLSearchParamsC.prototype.set = function (name, value) {
    var key = String(name);
    this.delete(key);
    this._pairs.push([key, String(value)]);
  };

  URLSearchParamsC.prototype.delete = function (name) {
    var key = String(name);
    var kept = [];
    for (var i = 0; i < this._pairs.length; i++) {
      if (this._pairs[i][0] !== key) kept.push(this._pairs[i]);
    }
    this._pairs = kept;
  };

  URLSearchParamsC.prototype.get = function (name) {
    var key = String(name);
    for (var i = 0; i < this._pairs.length; i++) {
      if (this._pairs[i][0] === key) return this._pairs[i][1];
    }
    return null;
  };

  URLSearchParamsC.prototype.getAll = function (name) {
    var key = String(name);
    var out = [];
    for (var i = 0; i < this._pairs.length; i++) {
      if (this._pairs[i][0] === key) out.push(this._pairs[i][1]);
    }
    return out;
  };

  URLSearchParamsC.prototype.has = function (name) {
    return this.get(name) !== null;
  };

  function formEncode(value) {
    return encodeURIComponent(String(value))
      .replace(/[!'()~]/g, function (c) {
        return "%" + c.charCodeAt(0).toString(16).toUpperCase();
      })
      .replace(/%20/g, "+");
  }

  URLSearchParamsC.prototype.toString = function () {
    var out = [];
    for (var i = 0; i < this._pairs.length; i++) {
      out.push(formEncode(this._pairs[i][0]) + "=" + formEncode(this._pairs[i][1]));
    }
    return out.join("&");
  };

  URLSearchParamsC.prototype.forEach = function (callback, thisArg) {
    for (var i = 0; i < this._pairs.length; i++) {
      callback.call(thisArg, this._pairs[i][1], this._pairs[i][0], this);
    }
  };

  if (typeof globalThis.URLSearchParams === "undefined") {
    globalThis.URLSearchParams = URLSearchParamsC;
  }

  function makeStream(bytes) {
    var state = { done: false };
    return {
      locked: false,
      getReader: function () {
        return {
          read: function () {
            if (state.done) return Promise.resolve({ value: undefined, done: true });
            state.done = true;
            return Promise.resolve({ value: bytes, done: false });
          },
          cancel: function () {
            state.done = true;
            return Promise.resolve();
          },
          releaseLock: function () {},
          closed: Promise.resolve(),
        };
      },
      cancel: function () {
        state.done = true;
        return Promise.resolve();
      },
    };
  }

  function Response(body, init) {
    if (!(this instanceof Response)) return new Response(body, init);
    init = init || {};
    this._bytes = toBytes(body) || new Uint8Array(0);
    this._stream = null;
    this.status = init.status === undefined ? 200 : Number(init.status);
    this.statusText = init.statusText === undefined ? "" : String(init.statusText);
    this.ok = this.status >= 200 && this.status < 300;
    this.headers = init.headers instanceof Headers ? init.headers : new Headers(init.headers);
    this.url = init.url === undefined ? "" : String(init.url);
    this.redirected = !!init.redirected;
    this.type = "basic";
    this.bodyUsed = false;
  }

  Object.defineProperty(Response.prototype, "body", {
    get: function () {
      if (!this._stream) this._stream = makeStream(this._bytes);
      return this._stream;
    },
  });

  Response.error = function () {
    var res = new Response(null, { status: 0, statusText: "" });
    res.type = "error";
    return res;
  };

  Response.json = function (data, init) {
    var options = {};
    for (var k in init || {}) options[k] = init[k];
    options.headers = new Headers(options.headers);
    if (!options.headers.has("content-type")) options.headers.set("content-type", "application/json");
    return new Response(utf8Encode(JSON.stringify(data)), options);
  };

  Response.prototype._read = function () {
    if (this.bodyUsed) {
      var err = new Error("TypeError: body stream already read");
      err.name = "TypeError";
      throw err;
    }
    this.bodyUsed = true;
    return this._bytes;
  };

  Response.prototype.text = function () {
    try {
      return Promise.resolve(decodeText(this._read(), "utf-8"));
    } catch (e) {
      return Promise.reject(e);
    }
  };

  Response.prototype.json = function () {
    var self = this;
    return this.text().then(function (text) {
      return JSON.parse(text);
    });
  };

  Response.prototype.arrayBuffer = function () {
    try {
      return Promise.resolve(bytesToArrayBuffer(this._read()));
    } catch (e) {
      return Promise.reject(e);
    }
  };

  Response.prototype.blob = function () {
    try {
      return Promise.resolve(new Blob([this._read()], { type: this.headers.get("content-type") || "" }));
    } catch (e) {
      return Promise.reject(e);
    }
  };

  Response.prototype.clone = function () {
    var copy = new Response(this._bytes.slice(0), {
      status: this.status,
      statusText: this.statusText,
      headers: new Headers(this.headers),
      url: this.url,
      redirected: this.redirected,
    });
    return copy;
  };

  function Request(input, init) {
    if (!(this instanceof Request)) return new Request(input, init);
    init = init || {};
    var base = input instanceof Request ? input : null;
    if (base) {
      this.url = base.url;
      this.method = base.method;
      this.headers = new Headers(base.headers);
      this.redirect = base.redirect;
      this.credentials = base.credentials;
      this.signal = base.signal;
      this.mode = base.mode;
      this.cache = base.cache;
      this._rawBody = base._rawBody;
      this._body = base._body;
    } else {
      this.url = urlString(input);
      this.method = "GET";
      this.headers = new Headers();
      this.redirect = "follow";
      this.credentials = "same-origin";
      this.signal = null;
      this.mode = "cors";
      this.cache = "default";
      this._rawBody = null;
      this._body = null;
    }
    if (init.method !== undefined) this.method = String(init.method).toUpperCase();
    if (init.headers !== undefined) this.headers = new Headers(init.headers);
    if (init.redirect !== undefined) this.redirect = String(init.redirect);
    if (init.credentials !== undefined) this.credentials = String(init.credentials);
    if (init.signal !== undefined) this.signal = init.signal;
    if (init.mode !== undefined) this.mode = String(init.mode);
    if (init.cache !== undefined) this.cache = String(init.cache);
    if (init.body !== undefined && init.body !== null) {
      var enc = encodeBody(init.body, false);
      this._rawBody = init.body;
      this._body = enc.body;
      if (enc.contentType && !this.headers.has("content-type")) this.headers.set("Content-Type", enc.contentType);
    }
  }

  Request.prototype.clone = function () {
    return new Request(this);
  };

  Request.prototype.arrayBuffer = function () {
    return Promise.resolve(bytesToArrayBuffer(this._body || new Uint8Array(0)));
  };

  Request.prototype.text = function () {
    return Promise.resolve(decodeText(this._body || new Uint8Array(0), "utf-8"));
  };

  Request.prototype.json = function () {
    return this.text().then(function (text) {
      return JSON.parse(text);
    });
  };

  function encodeBody(body, urlEncodedStrings) {
    if (body === null || body === undefined) return { body: null, contentType: null };
    if (typeof body === "string") {
      return {
        body: utf8Encode(body),
        contentType: urlEncodedStrings ? "application/x-www-form-urlencoded" : "text/plain;charset=UTF-8",
      };
    }
    if (body instanceof FormData) return body._encode();
    if (isSearchParams(body)) {
      return { body: utf8Encode(body.toString()), contentType: "application/x-www-form-urlencoded;charset=UTF-8" };
    }
    if (body instanceof Blob) {
      return { body: body._data, contentType: body.type || null };
    }
    return { body: toBytes(body), contentType: null };
  }

  function headerPairsFrom(obj) {
    var out = [];
    if (!obj) return out;
    if (obj instanceof Headers) return obj._pairs();
    if (Array.isArray(obj)) {
      for (var i = 0; i < obj.length; i++) out.push([String(obj[i][0]), String(obj[i][1])]);
      return out;
    }
    var keys = Object.keys(obj);
    for (var k = 0; k < keys.length; k++) {
      var value = obj[keys[k]];
      if (value === undefined || value === null) continue;
      out.push([keys[k], String(value)]);
    }
    return out;
  }

  function pairsHas(pairs, name) {
    var key = String(name).toLowerCase();
    for (var i = 0; i < pairs.length; i++) {
      if (String(pairs[i][0]).toLowerCase() === key) return true;
    }
    return false;
  }

  function pairsToObject(pairs) {
    var out = {};
    for (var i = 0; i < pairs.length; i++) {
      var name = String(pairs[i][0]);
      var lower = name.toLowerCase();
      if (out[lower] === undefined) out[lower] = pairs[i][1];
      else out[lower] += ", " + pairs[i][1];
    }
    return out;
  }

  function headersFromResult(raw) {
    var headers = new Headers();
    if (!raw) return headers;
    var keys = Object.keys(raw);
    for (var i = 0; i < keys.length; i++) {
      var values = raw[keys[i]];
      if (Array.isArray(values)) {
        for (var j = 0; j < values.length; j++) headers.append(keys[i], values[j]);
      } else {
        headers.append(keys[i], values);
      }
    }
    return headers;
  }

  function firstHeaderValue(raw, name) {
    if (!raw) return null;
    var key = String(name).toLowerCase();
    var keys = Object.keys(raw);
    for (var i = 0; i < keys.length; i++) {
      if (keys[i].toLowerCase() !== key) continue;
      var values = raw[keys[i]];
      if (Array.isArray(values)) return values.length ? String(values[0]) : null;
      return String(values);
    }
    return null;
  }

  function charsetOf(raw) {
    var ct = firstHeaderValue(raw, "content-type");
    if (!ct) return "";
    var m = /charset\s*=\s*"?([^";]+)"?/i.exec(ct);
    return m ? m[1] : "";
  }

  function abortError() {
    var err = new Error("The operation was aborted.");
    err.name = "AbortError";
    err.code = 20;
    return err;
  }

  function typeError(msg) {
    var err = new Error(msg);
    err.name = "TypeError";
    return err;
  }

  globalThis.fetch = function (input, init) {
    return new Promise(function (resolve, reject) {
      var req;
      try {
        req = input instanceof Request && !init ? input : new Request(input, init);
      } catch (e) {
        reject(e);
        return;
      }
      var signal = req.signal;
      if (signal && signal.aborted) {
        reject(abortError());
        return;
      }
      var id = nextNetId();
      var spec = {
        id: id,
        method: req.method,
        url: req.url,
        headers: req.headers._object(),
        body: req._body,
        timeout: 0,
        redirect: req.redirect || "follow",
        credentials: req.credentials || "same-origin",
      };
      var aborted = false;
      var onAbort = function () {
        aborted = true;
        H.netAbort(id);
        reject(abortError());
      };
      if (signal && typeof signal.addEventListener === "function") {
        signal.addEventListener("abort", onAbort);
      }
      var cleanup = function () {
        if (signal && typeof signal.removeEventListener === "function") {
          signal.removeEventListener("abort", onAbort);
        }
      };
      H.netDo(spec).then(function (res) {
        cleanup();
        if (aborted) return;
        if (res.errorKind) {
          if (res.errorKind === "aborted") reject(abortError());
          else if (res.errorKind === "redirect") reject(typeError("Redirect was not allowed for " + spec.url));
          else reject(typeError("NetworkError when attempting to fetch resource."));
          return;
        }
        var response = new Response(res.body, {
          status: res.status,
          statusText: res.statusText,
          headers: headersFromResult(res.headers),
          url: res.url || spec.url,
          redirected: !!res.redirected,
        });
        response.type = "basic";
        resolve(response);
      }, function (e) {
        cleanup();
        if (aborted) return;
        logError("fetch", e);
        reject(typeError("NetworkError when attempting to fetch resource."));
      });
    });
  };

  var XHR_CONSTANTS = {
    UNSENT: 0,
    OPENED: 1,
    HEADERS_RECEIVED: 2,
    LOADING: 3,
    DONE: 4,
  };

  function XMLHttpRequest() {
    if (!(this instanceof XMLHttpRequest)) return new XMLHttpRequest();
    this.readyState = 0;
    this.status = 0;
    this.statusText = "";
    this.responseType = "";
    this.responseURL = "";
    this.timeout = 0;
    this.withCredentials = false;
    this._method = "GET";
    this._url = "";
    this._async = true;
    this._reqHeaders = [];
    this._resHeaders = null;
    this._resBytes = new Uint8Array(0);
    this._resText = "";
    this._overrideCharset = "";
    this._listeners = {};
    this._id = null;
    this._aborted = false;
    this._finished = false;
    this._sent = false;
    this.onreadystatechange = null;
    this.onload = null;
    this.onerror = null;
    this.onabort = null;
    this.ontimeout = null;
    this.onloadstart = null;
    this.onloadend = null;
    this.onprogress = null;
    this.upload = {
      onprogress: null,
      onload: null,
      onerror: null,
      onabort: null,
      ontimeout: null,
      onloadstart: null,
      onloadend: null,
      addEventListener: noop,
      removeEventListener: noop,
      dispatchEvent: function () {
        return true;
      },
    };
  }

  for (var constName in XHR_CONSTANTS) {
    XMLHttpRequest[constName] = XHR_CONSTANTS[constName];
    XMLHttpRequest.prototype[constName] = XHR_CONSTANTS[constName];
  }

  XMLHttpRequest.prototype.addEventListener = function (type, fn) {
    if (!fn) return;
    var key = String(type);
    if (!this._listeners[key]) this._listeners[key] = [];
    this._listeners[key].push(fn);
  };

  XMLHttpRequest.prototype.removeEventListener = function (type, fn) {
    var key = String(type);
    var list = this._listeners[key];
    if (!list) return;
    for (var i = 0; i < list.length; i++) {
      if (list[i] === fn) {
        list.splice(i, 1);
        return;
      }
    }
  };

  XMLHttpRequest.prototype.dispatchEvent = function (event) {
    if (event && event.type) this._dispatch(String(event.type));
    return true;
  };

  XMLHttpRequest.prototype._dispatch = function (type, extra) {
    var event = {
      type: type,
      target: this,
      currentTarget: this,
      timeStamp: Date.now(),
      lengthComputable: false,
      loaded: 0,
      total: 0,
    };
    if (extra) {
      for (var k in extra) event[k] = extra[k];
    }
    var handler = this["on" + type];
    var list = (this._listeners[type] || []).slice();
    if (typeof handler === "function") {
      try {
        handler.call(this, event);
      } catch (e) {
        logError("xhr " + type, e);
      }
    }
    for (var i = 0; i < list.length; i++) {
      try {
        list[i].call(this, event);
      } catch (e) {
        logError("xhr " + type, e);
      }
    }
  };

  XMLHttpRequest.prototype._changeState = function (state) {
    this.readyState = state;
    this._dispatch("readystatechange");
  };

  XMLHttpRequest.prototype.open = function (method, url, async) {
    this._method = String(method || "GET").toUpperCase();
    this._url = urlString(url);
    this._async = async === undefined ? true : !!async;
    this._reqHeaders = [];
    this._resHeaders = null;
    this._resBytes = new Uint8Array(0);
    this._resText = "";
    this._aborted = false;
    this._finished = false;
    this._sent = false;
    this._id = null;
    this.status = 0;
    this.statusText = "";
    this.responseURL = "";
    this._changeState(1);
  };

  XMLHttpRequest.prototype.setRequestHeader = function (name, value) {
    this._reqHeaders.push([String(name), String(value)]);
  };

  XMLHttpRequest.prototype.overrideMimeType = function (mime) {
    var m = /charset\s*=\s*"?([^";]+)"?/i.exec(String(mime || ""));
    this._overrideCharset = m ? m[1] : "";
  };

  XMLHttpRequest.prototype.getResponseHeader = function (name) {
    if (!this._resHeaders) return null;
    return firstHeaderValue(this._resHeaders, name);
  };

  XMLHttpRequest.prototype.getAllResponseHeaders = function () {
    if (!this._resHeaders) return "";
    var out = [];
    var keys = Object.keys(this._resHeaders);
    for (var i = 0; i < keys.length; i++) {
      var lower = keys[i].toLowerCase();
      if (lower === "set-cookie") continue;
      var values = this._resHeaders[keys[i]];
      var text = Array.isArray(values) ? values.join(", ") : String(values);
      out.push(lower + ": " + text + "\r\n");
    }
    return out.join("");
  };

  XMLHttpRequest.prototype._charsetForResponse = function () {
    if (this._overrideCharset) return this._overrideCharset;
    return charsetOf(this._resHeaders) || "utf-8";
  };

  XMLHttpRequest.prototype._resolveResponse = function () {
    var rt = this.responseType || "";
    if (rt === "json") {
      if (!this._resText) return null;
      try {
        return JSON.parse(this._resText);
      } catch (e) {
        return null;
      }
    }
    if (rt === "arraybuffer") return bytesToArrayBuffer(this._resBytes);
    if (rt === "blob") {
      return new Blob([this._resBytes], { type: firstHeaderValue(this._resHeaders, "content-type") || "" });
    }
    if (rt === "document") return null;
    return this._resText;
  };

  Object.defineProperty(XMLHttpRequest.prototype, "response", {
    get: function () {
      return this._resolveResponse();
    },
  });

  Object.defineProperty(XMLHttpRequest.prototype, "responseText", {
    get: function () {
      var rt = this.responseType || "";
      if (rt === "arraybuffer" || rt === "blob") {
        var err = new Error("InvalidStateError: responseText is unavailable for this response type");
        err.name = "InvalidStateError";
        throw err;
      }
      return this._resText;
    },
  });

  XMLHttpRequest.prototype.send = function (body) {
    var self = this;
    if (this._sent) {
      var err = new Error("InvalidStateError: XMLHttpRequest has already been sent");
      err.name = "InvalidStateError";
      throw err;
    }
    this._sent = true;
    var enc = encodeBody(body === undefined ? null : body, false);
    if (enc.contentType && !pairsHas(this._reqHeaders, "content-type")) {
      this._reqHeaders.push(["Content-Type", enc.contentType]);
    }
    var id = nextNetId();
    var spec = {
      id: id,
      method: this._method,
      url: this._url,
      headers: pairsToObject(this._reqHeaders),
      body: enc.body,
      timeout: Number(this.timeout) || 0,
      redirect: "follow",
      credentials: this.withCredentials ? "include" : "same-origin",
    };
    this._id = id;
    this._dispatch("loadstart");
    if (!this._async) {
      var res;
      try {
        res = H.netDoSync(spec);
      } catch (e) {
        res = { status: 0, statusText: "", url: this._url, headers: {}, body: new ArrayBuffer(0), errorKind: "network", errorMessage: String(e) };
      }
      this._id = null;
      this._finish(res);
      return;
    }
    this._changeState(2);
    H.netDo(spec).then(function (res) {
      if (self._aborted) return;
      self._id = null;
      self._finish(res);
    }, function (e) {
      if (self._aborted) return;
      self._id = null;
      logError("xhr", e);
      self._finish({ status: 0, statusText: "", url: self._url, headers: {}, body: new ArrayBuffer(0), errorKind: "network", errorMessage: String(e) });
    });
  };

  XMLHttpRequest.prototype._finish = function (res) {
    this._resHeaders = res.headers || {};
    this._resBytes = new Uint8Array(res.body || new ArrayBuffer(0));
    this._resText = decodeText(this._resBytes, this._charsetForResponse());
    this.status = res.status || 0;
    this.statusText = res.statusText || "";
    this.responseURL = res.url || this._url;
    this._finished = true;
    this._changeState(3);
    var errKind = res.errorKind;
    var size = this._resBytes.length;
    this._changeState(4);
    if (errKind) {
      if (errKind === "timeout") this._dispatch("timeout");
      else if (errKind === "aborted") this._dispatch("abort");
      else this._dispatch("error");
      this._dispatch("loadend");
      return;
    }
    this._dispatch("progress", { loaded: size, total: size, lengthComputable: true });
    this._dispatch("load", { loaded: size, total: size, lengthComputable: true });
    this._dispatch("loadend", { loaded: size, total: size, lengthComputable: true });
  };

  XMLHttpRequest.prototype.abort = function () {
    if (this._id) {
      H.netAbort(this._id);
      this._id = null;
    }
    if (this._finished || this._aborted) return;
    this._aborted = true;
    this.status = 0;
    this.statusText = "";
    if (this._sent) {
      this._changeState(4);
      this._dispatch("abort");
      this._dispatch("loadend");
    }
  };

  function UnexpectedStatusException(xmlhttp, url, msg) {
    this.name = "UnexpectedStatusException";
    this.xmlhttp = xmlhttp;
    this.url = url;
    this.status = xmlhttp ? xmlhttp.status : 0;
    this.channelStatus = null;
    this.responseStatus = xmlhttp ? xmlhttp.status : null;
    this.responseText = "";
    if (xmlhttp) {
      try {
        this.responseText = xmlhttp.responseText || "";
      } catch (e) {
        this.responseText = "";
      }
    }
    this.message = msg || ("HTTP request to " + url + " failed with status code " + this.status);
    this.stack = new Error(this.message).stack;
  }

  UnexpectedStatusException.prototype = Object.create(Error.prototype);
  UnexpectedStatusException.prototype.constructor = UnexpectedStatusException;
  UnexpectedStatusException.prototype.is4xx = function () {
    return this.status >= 400 && this.status < 500;
  };
  UnexpectedStatusException.prototype.is5xx = function () {
    return this.status >= 500 && this.status < 600;
  };

  function TimeoutException(ms) {
    this.name = "TimeoutException";
    this.message = "Request timed out" + (ms ? " after " + ms + " ms" : "");
    this.stack = new Error(this.message).stack;
  }

  TimeoutException.prototype = Object.create(Error.prototype);
  TimeoutException.prototype.constructor = TimeoutException;

  function BrowserOfflineException() {
    this.name = "BrowserOfflineException";
    this.message = "Request could not be completed because Zotero is offline";
    this.stack = new Error(this.message).stack;
  }

  BrowserOfflineException.prototype = Object.create(Error.prototype);
  BrowserOfflineException.prototype.constructor = BrowserOfflineException;

  function SecurityException(msg) {
    this.name = "SecurityException";
    this.message = msg || "Request failed with a security error";
    this.stack = new Error(this.message).stack;
  }

  SecurityException.prototype = Object.create(Error.prototype);
  SecurityException.prototype.constructor = SecurityException;

  function CancelledException() {
    this.name = "CancelledException";
    this.message = "Request cancelled";
    this.stack = new Error(this.message).stack;
  }

  CancelledException.prototype = Object.create(Error.prototype);
  CancelledException.prototype.constructor = CancelledException;

  function browserIsOffline() {
    try {
      if (globalThis.navigator && globalThis.navigator.onLine === false) return true;
    } catch (e) {}
    return false;
  }

  function httpError(res, spec) {
    var kind = res.errorKind || "network";
    if (kind === "timeout") return new TimeoutException(res.timeoutMs || spec.timeout);
    if (kind === "aborted") return new CancelledException();
    if (kind === "redirect") return new SecurityException("Redirect not allowed for " + spec.url);
    if (kind === "security") return new SecurityException("Request failed with a security error for " + spec.url);
    if (browserIsOffline()) return new BrowserOfflineException();
    return new SecurityException("Request failed for " + spec.url + (res.errorMessage ? ": " + res.errorMessage : ""));
  }

  function xhrShape(res, spec) {
    var bytes = new Uint8Array(res.body || new ArrayBuffer(0));
    var charset = spec.charset || charsetOf(res.headers) || "utf-8";
    var text = decodeText(bytes, charset);
    var responseType = spec.responseType || "";
    var response = text;
    if (responseType === "json") {
      try {
        response = text ? JSON.parse(text) : null;
      } catch (e) {
        response = null;
      }
    } else if (responseType === "arraybuffer") {
      response = bytesToArrayBuffer(bytes);
    } else if (responseType === "blob") {
      response = new Blob([bytes], { type: firstHeaderValue(res.headers, "content-type") || "" });
    } else if (responseType === "document") {
      response = null;
    }
    var headers = res.headers || {};
    return {
      status: res.status || 0,
      statusText: res.statusText || "",
      responseURL: res.url || spec.url,
      responseType: responseType,
      readyState: 4,
      response: response,
      responseText: text,
      channel: { status: 0, responseStatus: res.status || 0 },
      getResponseHeader: function (name) {
        return firstHeaderValue(headers, name);
      },
      getAllResponseHeaders: function () {
        var out = [];
        var keys = Object.keys(headers);
        for (var i = 0; i < keys.length; i++) {
          var lower = keys[i].toLowerCase();
          if (lower === "set-cookie") continue;
          var values = headers[keys[i]];
          out.push(lower + ": " + (Array.isArray(values) ? values.join(", ") : String(values)) + "\r\n");
        }
        return out.join("");
      },
    };
  }

  function isSuccessStatus(status, successCodes) {
    if (successCodes === false) return true;
    if (successCodes && typeof successCodes.length === "number") {
      for (var i = 0; i < successCodes.length; i++) {
        if (Number(successCodes[i]) === status) return true;
      }
      return false;
    }
    return (status >= 200 && status < 300) || status === 304;
  }

  function request(method, url, options) {
    options = options || {};
    var target = urlString(url);
    var headerPairs = headerPairsFrom(options.headers);
    var enc = null;
    if (options.body) enc = encodeBody(options.body, true);
    if (enc && enc.contentType && !pairsHas(headerPairs, "content-type")) {
      headerPairs.push(["Content-Type", enc.contentType]);
    }
    if (options.noCache) {
      if (!pairsHas(headerPairs, "cache-control")) headerPairs.push(["Cache-Control", "no-cache"]);
      if (!pairsHas(headerPairs, "pragma")) headerPairs.push(["Pragma", "no-cache"]);
    }
    var timeout = 60000;
    if (options.timeout !== undefined && options.timeout !== null) timeout = Number(options.timeout) || 0;
    var spec = {
      id: nextNetId(),
      method: String(method || "GET").toUpperCase(),
      url: target,
      headers: pairsToObject(headerPairs),
      body: enc ? enc.body : null,
      timeout: timeout,
      responseType: options.responseType ? String(options.responseType) : "",
      charset: options.responseCharset ? String(options.responseCharset) : "",
      redirect: options.followRedirects === false ? "manual" : "follow",
      credentials: "same-origin",
    };
    return H.netDo(spec).then(function (res) {
      var xmlhttp = xhrShape(res, spec);
      if (res.errorKind) throw httpError(res, spec);
      if (!isSuccessStatus(res.status || 0, options.successCodes)) {
        throw new UnexpectedStatusException(xmlhttp, target);
      }
      return xmlhttp;
    });
  }

  function doGet(url, onDone, responseCharset, _unused, requestHeaders) {
    if (browserIsOffline()) return false;
    var target = urlString(url);
    var xhr = new XMLHttpRequest();
    xhr.open("GET", target, true);
    if (responseCharset) xhr.overrideMimeType("text/plain; charset=" + responseCharset);
    if (requestHeaders) {
      for (var name in requestHeaders) xhr.setRequestHeader(name, requestHeaders[name]);
    }
    xhr.onreadystatechange = function () {
      if (xhr.readyState === 4 && onDone) onDone(xhr);
    };
    xhr.send(null);
    return xhr;
  }

  function doPost(url, body, onDone, headers, responseCharset) {
    if (browserIsOffline()) return false;
    var target = urlString(url);
    var xhr = new XMLHttpRequest();
    xhr.open("POST", target, true);
    if (responseCharset) xhr.overrideMimeType("text/plain; charset=" + responseCharset);
    var list = [];
    if (typeof headers === "string") {
      list.push(["Content-Type", headers]);
    } else if (headers) {
      for (var name in headers) list.push([name, String(headers[name])]);
    }
    if (!pairsHas(list, "content-type")) list.push(["Content-Type", "application/x-www-form-urlencoded"]);
    for (var i = 0; i < list.length; i++) xhr.setRequestHeader(list[i][0], list[i][1]);
    xhr.onreadystatechange = function () {
      if (xhr.readyState === 4 && onDone) onDone(xhr);
    };
    xhr.send(body === undefined || body === null ? null : body);
    return xhr;
  }

  var HTTP = {
    UnexpectedStatusException: UnexpectedStatusException,
    TimeoutException: TimeoutException,
    BrowserOfflineException: BrowserOfflineException,
    SecurityException: SecurityException,
    CancelledException: CancelledException,
    request: request,
    promise: function () {
      return request.apply(null, arguments);
    },
    doGet: doGet,
    doPost: doPost,
    browserIsOffline: browserIsOffline,
  };

  Zotero.HTTP = HTTP;

  globalThis.Headers = Headers;
  globalThis.Blob = Blob;
  globalThis.File = File;
  globalThis.FileReader = FileReader;
  globalThis.FormData = FormData;
  globalThis.Request = Request;
  globalThis.Response = Response;
  globalThis.XMLHttpRequest = XMLHttpRequest;
})();
