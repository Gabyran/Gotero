(function () {
  var X = __xpiInternals;
  var H = X.H;
  var noop = X.noop;

  function getGlobalForObject() {
    return globalThis;
  }

  function ConsoleAPI(options) {
    var prefix = (options && options.prefix) || "";
    this.prefix = prefix;
    this._options = options || {};
  }

  var consoleLevels = [
    "log",
    "debug",
    "info",
    "warn",
    "error",
    "trace",
    "group",
    "groupCollapsed",
    "groupEnd",
    "assert",
    "time",
    "timeEnd",
    "table",
    "dir",
    "dirxml",
    "count",
    "exception",
  ];

  consoleLevels.forEach(function (level) {
    ConsoleAPI.prototype[level] = function () {
      H.log(level, Array.prototype.map.call(arguments, String).join(" "));
    };
  });

  function FilePicker() {
    this.mode = 0;
    this.file = null;
    this.files = null;
    this.displayDirectory = null;
    this.defaultString = "";
    this.filterIndex = 0;
  }

  FilePicker.modeOpen = 0;
  FilePicker.modeOpenMultiple = 1;
  FilePicker.modeGetFolder = 2;
  FilePicker.modeSave = 3;
  FilePicker.returnOK = 0;
  FilePicker.returnCancel = 1;
  FilePicker.returnReplace = 2;

  FilePicker.prototype.init = noop;
  FilePicker.prototype.appendFilters = noop;
  FilePicker.prototype.appendFilter = noop;
  FilePicker.prototype.setDisplayDirectory = noop;
  FilePicker.prototype.shutdown = noop;
  FilePicker.prototype.show = function () {
    return FilePicker.returnCancel;
  };

  function FileUtilsFile(path) {
    var full = String(path);
    var i = Math.max(full.lastIndexOf("/"), full.lastIndexOf("\\"));
    this.path = full;
    this.leafName = i >= 0 ? full.slice(i + 1) : full;
    this.parent = { path: i > 0 ? full.slice(0, i) : "", leafName: "" };
  }

  FileUtilsFile.prototype.exists = function () {
    return false;
  };
  FileUtilsFile.prototype.isDirectory = function () {
    return false;
  };
  FileUtilsFile.prototype.isFile = function () {
    return false;
  };
  FileUtilsFile.prototype.normalize = noop;

  var FileUtils = {
    File: function (path) {
      return new FileUtilsFile(path);
    },
    getFile: function (key) {
      return new FileUtilsFile(String(key));
    },
    getDir: function (key) {
      return new FileUtilsFile(String(key));
    },
  };

  var XPCOMUtils = {
    defineLazyGetter: function (object, name, getter) {
      var value;
      var loaded = false;
      Object.defineProperty(object, name, {
        configurable: true,
        enumerable: true,
        get: function () {
          if (!loaded) {
            value = getter.call(object);
            loaded = true;
          }
          return value;
        },
        set: function (v) {
          value = v;
          loaded = true;
        },
      });
    },
    defineLazyModuleGetters: function (object, getters) {
      for (var name in getters) {
        if (!Object.prototype.hasOwnProperty.call(getters, name)) continue;
        XPCOMUtils.defineLazyGetter(object, name, getters[name]);
      }
    },
    defineLazyServiceGetter: function (object, name, contract, iface) {
      XPCOMUtils.defineLazyGetter(object, name, function () {
        return X.Services;
      });
    },
    defineConstant: function (object, name, value) {
      Object.defineProperty(object, name, { value: value, enumerable: true });
    },
    generateQI: function () {
      return function () {};
    },
    importLazyModule: function () {
      return {};
    },
    globalImport: function () {},
  };

  var hostInfo = H.info();
  var addon = {
    id: hostInfo.id,
    version: hostInfo.version,
    name: hostInfo.id,
    isActive: true,
    isSystem: false,
    type: "extension",
    userDisabled: false,
    appDisabled: false,
    isCompatible: hostInfo.isCompatible !== false,
    reload: function () {
      return Promise.resolve();
    },
    uninstall: function () {
      return Promise.resolve();
    },
  };

  var AddonManager = {
    STATE_AVAILABLE: 2,
    STATE_DOWNLOAD_FAILED: 8,
    STATE_INSTALLING: 7,
    STATE_INSTALLED: 4,
    getAddonByID: function (id) {
      return Promise.resolve(String(id) === addon.id ? addon : null);
    },
    getAddonBySyncGUID: function () {
      return Promise.resolve(null);
    },
    getAllAddons: function () {
      return Promise.resolve([addon]);
    },
    getInstallsByTypes: function () {
      return Promise.resolve([]);
    },
    getInstallForURL: function () {
      return Promise.resolve(null);
    },
    getInstallForFile: function () {
      return Promise.resolve(null);
    },
  };

  var ConcurrentCaller = function (options) {
    var opts = options || {};
    this.numConcurrent = Math.max(1, Number(opts.numConcurrent) || 1);
    this.stopOnError = !!opts.stopOnError;
    this.logger = typeof opts.logger === "function" ? opts.logger : noop;
    this.onError = typeof opts.onError === "function" ? opts.onError : noop;
    this._queue = [];
    this._active = 0;
    this._waiters = [];
    this._stopped = false;
  };

  ConcurrentCaller.prototype._pump = function () {
    while (!this._stopped && this._active < this.numConcurrent && this._queue.length) {
      this._run(this._queue.shift());
    }
    this._checkDone();
  };

  ConcurrentCaller.prototype._run = function (item) {
    var me = this;
    me._active++;
    Promise.resolve()
      .then(function () {
        return item.fn();
      })
      .then(
        function (value) {
          me._active--;
          item.resolve(value);
          me._pump();
        },
        function (err) {
          me._active--;
          try {
            me.onError(err);
          } catch (e) {
            me.logger(e);
          }
          item.reject(err);
          if (me.stopOnError) me.stop();
          else me._pump();
        }
      );
  };

  ConcurrentCaller.prototype._checkDone = function () {
    if (this._active !== 0) return;
    if (this._queue.length && !this._stopped) return;
    var waiters = this._waiters;
    this._waiters = [];
    for (var i = 0; i < waiters.length; i++) waiters[i]();
  };

  ConcurrentCaller.prototype.start = function (fn) {
    var me = this;
    if (this._stopped) return Promise.resolve();
    return new Promise(function (resolve, reject) {
      me._queue.push({ fn: fn, resolve: resolve, reject: reject });
      me._pump();
    });
  };

  ConcurrentCaller.prototype.add = ConcurrentCaller.prototype.start;

  ConcurrentCaller.prototype.wait = function () {
    var me = this;
    return new Promise(function (resolve) {
      if (me._active === 0 && (me._queue.length === 0 || me._stopped)) {
        resolve();
        return;
      }
      me._waiters.push(resolve);
    });
  };

  ConcurrentCaller.prototype.stop = function () {
    this._stopped = true;
    var queue = this._queue;
    this._queue = [];
    for (var i = 0; i < queue.length; i++) queue[i].resolve();
    this._checkDone();
  };

  var modules = {
    "chrome://zotero/content/zotero.mjs": { Zotero: X.Zotero, default: X.Zotero },
    "chrome://zotero/content/xpcom/zotero.js": { Zotero: X.Zotero },
    "resource://zotero/concurrentCaller.mjs": { ConcurrentCaller: ConcurrentCaller },
    "resource://gre/modules/Console.sys.mjs": { ConsoleAPI: ConsoleAPI },
    "resource://gre/modules/Console.jsm": { ConsoleAPI: ConsoleAPI },
    "resource://gre/modules/AddonManager.sys.mjs": { AddonManager: AddonManager },
    "resource://gre/modules/AddonManager.jsm": { AddonManager: AddonManager },
    "resource://gre/modules/Services.jsm": { Services: X.Services },
    "resource://gre/modules/Services.sys.mjs": { Services: X.Services },
    "resource://gre/modules/XPCOMUtils.jsm": { XPCOMUtils: XPCOMUtils },
    "resource://gre/modules/FileUtils.sys.mjs": { FileUtils: FileUtils },
    "resource://gre/modules/FileUtils.jsm": { FileUtils: FileUtils },
    "chrome://zotero/content/modules/filePicker.mjs": { FilePicker: FilePicker },
    "chrome://zotero/content/mergeItems.mjs": {
      mergeItems: function (item, otherItems) {
        var others = Array.isArray(otherItems) ? otherItems : otherItems ? [otherItems] : [];
        var saved = item && typeof item.saveTx === "function" ? item.saveTx() : null;
        return Promise.resolve(saved).then(function () {
          return X.Items.merge(item, others);
        });
      },
    },
    "chrome://zotero/content/actors/ActorManager.mjs": {
      ActorManager: { addObserver: noop, removeObserver: noop },
    },
  };

  var moduleCache = {};

  function loadModule(url, kind) {
    var name = String(url);
    if (Object.prototype.hasOwnProperty.call(moduleCache, name)) return moduleCache[name];
    var mod;
    if (Object.prototype.hasOwnProperty.call(modules, name)) {
      mod = modules[name];
    } else {
      H.missing(kind + ":" + name);
      mod = X.track("ChromeUtils." + kind + "(" + name + ")", {});
    }
    moduleCache[name] = mod;
    return mod;
  }

  X.ChromeUtils.getGlobalForObject = getGlobalForObject;
  X.ChromeUtils.import = function (url) {
    return loadModule(url, "import");
  };
  X.ChromeUtils.importESModule = function (url) {
    return loadModule(url, "importESModule");
  };
  X.ChromeUtils.registerWindowActor = function (name) {
    H.missing("ChromeUtils.registerWindowActor(" + String(name) + ")");
  };
  X.ChromeUtils.unregisterWindowActor = noop;
  X.ChromeUtils.now = function () {
    return Date.now();
  };
  X.Components.utils.getGlobalForObject = getGlobalForObject;
  X.Components.utils.import = X.ChromeUtils.import;
  X.Components.utils.importESModule = X.ChromeUtils.importESModule;

  var Cu = globalThis.Cu;
  if (Cu) {
    Cu.getGlobalForObject = getGlobalForObject;
    Cu.import = X.ChromeUtils.import;
    Cu.importESModule = X.ChromeUtils.importESModule;
  }

  function MutationObserver(callback) {
    this._callback = callback;
    this._targets = [];
  }
  MutationObserver.prototype.observe = function (target) {
    this._targets.push(target);
  };
  MutationObserver.prototype.disconnect = function () {
    this._targets = [];
  };
  MutationObserver.prototype.takeRecords = function () {
    return [];
  };

  var win = X.win;
  win.Event = globalThis.Event;
  win.CustomEvent = globalThis.CustomEvent;
  win.EventTarget = globalThis.EventTarget;
  win.AbortController = globalThis.AbortController;
  win.AbortSignal = globalThis.AbortSignal;
  win.MutationObserver = MutationObserver;
  win.requestAnimationFrame = globalThis.requestAnimationFrame;
  win.cancelAnimationFrame = globalThis.cancelAnimationFrame;
  win.structuredClone = globalThis.structuredClone;
  win.queueMicrotask = globalThis.queueMicrotask;
  win.performance = globalThis.performance;
  win.crypto = globalThis.crypto;
  var hostLocale = (typeof H === "object" && H && typeof H.locale === "function" && H.locale()) || "zh-CN";
  win.navigator = { userAgent: "Mozilla/5.0 (Macintosh) Gecko/20100101 Firefox/128.0", language: hostLocale, languages: [hostLocale] };
  win.atob = globalThis.atob;
  win.btoa = globalThis.btoa;
  win.TextEncoder = globalThis.TextEncoder;
  win.TextDecoder = globalThis.TextDecoder;
  win.URL = globalThis.URL;
  win.URLSearchParams = globalThis.URLSearchParams;
  X.doc.navigator = win.navigator;
  X.doc.defaultView = win;

  if (win.ZoteroPane && typeof win.ZoteroPane.itemPane === "undefined") {
    win.ZoteroPane.itemPane = X.track("ZoteroPane.itemPane", {
      _itemDetails: X.track("ZoteroPane.itemPane._itemDetails", {
        _header: null,
        querySelector: function () {
          return null;
        },
        querySelectorAll: function () {
          return [];
        },
      }),
    });
  }
  if (typeof win.ZoteroContextPane === "undefined") {
    win.ZoteroContextPane = X.track("ZoteroContextPane", { context: null });
  }

  X.Zotero.locale = hostLocale;
  X.Zotero.isWin = false;
  X.Zotero.isLinux = false;
  X.Zotero.isMac = true;
  X.Zotero.isPDFJS = false;
  X.Zotero.isReader = false;
  X.Zotero.isServer = false;
  X.Zotero.isRunner = false;
  X.Zotero.ftl = X.track("Zotero.ftl", {
    addResourceIds: noop,
    removeResourceIds: noop,
    formatValue: function (id) {
      return String(id);
    },
    formatValues: function (ids) {
      return Promise.resolve(
        (ids || []).map(function (id) {
          return String(id);
        })
      );
    },
  });

  X.ItemTreeManager.isCustomColumn = function (dataKey) {
    var key = String(dataKey);
    for (var i = 0; i < X.columns.length; i++) {
      if (X.columns[i].dataKey === key) return true;
    }
    return false;
  };

  X.ItemTreeManager.getCustomCellData = function (item, dataKey) {
    var key = String(dataKey);
    for (var i = 0; i < X.columns.length; i++) {
      if (X.columns[i].dataKey !== key) continue;
      var provider = X.columns[i].dataProvider;
      if (typeof provider !== "function") return "";
      var value = provider(item, key);
      if (value && typeof value.then === "function") {
        return Promise.resolve(value).then(
          function (v) {
            return v === undefined || v === null ? "" : String(v);
          },
          function (e) {
            H.log("error", "column " + key + ": " + String(e));
            return "";
          }
        );
      }
      return value === undefined || value === null ? "" : String(value);
    }
    return "";
  };

  var utilities = X.Utilities;

  function cleanDOI(text) {
    if (!text) return null;
    var match = String(text).match(/10\.[^\s\/]+\/[^\s]+/);
    if (!match) return null;
    var doi = match[0].replace(/[.,;:]+$/, "");
    while (doi.slice(-1) === ")" && doi.replace(/[^)]/g, "").length > doi.replace(/[^(]/g, "").length) {
      doi = doi.slice(0, -1);
    }
    return doi;
  }

  function trimInternal(text) {
    return String(text === undefined || text === null ? "" : text)
      .replace(/^\s+|\s+$/g, "")
      .replace(/\s+/g, " ");
  }

  var TITLE_SMALL_WORDS = {
    a: 1,
    an: 1,
    and: 1,
    as: 1,
    at: 1,
    but: 1,
    by: 1,
    for: 1,
    from: 1,
    in: 1,
    into: 1,
    nor: 1,
    of: 1,
    on: 1,
    onto: 1,
    or: 1,
    over: 1,
    per: 1,
    the: 1,
    to: 1,
    up: 1,
    via: 1,
    with: 1,
    vs: 1,
  };

  function capitalizeWord(word) {
    if (!word) return word;
    if (/^[A-Z0-9]{2,}$/.test(word)) return word;
    if (/[a-z][A-Z]/.test(word)) return word;
    return word.charAt(0).toUpperCase() + word.slice(1);
  }

  function capitalizeTitle(text, forceCap) {
    var s = String(text === undefined || text === null ? "" : text);
    var parts = s.split(/(\s+)/);
    var wordIndexes = [];
    for (var i = 0; i < parts.length; i++) {
      if (parts[i] && !/^\s+$/.test(parts[i])) wordIndexes.push(i);
    }
    for (var k = 0; k < wordIndexes.length; k++) {
      var idx = wordIndexes[k];
      var word = parts[idx];
      var lower = word.toLowerCase();
      var isFirst = k === 0;
      var isLast = k === wordIndexes.length - 1;
      if (!isFirst && !isLast && TITLE_SMALL_WORDS[lower] && !forceCap) {
        parts[idx] = lower;
        continue;
      }
      parts[idx] = capitalizeWord(word);
    }
    return parts.join("");
  }

  function sentenceCase(text) {
    var s = String(text === undefined || text === null ? "" : text);
    if (!s) return s;
    var lower = s.toLowerCase();
    var out = "";
    var capitalizeNext = true;
    for (var i = 0; i < lower.length; i++) {
      var ch = lower.charAt(i);
      out += capitalizeNext ? ch.toUpperCase() : ch;
      capitalizeNext = /[.!?\u3002\uff01\uff1f]/.test(ch) || ch === "\n";
      if (capitalizeNext && /\s/.test(lower.charAt(i + 1))) capitalizeNext = false;
      if (i === 0) capitalizeNext = false;
    }
    return out.charAt(0).toUpperCase() + out.slice(1);
  }

  function capitalize(text) {
    var s = String(text === undefined || text === null ? "" : text);
    return s ? s.charAt(0).toUpperCase() + s.slice(1) : s;
  }

  var OBJECT_KEY_CHARS = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ";

  function generateObjectKey() {
    var out = "";
    for (var i = 0; i < 8; i++) {
      out += OBJECT_KEY_CHARS.charAt(Math.floor(Math.random() * OBJECT_KEY_CHARS.length));
    }
    return out;
  }

  function removeDiacritics(text) {
    var s = String(text === undefined || text === null ? "" : text);
    try {
      return s.normalize("NFD").replace(/[\u0300-\u036f]/g, "");
    } catch (e) {
      return s;
    }
  }

  function capitalizeName(name) {
    if (!name) return name;
    var parts = String(name).split(/(\s+)/);
    for (var i = 0; i < parts.length; i++) {
      var part = parts[i];
      if (!part || /^\s+$/.test(part)) continue;
      part = part.replace(/(^|[-'\u2019])([a-z\u00e0-\u00ff])/g, function (m, sep, ch) {
        return sep + ch.toUpperCase();
      });
      parts[i] = capitalizeWord(part);
    }
    return parts.join("");
  }

  function htmlSpecialChars(text) {
    return String(text === undefined || text === null ? "" : text)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  var HTML_ENTITIES = {
    amp: "&",
    lt: "<",
    gt: ">",
    quot: '"',
    apos: "'",
    nbsp: "\u00a0",
    copy: "©",
    reg: "®",
    hellip: "…",
    mdash: "—",
    ndash: "–",
    lsquo: "‘",
    rsquo: "’",
    ldquo: "“",
    rdquo: "”",
  };

  function unescapeHTML(text) {
    return String(text === undefined || text === null ? "" : text).replace(
      /&(#x?[0-9a-fA-F]+|[a-zA-Z]+);/g,
      function (match, entity) {
        if (entity.charAt(0) === "#") {
          var code =
            entity.charAt(1) === "x" || entity.charAt(1) === "X"
              ? parseInt(entity.slice(2), 16)
              : parseInt(entity.slice(1), 10);
          if (!isNaN(code) && code >= 0 && code <= 0x10ffff) return String.fromCodePoint(code);
          return match;
        }
        var named = HTML_ENTITIES[entity.toLowerCase()];
        return named === undefined ? match : named;
      }
    );
  }

  function parseURL(url) {
    var href = String(url === undefined || url === null ? "" : url);
    var out = {
      href: href,
      protocol: "",
      username: "",
      password: "",
      host: "",
      hostname: "",
      port: "",
      path: "",
      pathname: "",
      search: "",
      query: "",
      hash: "",
    };
    var m = /^([a-zA-Z][a-zA-Z0-9+.-]*:)(?:\/\/([^\/?#]*))?([^?#]*)(\?[^#]*)?(#.*)?$/.exec(href);
    if (!m) {
      out.path = href;
      out.pathname = href;
      return out;
    }
    out.protocol = m[1] || "";
    var auth = m[2] || "";
    var at = auth.lastIndexOf("@");
    if (at >= 0) {
      var userinfo = auth.slice(0, at).split(":");
      out.username = userinfo[0] || "";
      out.password = userinfo.length > 1 ? userinfo.slice(1).join(":") : "";
      auth = auth.slice(at + 1);
    }
    out.host = auth;
    var colon = auth.lastIndexOf(":");
    if (colon > 0) {
      out.hostname = auth.slice(0, colon);
      out.port = auth.slice(colon + 1);
    } else {
      out.hostname = auth;
    }
    out.path = m[3] || "/";
    out.pathname = out.path;
    out.search = m[4] || "";
    out.query = out.search ? out.search.slice(1) : "";
    out.hash = m[5] || "";
    return out;
  }

  function byteLength(text) {
    var s = String(text === undefined || text === null ? "" : text);
    var bytes = 0;
    for (var i = 0; i < s.length; i++) {
      var c = s.charCodeAt(i);
      if (c < 0x80) bytes += 1;
      else if (c < 0x800) bytes += 2;
      else if (c >= 0xd800 && c <= 0xdbff) {
        bytes += 4;
        i++;
      } else bytes += 3;
    }
    return bytes;
  }

  utilities.cleanDOI = cleanDOI;
  utilities.trimInternal = trimInternal;
  utilities.capitalizeTitle = capitalizeTitle;
  utilities.sentenceCase = sentenceCase;
  utilities.capitalize = capitalize;
  utilities.capitalizeName = capitalizeName;
  utilities.generateObjectKey = generateObjectKey;
  utilities.removeDiacritics = removeDiacritics;
  utilities.htmlSpecialChars = htmlSpecialChars;
  utilities.unescapeHTML = unescapeHTML;
  utilities.parseURL = parseURL;

  var internal = utilities.Internal;
  if (internal) {
    internal.byteLength = byteLength;
  }
})();