(function () {
  var g = globalThis;
  var H = __host;

  function def(name, value) {
    if (typeof g[name] === "undefined") g[name] = value;
  }

  function isFunction(v) {
    return typeof v === "function";
  }

  var hasOwn = Object.prototype.hasOwnProperty;

  if (typeof g.self === "undefined") g.self = g;

  if (typeof g.WeakRef === "undefined") {
    function WeakRef(target) {
      if (!(this instanceof WeakRef)) throw new TypeError("Failed to construct 'WeakRef'");
      this._target = target;
    }
    WeakRef.prototype.deref = function () {
      return this._target;
    };
    g.WeakRef = WeakRef;
  }

  if (typeof g.FinalizationRegistry === "undefined") {
    function FinalizationRegistry(cleanup) {
      if (!(this instanceof FinalizationRegistry)) {
        throw new TypeError("Failed to construct 'FinalizationRegistry'");
      }
      this._cleanup = cleanup;
    }
    FinalizationRegistry.prototype.register = function () {};
    FinalizationRegistry.prototype.unregister = function () {};
    FinalizationRegistry.prototype.cleanupSome = function () {};
    g.FinalizationRegistry = FinalizationRegistry;
  }

  function invalidCharacterError(msg) {
    var err = new Error(msg);
    err.name = "InvalidCharacterError";
    return err;
  }

  function dataCloneError(msg) {
    var err = new Error(msg || "DataCloneError");
    err.name = "DataCloneError";
    return err;
  }

  function encodeFormChar(c) {
    if (/[A-Za-z0-9*\-._]/.test(c)) return c;
    if (c === " ") return "+";
    return encodeURIComponent(c).replace(/[!'()~]/g, function (ch) {
      return "%" + ch.charCodeAt(0).toString(16).toUpperCase();
    });
  }

  function formEncode(value) {
    var s = String(value);
    var out = "";
    for (var i = 0; i < s.length; i++) out += encodeFormChar(s.charAt(i));
    return out;
  }

  function formDecode(value) {
    var s = String(value).replace(/\+/g, " ");
    try {
      return decodeURIComponent(s);
    } catch (e) {
      return s.replace(/%([0-9A-Fa-f]{2})/g, function (m, hex) {
        return String.fromCharCode(parseInt(hex, 16));
      });
    }
  }

  function eachItem(iterable, fn) {
    if (iterable && typeof Symbol !== "undefined" && iterable[Symbol.iterator]) {
      var it = iterable[Symbol.iterator]();
      var step = it.next();
      while (!step.done) {
        fn(step.value);
        step = it.next();
      }
      return;
    }
    if (iterable && typeof iterable.length === "number") {
      for (var i = 0; i < iterable.length; i++) fn(iterable[i]);
      return;
    }
    if (iterable && typeof iterable === "object") {
      for (var k in iterable) {
        if (hasOwn.call(iterable, k)) fn([k, iterable[k]]);
      }
    }
  }

  if (typeof g.URLSearchParams === "undefined") {
    function URLSearchParams(init) {
      if (!(this instanceof URLSearchParams)) {
        throw new TypeError("Failed to construct 'URLSearchParams'");
      }
      this._pairs = [];
      if (init === undefined || init === null) return;
      if (typeof init === "string") {
        var s = init.charAt(0) === "?" ? init.slice(1) : init;
        if (!s) return;
        var chunks = s.split("&");
        for (var i = 0; i < chunks.length; i++) {
          var chunk = chunks[i];
          if (!chunk) continue;
          var eq = chunk.indexOf("=");
          var name = eq < 0 ? chunk : chunk.slice(0, eq);
          var val = eq < 0 ? "" : chunk.slice(eq + 1);
          this._pairs.push([formDecode(name), formDecode(val)]);
        }
        return;
      }
      if (init instanceof URLSearchParams) {
        this._pairs = init._pairs.slice();
        return;
      }
      var self = this;
      eachItem(init, function (pair) {
        if (pair && typeof pair === "object" && typeof pair.length === "number") {
          self.append(pair[0], pair[1]);
        } else {
          self.append(pair);
        }
      });
    }

    URLSearchParams.prototype.append = function (name, value) {
      this._pairs.push([String(name), String(value)]);
    };

    URLSearchParams.prototype.delete = function (name) {
      var key = String(name);
      this._pairs = this._pairs.filter(function (p) {
        return p[0] !== key;
      });
    };

    URLSearchParams.prototype.get = function (name) {
      var key = String(name);
      for (var i = 0; i < this._pairs.length; i++) {
        if (this._pairs[i][0] === key) return this._pairs[i][1];
      }
      return null;
    };

    URLSearchParams.prototype.getAll = function (name) {
      var key = String(name);
      var out = [];
      for (var i = 0; i < this._pairs.length; i++) {
        if (this._pairs[i][0] === key) out.push(this._pairs[i][1]);
      }
      return out;
    };

    URLSearchParams.prototype.has = function (name) {
      return this.get(name) !== null;
    };

    URLSearchParams.prototype.set = function (name, value) {
      var key = String(name);
      var val = String(value);
      var out = [];
      var done = false;
      for (var i = 0; i < this._pairs.length; i++) {
        if (this._pairs[i][0] === key) {
          if (!done) out.push([key, val]);
          done = true;
          continue;
        }
        out.push(this._pairs[i]);
      }
      if (!done) out.push([key, val]);
      this._pairs = out;
    };

    URLSearchParams.prototype.sort = function () {
      var indexed = this._pairs.map(function (p, i) {
        return { pair: p, i: i };
      });
      indexed.sort(function (a, b) {
        if (a.pair[0] < b.pair[0]) return -1;
        if (a.pair[0] > b.pair[0]) return 1;
        return a.i - b.i;
      });
      this._pairs = indexed.map(function (e) {
        return e.pair;
      });
    };

    URLSearchParams.prototype.forEach = function (cb, thisArg) {
      var pairs = this._pairs.slice();
      for (var i = 0; i < pairs.length; i++) {
        cb.call(thisArg, pairs[i][1], pairs[i][0], this);
      }
    };

    URLSearchParams.prototype.keys = function () {
      return this._pairs.map(function (p) {
        return p[0];
      });
    };

    URLSearchParams.prototype.values = function () {
      return this._pairs.map(function (p) {
        return p[1];
      });
    };

    URLSearchParams.prototype.entries = function () {
      return this._pairs.map(function (p) {
        return [p[0], p[1]];
      });
    };

    URLSearchParams.prototype[Symbol.iterator] = function () {
      return this.entries()[Symbol.iterator]();
    };

    URLSearchParams.prototype.toString = function () {
      return this._pairs
        .map(function (p) {
          return formEncode(p[0]) + "=" + formEncode(p[1]);
        })
        .join("&");
    };

    g.URLSearchParams = URLSearchParams;
  }

  if (typeof g.URL === "undefined") {
    function URL(url, base) {
      if (!(this instanceof URL)) {
        throw new TypeError("Failed to construct 'URL': Please use the 'new' operator.");
      }
      var hasBase = base !== undefined && base !== null;
      var parts = H.urlParse(String(url), hasBase ? String(base) : "");
      if (!parts) throw new TypeError("Invalid URL: " + String(url));
      this._parts = parts;
      this._hash = parts.hash;
      this.searchParams = new g.URLSearchParams(parts.search);
    }

    function urlGet(key) {
      return function () {
        return this._parts[key];
      };
    }

    Object.defineProperty(URL.prototype, "protocol", { get: urlGet("protocol"), enumerable: true });
    Object.defineProperty(URL.prototype, "username", { get: urlGet("username"), enumerable: true });
    Object.defineProperty(URL.prototype, "password", { get: urlGet("password"), enumerable: true });
    Object.defineProperty(URL.prototype, "host", { get: urlGet("host"), enumerable: true });
    Object.defineProperty(URL.prototype, "hostname", { get: urlGet("hostname"), enumerable: true });
    Object.defineProperty(URL.prototype, "port", { get: urlGet("port"), enumerable: true });
    Object.defineProperty(URL.prototype, "pathname", { get: urlGet("pathname"), enumerable: true });
    Object.defineProperty(URL.prototype, "origin", { get: urlGet("origin"), enumerable: true });

    Object.defineProperty(URL.prototype, "search", {
      get: function () {
        var q = this.searchParams.toString();
        return q ? "?" + q : "";
      },
      set: function (value) {
        this.searchParams = new g.URLSearchParams(String(value));
      },
      enumerable: true,
    });

    Object.defineProperty(URL.prototype, "hash", {
      get: function () {
        return this._hash;
      },
      set: function (value) {
        var s = String(value);
        if (!s) {
          this._hash = "";
          return;
        }
        this._hash = s.charAt(0) === "#" ? s : "#" + s;
      },
      enumerable: true,
    });

    Object.defineProperty(URL.prototype, "href", {
      get: function () {
        var base = this._parts.href;
        var cut = base.length;
        var q = base.indexOf("?");
        var h = base.indexOf("#");
        if (q >= 0 && q < cut) cut = q;
        if (h >= 0 && h < cut) cut = h;
        return base.slice(0, cut) + this.search + this.hash;
      },
      set: function (value) {
        var parts = H.urlParse(String(value), "");
        if (!parts) throw new TypeError("Invalid URL: " + String(value));
        this._parts = parts;
        this._hash = parts.hash;
        this.searchParams = new g.URLSearchParams(parts.search);
      },
      enumerable: true,
    });

    URL.prototype.toString = function () {
      return this.href;
    };

    URL.prototype.toJSON = function () {
      return this.href;
    };

    URL.createObjectURL = function () {
      return "blob:gotero/" + Math.random().toString(16).slice(2);
    };

    URL.revokeObjectURL = function () {};

    URL.canParse = function (url, base) {
      var hasBase = base !== undefined && base !== null;
      return H.urlParse(String(url), hasBase ? String(base) : "") !== null;
    };

    g.URL = URL;
  }

  var IntlObj = g.Intl;
  if (typeof IntlObj === "undefined" || IntlObj === null) {
    IntlObj = {};
    g.Intl = IntlObj;
  }

  function normalizeLocale(locales) {
    if (locales === undefined || locales === null) return "zh-CN";
    if (typeof locales === "string") return locales || "zh-CN";
    if (typeof locales === "object" && typeof locales.length === "number") {
      for (var i = 0; i < locales.length; i++) {
        var tag = String(locales[i] === undefined || locales[i] === null ? "" : locales[i]).trim();
        if (tag) return tag;
      }
    }
    return "zh-CN";
  }

  function isZh(locale) {
    return /^zh/i.test(String(locale));
  }

  if (typeof IntlObj.getCanonicalLocales === "undefined") {
    IntlObj.getCanonicalLocales = function (locales) {
      var out = [];
      eachItem(locales === undefined ? [] : typeof locales === "string" ? [locales] : locales, function (tag) {
        var t = String(tag === undefined || tag === null ? "" : tag).replace(/_/g, "-");
        if (!t) throw new RangeError("Invalid language tag: " + tag);
        if (typeof IntlObj.Locale === "function") {
          try {
            t = new IntlObj.Locale(t).toString();
          } catch (e) {}
        }
        out.push(t);
      });
      return out;
    };
  }

  var EN_MONTHS = [
    "January",
    "February",
    "March",
    "April",
    "May",
    "June",
    "July",
    "August",
    "September",
    "October",
    "November",
    "December",
  ];
  var EN_MONTHS_SHORT = [
    "Jan",
    "Feb",
    "Mar",
    "Apr",
    "May",
    "Jun",
    "Jul",
    "Aug",
    "Sep",
    "Oct",
    "Nov",
    "Dec",
  ];
  var ZH_WEEKDAYS = ["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"];
  var EN_WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  var EN_WEEKDAYS_SHORT = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];

  function pad2(n) {
    return n < 10 ? "0" + n : String(n);
  }

  function toDate(value) {
    if (value === undefined) return new Date();
    if (value instanceof Date) return value;
    return new Date(value);
  }

  if (typeof IntlObj.DateTimeFormat === "undefined") {
    function DateTimeFormat(locales, options) {
      if (!(this instanceof DateTimeFormat)) return new DateTimeFormat(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
    }

    DateTimeFormat.prototype._parts = function (value) {
      var o = this._options;
      var zh = isZh(this._locale);
      var d = toDate(value);
      if (isNaN(d.getTime())) throw new RangeError("Invalid time value");
      var hasDate = o.year !== undefined || o.month !== undefined || o.day !== undefined;
      var hasTime = o.hour !== undefined || o.minute !== undefined || o.second !== undefined;
      if (!hasDate && !hasTime && !o.dateStyle && !o.timeStyle) hasDate = true;
      if (o.dateStyle) hasDate = true;
      if (o.timeStyle) hasTime = true;
      var parts = [];
      var weekday = o.weekday;
      if (!weekday && (o.dateStyle === "full" || o.dateStyle === "long")) weekday = "long";
      if (weekday) {
        var wd = zh
          ? ZH_WEEKDAYS[d.getDay()]
          : weekday === "short"
            ? EN_WEEKDAYS_SHORT[d.getDay()]
            : EN_WEEKDAYS[d.getDay()];
        parts.push({ type: "weekday", value: wd });
        parts.push({ type: "literal", value: zh ? "" : ", " });
      }
      var y = d.getFullYear();
      var mo = d.getMonth() + 1;
      var day = d.getDate();
      var monthStyle = o.month || (hasDate ? "numeric" : undefined);
      var dayStyle = o.day || (hasDate ? "numeric" : undefined);
      var yearStyle = o.year || (hasDate ? "numeric" : undefined);
      var monthText = "";
      if (monthStyle === "long") monthText = zh ? String(mo) : EN_MONTHS[mo - 1];
      else if (monthStyle === "short") monthText = zh ? String(mo) : EN_MONTHS_SHORT[mo - 1];
      else if (monthStyle === "2-digit") monthText = pad2(mo);
      else if (monthStyle) monthText = String(mo);
      var dayText = dayStyle === "2-digit" ? pad2(day) : String(day);
      var yearText = yearStyle === "2-digit" ? pad2(y % 100) : String(y);
      if (zh) {
        var longMonth = monthStyle === "long" || monthStyle === "short";
        if (yearStyle) parts.push({ type: "year", value: yearText });
        if (yearStyle && longMonth) parts.push({ type: "literal", value: "年" });
        if (yearStyle && !longMonth && (monthStyle || dayStyle)) {
          parts.push({ type: "literal", value: "/" });
        }
        if (monthStyle) parts.push({ type: "month", value: longMonth ? String(mo) : monthText });
        if (monthStyle && longMonth) parts.push({ type: "literal", value: "月" });
        if (monthStyle && dayStyle && !longMonth) parts.push({ type: "literal", value: "/" });
        if (dayStyle) parts.push({ type: "day", value: dayText });
        if (dayStyle && longMonth) parts.push({ type: "literal", value: "日" });
      } else {
        if (monthStyle) parts.push({ type: "month", value: monthText });
        if (monthStyle && dayStyle) parts.push({ type: "literal", value: "/" });
        if (dayStyle) parts.push({ type: "day", value: dayText });
        if (yearStyle && (monthStyle || dayStyle)) parts.push({ type: "literal", value: "/" });
        if (yearStyle) parts.push({ type: "year", value: yearText });
      }
      if (hasTime) {
        var hour12 = o.hour12 === true;
        var hour = d.getHours();
        var suffix = "";
        if (hour12) {
          suffix = hour < 12 ? "AM" : "PM";
          hour = hour % 12 || 12;
        }
        var hourText = o.hour === "2-digit" || hour12 || zh ? pad2(hour) : String(hour);
        if (parts.length) parts.push({ type: "literal", value: " " });
        parts.push({ type: "hour", value: hourText });
        parts.push({ type: "literal", value: ":" });
        parts.push({ type: "minute", value: pad2(d.getMinutes()) });
        if (o.second !== undefined) {
          parts.push({ type: "literal", value: ":" });
          parts.push({ type: "second", value: pad2(d.getSeconds()) });
        }
        if (suffix) {
          parts.push({ type: "literal", value: " " });
          parts.push({ type: "dayPeriod", value: suffix });
        }
      }
      return parts;
    };

    DateTimeFormat.prototype.formatToParts = function (value) {
      return this._parts(value);
    };

    DateTimeFormat.prototype.format = function (value) {
      var parts = this._parts(value);
      var out = "";
      for (var i = 0; i < parts.length; i++) out += parts[i].value;
      return out;
    };

    DateTimeFormat.prototype.formatRange = function (start, end) {
      return this.format(start) + " – " + this.format(end);
    };

    DateTimeFormat.prototype.formatRangeToParts = function (start, end) {
      return [
        { type: "element", value: this.format(start), source: "startRange" },
        { type: "literal", value: " – " },
        { type: "element", value: this.format(end), source: "endRange" },
      ];
    };

    DateTimeFormat.prototype.resolvedOptions = function () {
      var o = this._options;
      var out = {
        locale: this._locale,
        calendar: "gregory",
        numberingSystem: "latn",
        timeZone: o.timeZone || "UTC",
      };
      for (var k in o) {
        if (hasOwn.call(o, k)) out[k] = o[k];
      }
      return out;
    };

    DateTimeFormat.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.DateTimeFormat = DateTimeFormat;
  }

  function groupDigits(text) {
    var dot = text.indexOf(".");
    var intPart = dot < 0 ? text : text.slice(0, dot);
    var rest = dot < 0 ? "" : text.slice(dot);
    var out = "";
    var count = 0;
    for (var i = intPart.length - 1; i >= 0; i--) {
      out = intPart.charAt(i) + out;
      count++;
      if (count % 3 === 0 && i > 0) out = "," + out;
    }
    return out + rest;
  }

  var CURRENCY_SYMBOLS = {
    CNY: "¥",
    RMB: "¥",
    USD: "$",
    EUR: "€",
    GBP: "£",
    JPY: "JP¥",
    KRW: "₩",
    HKD: "HK$",
    TWD: "NT$",
    AUD: "A$",
    CAD: "CA$",
    INR: "₹",
    RUB: "₽",
  };

  if (typeof IntlObj.NumberFormat === "undefined") {
    function NumberFormat(locales, options) {
      if (!(this instanceof NumberFormat)) return new NumberFormat(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
      var o = this._options;
      if (o.style === "currency") {
        this._min = o.minimumFractionDigits !== undefined ? o.minimumFractionDigits : 2;
        this._max =
          o.maximumFractionDigits !== undefined ? o.maximumFractionDigits : Math.max(this._min, 2);
      } else {
        this._min = o.minimumFractionDigits !== undefined ? o.minimumFractionDigits : 0;
        this._max =
          o.maximumFractionDigits !== undefined
            ? o.maximumFractionDigits
            : o.style === "percent"
              ? 0
              : 3;
      }
    }

    NumberFormat.prototype.format = function (value) {
      var o = this._options;
      var x = Number(value);
      if (isNaN(x)) return "NaN";
      if (x === Infinity) return "∞";
      if (x === -Infinity) return "-∞";
      var sign = x < 0 ? "-" : o.signDisplay === "always" ? "+" : "";
      x = Math.abs(x);
      if (o.style === "percent") x = x * 100;
      var fixed = x.toFixed(Math.min(Math.max(this._max, this._min), 20));
      var dot = fixed.indexOf(".");
      if (dot >= 0) {
        var intPart = fixed.slice(0, dot);
        var frac = fixed.slice(dot + 1);
        while (frac.length > this._min && frac.charAt(frac.length - 1) === "0") {
          frac = frac.slice(0, -1);
        }
        fixed = frac ? intPart + "." + frac : intPart;
      }
      if (o.useGrouping !== false) fixed = groupDigits(fixed);
      var prefix = "";
      var suffix = "";
      if (o.style === "percent") suffix = "%";
      if (o.style === "currency") {
        var sym =
          o.currencyDisplay === "code"
            ? o.currency || ""
            : CURRENCY_SYMBOLS[o.currency] || o.currency || "";
        if (isZh(this._locale)) {
          prefix = sym;
        } else {
          prefix = sym;
        }
      }
      return sign + prefix + fixed + suffix;
    };

    NumberFormat.prototype.formatToParts = function (value) {
      return [{ type: "literal", value: this.format(value) }];
    };

    NumberFormat.prototype.resolvedOptions = function () {
      var o = this._options;
      var out = {
        locale: this._locale,
        numberingSystem: "latn",
        minimumIntegerDigits: 1,
        minimumFractionDigits: this._min,
        maximumFractionDigits: this._max,
        useGrouping: o.useGrouping !== false,
      };
      for (var k in o) {
        if (hasOwn.call(o, k)) out[k] = o[k];
      }
      return out;
    };

    NumberFormat.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.NumberFormat = NumberFormat;
  }

  function compareStrings(a, b, options) {
    var o = options || {};
    var sensitivity = o.sensitivity || "variant";
    var numeric = !!o.numeric;
    if (sensitivity === "base") {
      a = a.toLowerCase();
      b = b.toLowerCase();
    } else if (sensitivity === "accent") {
      a = a.toLowerCase();
      b = b.toLowerCase();
    }
    if (a === b) return 0;
    if (!numeric) return a < b ? -1 : 1;
    var sa = a.match(/\d+|\D+/g) || [];
    var sb = b.match(/\d+|\D+/g) || [];
    for (var i = 0; i < Math.min(sa.length, sb.length); i++) {
      var x = sa[i];
      var y = sb[i];
      var xn = /^\d+$/.test(x);
      var yn = /^\d+$/.test(y);
      if (xn && yn) {
        var nx = parseInt(x, 10);
        var ny = parseInt(y, 10);
        if (nx !== ny) return nx < ny ? -1 : 1;
      } else if (x !== y) {
        return x < y ? -1 : 1;
      }
    }
    if (sa.length === sb.length) return 0;
    return sa.length < sb.length ? -1 : 1;
  }

  if (typeof IntlObj.Collator === "undefined") {
    function Collator(locales, options) {
      if (!(this instanceof Collator)) return new Collator(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
      var opts = this._options;
      this.compare = function (a, b) {
        return compareStrings(String(a), String(b), opts);
      };
    }

    Collator.prototype.compare = function (a, b) {
      return compareStrings(String(a), String(b), this._options);
    };

    Collator.prototype.resolvedOptions = function () {
      var o = this._options;
      return {
        locale: this._locale,
        usage: o.usage || "sort",
        sensitivity: o.sensitivity || "variant",
        ignorePunctuation: !!o.ignorePunctuation,
        numeric: !!o.numeric,
        caseFirst: o.caseFirst || "false",
      };
    };

    Collator.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.Collator = Collator;
  }

  if (typeof IntlObj.PluralRules === "undefined") {
    function PluralRules(locales, options) {
      if (!(this instanceof PluralRules)) return new PluralRules(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
    }

    PluralRules.prototype.select = function (value) {
      var n = Number(value);
      if (isZh(this._locale)) return "other";
      if (this._options.type === "ordinal") {
        var abs = Math.abs(n) % 100;
        if (abs === 1) return "one";
        if (abs === 2) return "two";
        if (abs === 3) return "few";
        return "other";
      }
      if (n === 1) return "one";
      return "other";
    };

    PluralRules.prototype.selectRange = function (start, end) {
      var a = this.select(start);
      var b = this.select(end);
      return a === b ? a : "other";
    };

    PluralRules.prototype.resolvedOptions = function () {
      return {
        locale: this._locale,
        type: this._options.type || "cardinal",
        pluralCategories: isZh(this._locale) ? ["other"] : ["one", "other"],
        minimumIntegerDigits: 1,
        minimumFractionDigits: 0,
        maximumFractionDigits: 3,
      };
    };

    PluralRules.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.PluralRules = PluralRules;
  }

  var REGION_NAMES = {
    CN: "中国",
    US: "美国",
    GB: "英国",
    UK: "英国",
    JP: "日本",
    DE: "德国",
    FR: "法国",
    IT: "意大利",
    ES: "西班牙",
    CA: "加拿大",
    AU: "澳大利亚",
    RU: "俄罗斯",
    KR: "韩国",
    IN: "印度",
    BR: "巴西",
    NL: "荷兰",
    SE: "瑞典",
    CH: "瑞士",
    SG: "新加坡",
    TW: "台湾",
    HK: "香港",
  };

  var LANGUAGE_NAMES = {
    zh: "中文",
    en: "英语",
    ja: "日语",
    ko: "韩语",
    de: "德语",
    fr: "法语",
    es: "西班牙语",
    it: "意大利语",
    ru: "俄语",
    pt: "葡萄牙语",
  };

  if (typeof IntlObj.DisplayNames === "undefined") {
    function DisplayNames(locales, options) {
      if (!(this instanceof DisplayNames)) return new DisplayNames(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
      if (!this._options.type) throw new TypeError("DisplayNames: type is required");
    }

    DisplayNames.prototype.of = function (code) {
      var key = String(code);
      var type = this._options.type;
      if (type === "region") {
        var region = REGION_NAMES[key.toUpperCase()];
        if (region) return region;
      } else if (type === "language") {
        var lang = LANGUAGE_NAMES[key.split("-")[0].toLowerCase()];
        if (lang) return lang;
      } else if (type === "currency") {
        return key.toUpperCase();
      }
      return key;
    };

    DisplayNames.prototype.resolvedOptions = function () {
      return {
        locale: this._locale,
        style: this._options.style || "long",
        type: this._options.type,
        fallback: this._options.fallback || "code",
      };
    };

    DisplayNames.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.DisplayNames = DisplayNames;
  }

  if (typeof IntlObj.ListFormat === "undefined") {
    function ListFormat(locales, options) {
      if (!(this instanceof ListFormat)) return new ListFormat(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
    }

    ListFormat.prototype.formatToParts = function (list) {
      var items = [];
      eachItem(list === undefined || list === null ? [] : list, function (v) {
        items.push(String(v));
      });
      var zh = isZh(this._locale);
      var word =
        this._options.type === "disjunction" ? (zh ? "或" : "or") : zh ? "和" : "and";
      var out = [];
      for (var i = 0; i < items.length; i++) {
        if (i > 0) {
          var isLast = i === items.length - 1;
          var sep;
          if (zh) sep = isLast ? word : "、";
          else if (isLast) sep = (items.length > 2 ? "," : "") + " " + word + " ";
          else sep = ", ";
          out.push({ type: "literal", value: sep });
        }
        out.push({ type: "element", value: items[i] });
      }
      return out;
    };

    ListFormat.prototype.format = function (list) {
      var parts = this.formatToParts(list);
      var out = "";
      for (var i = 0; i < parts.length; i++) out += parts[i].value;
      return out;
    };

    ListFormat.prototype.resolvedOptions = function () {
      return {
        locale: this._locale,
        type: this._options.type || "conjunction",
        style: this._options.style || "long",
      };
    };

    ListFormat.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.ListFormat = ListFormat;
  }

  if (typeof IntlObj.Locale === "undefined") {
    function Locale(tag, options) {
      if (!(this instanceof Locale)) throw new TypeError("Failed to construct 'Locale'");
      var raw = String(tag === undefined || tag === null ? "zh-CN" : tag).replace(/_/g, "-");
      var bits = raw.split("-");
      this.language = (bits[0] || "zh").toLowerCase();
      this.script = "";
      this.region = "";
      this.calendar = "gregory";
      this.numberingSystem = "latn";
      this.hourCycle = "h23";
      this.caseFirst = "locale";
      this.numeric = false;
      for (var i = 1; i < bits.length; i++) {
        var p = bits[i];
        if (/^[A-Za-z]{4}$/.test(p) && !this.script) {
          this.script = p.charAt(0).toUpperCase() + p.slice(1).toLowerCase();
        } else if (/^([A-Za-z]{2}|[0-9]{3})$/.test(p) && !this.region) {
          this.region = p.toUpperCase();
        }
      }
      var opts = options || {};
      if (opts.calendar) this.calendar = String(opts.calendar);
      if (opts.numberingSystem) this.numberingSystem = String(opts.numberingSystem);
      if (opts.hourCycle) this.hourCycle = String(opts.hourCycle);
      if (opts.caseFirst) this.caseFirst = String(opts.caseFirst);
      if (opts.numeric !== undefined) this.numeric = !!opts.numeric;
      this.baseName =
        this.language + (this.script ? "-" + this.script : "") + (this.region ? "-" + this.region : "");
    }

    Locale.prototype.toString = function () {
      return this.baseName;
    };

    Locale.prototype.maximize = function () {
      return new Locale(this.baseName);
    };

    Locale.prototype.minimize = function () {
      return new Locale(this.language + (this.region ? "-" + this.region : ""));
    };

    Locale.prototype.resolvedOptions = function () {
      return {
        locale: this.baseName,
        calendar: this.calendar,
        numberingSystem: this.numberingSystem,
        hourCycle: this.hourCycle,
        caseFirst: this.caseFirst,
        numeric: this.numeric,
      };
    };

    IntlObj.Locale = Locale;
  }

  if (typeof IntlObj.Segmenter === "undefined") {
    function segIsCJK(ch) {
      var c = ch.charCodeAt(0);
      return (
        (c >= 0x4e00 && c <= 0x9fff) ||
        (c >= 0x3400 && c <= 0x4dbf) ||
        (c >= 0x3040 && c <= 0x30ff) ||
        (c >= 0xac00 && c <= 0xd7af) ||
        (c >= 0xf900 && c <= 0xfaff)
      );
    }

    function segmentGraphemes(s) {
      var chars = Array.from(s);
      var out = [];
      var index = 0;
      for (var i = 0; i < chars.length; i++) {
        out.push({ segment: chars[i], index: index, input: s });
        index += chars[i].length;
      }
      return out;
    }

    function segmentWords(s) {
      var out = [];
      var i = 0;
      while (i < s.length) {
        var ch = s.charAt(i);
        if (segIsCJK(ch)) {
          out.push({ segment: ch, index: i, input: s, isWordLike: true });
          i++;
          continue;
        }
        var re;
        if (/[A-Za-z0-9_]/.test(ch)) re = /^[A-Za-z0-9_'\u2019-]+/;
        else if (/\s/.test(ch)) re = /^\s+/;
        else re = /^[^\sA-Za-z0-9_\u4e00-\u9fff]+/;
        var rest = s.slice(i);
        var m = re.exec(rest);
        var seg = m ? m[0] : ch;
        var wordLike = /[A-Za-z0-9_]/.test(seg.charAt(0));
        out.push({ segment: seg, index: i, input: s, isWordLike: wordLike });
        i += seg.length;
      }
      return out;
    }

    function segmentSentences(s) {
      var out = [];
      var re = /[^.!?\u3002\uff01\uff1f]*[.!?\u3002\uff01\uff1f]+|[^.!?\u3002\uff01\uff1f]+$/g;
      var m;
      while ((m = re.exec(s)) !== null) {
        if (!m[0]) break;
        out.push({ segment: m[0], index: m.index, input: s });
        if (m.index === re.lastIndex) re.lastIndex++;
      }
      if (!out.length && s) out.push({ segment: s, index: 0, input: s });
      return out;
    }

    function Segmenter(locales, options) {
      if (!(this instanceof Segmenter)) return new Segmenter(locales, options);
      this._locale = normalizeLocale(locales);
      this._options = options || {};
      this._granularity = this._options.granularity || "grapheme";
    }

    Segmenter.prototype.resolvedOptions = function () {
      return { locale: this._locale, granularity: this._granularity };
    };

    Segmenter.prototype.segment = function (input) {
      var s = input === undefined || input === null ? "" : String(input);
      if (this._granularity === "word") return segmentWords(s);
      if (this._granularity === "sentence") return segmentSentences(s);
      return segmentGraphemes(s);
    };

    Segmenter.supportedLocalesOf = function () {
      return [];
    };

    IntlObj.Segmenter = Segmenter;
  }

  var TemporalObj = g.Temporal;
  if (typeof TemporalObj === "undefined" || TemporalObj === null) {
    TemporalObj = {};
    g.Temporal = TemporalObj;
  }

  function isoDate(d) {
    return d.getFullYear() + "-" + pad2(d.getMonth() + 1) + "-" + pad2(d.getDate());
  }

  function isoTime(d) {
    return (
      pad2(d.getHours()) +
      ":" +
      pad2(d.getMinutes()) +
      ":" +
      pad2(d.getSeconds()) +
      "." +
      String(d.getMilliseconds() + 1000).slice(1)
    );
  }

  function offsetString(d) {
    var mins = -d.getTimezoneOffset();
    var sign = mins < 0 ? "-" : "+";
    mins = Math.abs(mins);
    return sign + pad2(Math.floor(mins / 60)) + ":" + pad2(mins % 60);
  }

  function makeInstant(ms) {
    var obj = {
      epochMilliseconds: ms,
      toString: function () {
        return new Date(ms).toISOString();
      },
      toJSON: function () {
        return new Date(ms).toISOString();
      },
      toZonedDateTimeISO: function (tz) {
        return makeZoned(ms, tz);
      },
      equals: function (other) {
        return !!other && other.epochMilliseconds === ms;
      },
      add: function (durationLike) {
        return makeInstant(ms + durationMillis(durationLike));
      },
      subtract: function (durationLike) {
        return makeInstant(ms - durationMillis(durationLike));
      },
    };
    obj.epochNanoseconds =
      typeof BigInt === "function" ? BigInt(String(ms)) * BigInt(1000000) : ms * 1000000;
    return obj;
  }

  function durationMillis(durationLike) {
    if (durationLike === undefined || durationLike === null) return 0;
    if (typeof durationLike === "string") {
      var m = /^(-)?P(?:([0-9.]+)D)?(?:T(?:([0-9.]+)H)?(?:([0-9.]+)M)?(?:([0-9.]+)S)?)?$/.exec(
        durationLike
      );
      if (!m) return 0;
      var sign = m[1] ? -1 : 1;
      return (
        sign *
        ((Number(m[2]) || 0) * 86400000 +
          (Number(m[3]) || 0) * 3600000 +
          (Number(m[4]) || 0) * 60000 +
          (Number(m[5]) || 0) * 1000)
      );
    }
    var d = durationLike;
    return (
      (Number(d.days) || 0) * 86400000 +
      (Number(d.hours) || 0) * 3600000 +
      (Number(d.minutes) || 0) * 60000 +
      (Number(d.seconds) || 0) * 1000 +
      (Number(d.milliseconds) || 0)
    );
  }

  function makeZoned(ms, tz) {
    var d = new Date(ms);
    var obj = {
      epochMilliseconds: ms,
      timeZoneId: tz || "UTC",
      year: d.getFullYear(),
      month: d.getMonth() + 1,
      day: d.getDate(),
      hour: d.getHours(),
      minute: d.getMinutes(),
      second: d.getSeconds(),
      millisecond: d.getMilliseconds(),
      dayOfWeek: d.getDay() === 0 ? 7 : d.getDay(),
      monthCode: "M" + pad2(d.getMonth() + 1),
      toString: function () {
        return isoDate(d) + "T" + isoTime(d) + offsetString(d);
      },
      toJSON: function () {
        return isoDate(d) + "T" + isoTime(d) + offsetString(d);
      },
      toInstant: function () {
        return makeInstant(ms);
      },
      toPlainDate: function () {
        return {
          year: d.getFullYear(),
          month: d.getMonth() + 1,
          day: d.getDate(),
          toString: function () {
            return isoDate(d);
          },
        };
      },
      toLocaleString: function () {
        return d.toString();
      },
      add: function (durationLike) {
        return makeZoned(ms + durationMillis(durationLike), tz);
      },
      subtract: function (durationLike) {
        return makeZoned(ms - durationMillis(durationLike), tz);
      },
      equals: function (other) {
        return !!other && other.epochMilliseconds === ms;
      },
    };
    obj.epochNanoseconds =
      typeof BigInt === "function" ? BigInt(String(ms)) * BigInt(1000000) : ms * 1000000;
    return obj;
  }

  if (typeof TemporalObj.Now === "undefined") {
    TemporalObj.Now = {
      instant: function () {
        return makeInstant(Date.now());
      },
      zonedDateTimeISO: function (tz) {
        return makeZoned(Date.now(), tz);
      },
      plainDateISO: function (tz) {
        var d = new Date();
        return {
          year: d.getFullYear(),
          month: d.getMonth() + 1,
          day: d.getDate(),
          toString: function () {
            return isoDate(d);
          },
        };
      },
      plainTimeISO: function () {
        var d = new Date();
        return {
          hour: d.getHours(),
          minute: d.getMinutes(),
          second: d.getSeconds(),
          toString: function () {
            return isoTime(d);
          },
        };
      },
      plainDateTimeISO: function () {
        var d = new Date();
        return {
          year: d.getFullYear(),
          month: d.getMonth() + 1,
          day: d.getDate(),
          hour: d.getHours(),
          minute: d.getMinutes(),
          second: d.getSeconds(),
          toString: function () {
            return isoDate(d) + "T" + isoTime(d);
          },
        };
      },
      timeZoneId: function () {
        return "UTC";
      },
    };
  }

  if (typeof TemporalObj.Instant === "undefined") {
    TemporalObj.Instant = {
      from: function (value) {
        if (value && typeof value === "object" && typeof value.epochMilliseconds === "number") {
          return makeInstant(value.epochMilliseconds);
        }
        var ms = typeof value === "number" ? value : Date.parse(String(value));
        if (isNaN(ms)) throw new RangeError("Invalid instant: " + String(value));
        return makeInstant(ms);
      },
      fromEpochMilliseconds: function (ms) {
        return makeInstant(Number(ms));
      },
      fromEpochNanoseconds: function (ns) {
        return makeInstant(Number(String(ns)) / 1000000);
      },
    };
  }

  if (typeof TemporalObj.Duration === "undefined") {
    TemporalObj.Duration = function Duration() {};
    TemporalObj.Duration.from = function (value) {
      return { total: function () { return durationMillis(value); } };
    };
  }

  if (typeof g.TextEncoder === "undefined") {
    function TextEncoder() {
      if (!(this instanceof TextEncoder)) throw new TypeError("Failed to construct 'TextEncoder'");
    }

    TextEncoder.prototype.encoding = "utf-8";

    TextEncoder.prototype.encode = function (input) {
      var s = input === undefined || input === null ? "" : String(input);
      var bytes = [];
      for (var i = 0; i < s.length; i++) {
        var c = s.charCodeAt(i);
        if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length) {
          var c2 = s.charCodeAt(i + 1);
          if (c2 >= 0xdc00 && c2 <= 0xdfff) {
            c = 0x10000 + ((c - 0xd800) << 10) + (c2 - 0xdc00);
            i++;
          } else {
            c = 0xfffd;
          }
        } else if (c >= 0xd800 && c <= 0xdfff) {
          c = 0xfffd;
        }
        if (c < 0x80) bytes.push(c);
        else if (c < 0x800) bytes.push(0xc0 | (c >> 6), 0x80 | (c & 63));
        else if (c < 0x10000) bytes.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
        else {
          bytes.push(
            0xf0 | (c >> 18),
            0x80 | ((c >> 12) & 63),
            0x80 | ((c >> 6) & 63),
            0x80 | (c & 63)
          );
        }
      }
      var out = new Uint8Array(bytes.length);
      for (var k = 0; k < bytes.length; k++) out[k] = bytes[k];
      return out;
    };

    TextEncoder.prototype.encodeInto = function (input, dest) {
      var bytes = this.encode(input);
      var written = Math.min(bytes.length, dest.length);
      for (var i = 0; i < written; i++) dest[i] = bytes[i];
      return { read: String(input === undefined ? "" : input).length, written: written };
    };

    g.TextEncoder = TextEncoder;
  }

  function toByteArray(input) {
    if (input === undefined || input === null) return [];
    if (typeof Uint8Array !== "undefined" && input instanceof Uint8Array) return input;
    if (typeof ArrayBuffer !== "undefined" && input instanceof ArrayBuffer) {
      return new Uint8Array(input);
    }
    if (input && input.buffer && typeof input.byteLength === "number") {
      try {
        return new Uint8Array(input.buffer, input.byteOffset || 0, input.byteLength);
      } catch (e) {
        return [];
      }
    }
    if (Array.isArray(input)) return input;
    return [];
  }

  if (typeof g.TextDecoder === "undefined") {
    function TextDecoder(encoding, options) {
      if (!(this instanceof TextDecoder)) throw new TypeError("Failed to construct 'TextDecoder'");
      var enc = encoding === undefined ? "utf-8" : String(encoding).toLowerCase();
      if (enc !== "utf-8" && enc !== "utf8" && enc !== "unicode-1-1-utf-8") {
        throw new RangeError("Unsupported encoding: " + encoding);
      }
      var opts = options || {};
      this.encoding = "utf-8";
      this.fatal = !!opts.fatal;
      this.ignoreBOM = !!opts.ignoreBOM;
    }

    TextDecoder.prototype.decode = function (input) {
      var bytes = toByteArray(input);
      var n = bytes.length;
      var i = 0;
      if (n >= 3 && bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf && !this.ignoreBOM) {
        i = 3;
      }
      var units = [];
      var fatal = this.fatal;

      function emit(cp) {
        if (cp > 0xffff) {
          cp -= 0x10000;
          units.push(0xd800 + (cp >> 10), 0xdc00 + (cp & 0x3ff));
        } else {
          units.push(cp);
        }
      }

      while (i < n) {
        var b0 = bytes[i++];
        if (b0 < 0x80) {
          emit(b0);
          continue;
        }
        var need = 0;
        var cp = 0;
        var min = 0;
        if ((b0 & 0xe0) === 0xc0) {
          need = 1;
          cp = b0 & 0x1f;
          min = 0x80;
        } else if ((b0 & 0xf0) === 0xe0) {
          need = 2;
          cp = b0 & 0x0f;
          min = 0x800;
        } else if ((b0 & 0xf8) === 0xf0) {
          need = 3;
          cp = b0 & 0x07;
          min = 0x10000;
        } else {
          if (fatal) throw new TypeError("The encoded data was not valid for encoding utf-8");
          emit(0xfffd);
          continue;
        }
        var ok = true;
        for (var k = 0; k < need; k++) {
          if (i >= n) {
            ok = false;
            break;
          }
          var b = bytes[i];
          if ((b & 0xc0) !== 0x80) {
            ok = false;
            break;
          }
          cp = (cp << 6) | (b & 0x3f);
          i++;
        }
        if (!ok || cp < min || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) {
          if (fatal) throw new TypeError("The encoded data was not valid for encoding utf-8");
          emit(0xfffd);
          continue;
        }
        emit(cp);
      }
      var out = "";
      for (var at = 0; at < units.length; at += 4096) {
        out += String.fromCharCode.apply(null, units.slice(at, at + 4096));
      }
      return out;
    };

    g.TextDecoder = TextDecoder;
  }

  if (typeof g.atob === "undefined" || typeof g.btoa === "undefined") {
    var B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

    if (typeof g.btoa === "undefined") {
      g.btoa = function (input) {
        var s = String(input);
        var out = "";
        for (var i = 0; i < s.length; i += 3) {
          var c1 = s.charCodeAt(i);
          var has2 = i + 1 < s.length;
          var has3 = i + 2 < s.length;
          var c2 = has2 ? s.charCodeAt(i + 1) : 0;
          var c3 = has3 ? s.charCodeAt(i + 2) : 0;
          if (c1 > 255 || c2 > 255 || c3 > 255) {
            throw invalidCharacterError("btoa: The string to be encoded contains characters outside of the Latin1 range.");
          }
          out += B64.charAt(c1 >> 2);
          out += B64.charAt(((c1 & 3) << 4) | (c2 >> 4));
          out += has2 ? B64.charAt(((c2 & 15) << 2) | (c3 >> 6)) : "=";
          out += has3 ? B64.charAt(c3 & 63) : "=";
        }
        return out;
      };
    }

    if (typeof g.atob === "undefined") {
      g.atob = function (input) {
        var s = String(input).replace(/[\t\n\f\r ]/g, "");
        if (/[^A-Za-z0-9+/=]/.test(s)) {
          throw invalidCharacterError("atob: The string to be decoded is not correctly encoded.");
        }
        s = s.replace(/=+$/, "");
        if (s.length % 4 === 1) {
          throw invalidCharacterError("atob: The string to be decoded is not correctly encoded.");
        }
        var out = "";
        var buf = 0;
        var bits = 0;
        for (var i = 0; i < s.length; i++) {
          var v = B64.indexOf(s.charAt(i));
          if (v < 0) continue;
          buf = (buf << 6) | v;
          bits += 6;
          if (bits >= 8) {
            bits -= 8;
            out += String.fromCharCode((buf >> bits) & 0xff);
          }
        }
        return out;
      };
    }
  }

  if (typeof g.DOMException === "undefined") {
    function DOMException(message, name) {
      var err = new Error(message === undefined ? "" : String(message));
      err.name = name === undefined ? "Error" : String(name);
      return err;
    }
    g.DOMException = DOMException;
  }

  if (typeof g.Event === "undefined") {
    function Event(type, init) {
      if (!(this instanceof Event)) throw new TypeError("Failed to construct 'Event'");
      var o = init || {};
      this.type = String(type);
      this.bubbles = !!o.bubbles;
      this.cancelable = !!o.cancelable;
      this.composed = !!o.composed;
      this.target = null;
      this.currentTarget = null;
      this.srcElement = null;
      this.defaultPrevented = false;
      this.timeStamp = Date.now();
      this.isTrusted = false;
      this.eventPhase = 0;
      this.cancelBubble = false;
      this.returnValue = true;
      this._propagationStopped = false;
      this._immediateStopped = false;
    }

    Event.NONE = 0;
    Event.CAPTURING_PHASE = 1;
    Event.AT_TARGET = 2;
    Event.BUBBLING_PHASE = 3;

    Event.prototype.preventDefault = function () {
      if (this.cancelable) this.defaultPrevented = true;
      this.returnValue = false;
    };

    Event.prototype.stopPropagation = function () {
      this._propagationStopped = true;
      this.cancelBubble = true;
    };

    Event.prototype.stopImmediatePropagation = function () {
      this._propagationStopped = true;
      this._immediateStopped = true;
      this.cancelBubble = true;
    };

    Event.prototype.composedPath = function () {
      var path = [];
      var node = this.target;
      while (node) {
        path.push(node);
        node = node.parentNode || null;
      }
      return path;
    };

    Event.prototype.initEvent = function (type, bubbles, cancelable) {
      this.type = String(type);
      this.bubbles = !!bubbles;
      this.cancelable = !!cancelable;
    };

    g.Event = Event;
  }

  if (typeof g.CustomEvent === "undefined") {
    function CustomEvent(type, init) {
      if (!(this instanceof CustomEvent)) throw new TypeError("Failed to construct 'CustomEvent'");
      g.Event.call(this, type, init);
      this.detail = init && init.detail !== undefined ? init.detail : null;
    }
    CustomEvent.prototype = Object.create(g.Event.prototype);
    CustomEvent.prototype.constructor = CustomEvent;
    g.CustomEvent = CustomEvent;
  }

  if (typeof g.EventTarget === "undefined") {
    function EventTarget() {
      if (!(this instanceof EventTarget)) throw new TypeError("Failed to construct 'EventTarget'");
      this._listeners = {};
    }

    EventTarget.prototype.addEventListener = function (type, callback, options) {
      if (callback === undefined || callback === null) return;
      var t = String(type);
      var list = this._listeners[t];
      if (!list) list = this._listeners[t] = [];
      var once = false;
      var capture = false;
      if (typeof options === "boolean") capture = options;
      else if (options && typeof options === "object") {
        once = !!options.once;
        capture = !!options.capture;
      }
      for (var i = 0; i < list.length; i++) {
        if (list[i].callback === callback && list[i].capture === capture) return;
      }
      list.push({ callback: callback, once: once, capture: capture });
    };

    EventTarget.prototype.removeEventListener = function (type, callback, options) {
      var t = String(type);
      var list = this._listeners[t];
      if (!list) return;
      var capture = typeof options === "boolean" ? options : !!(options && options.capture);
      this._listeners[t] = list.filter(function (l) {
        return !(l.callback === callback && l.capture === capture);
      });
    };

    EventTarget.prototype.dispatchEvent = function (event) {
      if (!event || typeof event.type === "undefined") {
        throw new TypeError("dispatchEvent: argument is not an Event");
      }
      event.target = this;
      event.srcElement = this;
      var list = (this._listeners[event.type] || []).slice();
      for (var i = 0; i < list.length; i++) {
        var l = list[i];
        event.currentTarget = this;
        if (l.once) this.removeEventListener(event.type, l.callback, l.capture);
        try {
          if (isFunction(l.callback)) l.callback.call(this, event);
          else if (l.callback && isFunction(l.callback.handleEvent)) l.callback.handleEvent(event);
        } catch (e) {
          H.log("error", String((e && e.stack) || e));
        }
        if (event._immediateStopped) break;
      }
      var handler = this["on" + event.type];
      if (isFunction(handler)) handler.call(this, event);
      event.currentTarget = null;
      return !event.defaultPrevented;
    };

    g.EventTarget = EventTarget;
  }

  if (typeof g.AbortSignal === "undefined") {
    function AbortSignal() {
      if (!(this instanceof AbortSignal)) throw new TypeError("Failed to construct 'AbortSignal'");
      g.EventTarget.call(this);
      this.aborted = false;
      this.reason = undefined;
      this.onabort = null;
    }
    AbortSignal.prototype = Object.create(g.EventTarget.prototype);
    AbortSignal.prototype.constructor = AbortSignal;

    AbortSignal.prototype.throwIfAborted = function () {
      if (this.aborted) throw this.reason;
    };

    AbortSignal.prototype._abort = function (reason) {
      if (this.aborted) return;
      this.aborted = true;
      this.reason = reason === undefined ? new g.DOMException("The operation was aborted.", "AbortError") : reason;
      var ev = new g.Event("abort");
      try {
        this.dispatchEvent(ev);
      } catch (e) {
        H.log("error", String((e && e.stack) || e));
      }
    };

    AbortSignal.timeout = function (ms) {
      var controller = new g.AbortController();
      H.setTimeout(function () {
        controller.abort(new g.DOMException("The operation timed out.", "TimeoutError"));
      }, Number(ms) || 0, []);
      return controller.signal;
    };

    AbortSignal.abort = function (reason) {
      var controller = new g.AbortController();
      controller.abort(reason);
      return controller.signal;
    };

    AbortSignal.any = function (signals) {
      var controller = new g.AbortController();
      eachItem(signals || [], function (sig) {
        if (!sig) return;
        if (sig.aborted) controller.abort(sig.reason);
        else sig.addEventListener("abort", function () { controller.abort(sig.reason); });
      });
      return controller.signal;
    };

    g.AbortSignal = AbortSignal;
  }

  if (typeof g.AbortController === "undefined") {
    function AbortController() {
      if (!(this instanceof AbortController)) throw new TypeError("Failed to construct 'AbortController'");
      this.signal = new g.AbortSignal();
    }
    AbortController.prototype.abort = function (reason) {
      this.signal._abort(reason);
    };
    g.AbortController = AbortController;
  }

  if (typeof g.structuredClone === "undefined") {
    g.structuredClone = function structuredClone(value, options) {
      var seen = new Map();

      function clone(v) {
        if (v === null || v === undefined) return v;
        var type = typeof v;
        if (type === "function") throw dataCloneError("structuredClone: function cannot be cloned");
        if (type === "symbol") throw dataCloneError("structuredClone: symbol cannot be cloned");
        if (type !== "object") return v;
        if (seen.has(v)) return seen.get(v);
        if (v instanceof Date) {
          var d = new Date(v.getTime());
          seen.set(v, d);
          return d;
        }
        if (v instanceof RegExp) {
          var re = new RegExp(v.source, v.flags);
          seen.set(v, re);
          return re;
        }
        if (typeof ArrayBuffer !== "undefined" && v instanceof ArrayBuffer) {
          var buf = new Uint8Array(v).slice();
          var ab = buf.buffer;
          seen.set(v, ab);
          return ab;
        }
        if (typeof ArrayBuffer !== "undefined" && ArrayBuffer.isView && ArrayBuffer.isView(v)) {
          var out = new v.constructor(v.length);
          for (var i = 0; i < v.length; i++) out[i] = v[i];
          seen.set(v, out);
          return out;
        }
        if (v instanceof Map) {
          var map = new Map();
          seen.set(v, map);
          v.forEach(function (val, key) {
            map.set(clone(key), clone(val));
          });
          return map;
        }
        if (v instanceof Set) {
          var set = new Set();
          seen.set(v, set);
          v.forEach(function (val) {
            set.add(clone(val));
          });
          return set;
        }
        if (Array.isArray(v)) {
          var arr = [];
          seen.set(v, arr);
          for (var j = 0; j < v.length; j++) arr.push(clone(v[j]));
          return arr;
        }
        var obj = {};
        seen.set(v, obj);
        for (var k in v) {
          if (hasOwn.call(v, k)) obj[k] = clone(v[k]);
        }
        return obj;
      }

      return clone(value);
    };
  }

  if (typeof g.queueMicrotask === "undefined") {
    g.queueMicrotask = function queueMicrotask(fn) {
      if (!isFunction(fn)) throw new TypeError("queueMicrotask: argument is not a function");
      Promise.resolve().then(function () {
        try {
          fn();
        } catch (e) {
          H.log("error", String((e && e.stack) || e));
        }
      });
    };
  }

  if (typeof g.setInterval === "undefined") {
    var intervalSeq = 0;
    var intervals = {};

    g.setInterval = function (fn, delay) {
      var args = Array.prototype.slice.call(arguments, 2);
      var id = ++intervalSeq;
      var ms = Number(delay);
      if (!(ms >= 0)) ms = 0;

      function tick() {
        if (!intervals[id]) return;
        try {
          if (isFunction(fn)) fn.apply(g, args);
          else if (typeof fn === "string") g.eval(fn);
        } catch (e) {
          H.log("error", String((e && e.stack) || e));
        }
        if (intervals[id]) intervals[id] = H.setTimeout(tick, ms, []);
      }

      intervals[id] = H.setTimeout(tick, ms, []);
      return id;
    };

    g.clearInterval = function (id) {
      var key = Number(id);
      if (intervals[key] !== undefined) {
        H.clearTimeout(intervals[key]);
        delete intervals[key];
      }
    };
  }

  if (typeof g.performance === "undefined") {
    g.performance = {
      now: function () {
        return H.performanceNow();
      },
      timeOrigin: Date.now(),
      mark: function () {
        return undefined;
      },
      measure: function () {
        return undefined;
      },
      clearMarks: function () {},
      clearMeasures: function () {},
      getEntries: function () {
        return [];
      },
      getEntriesByName: function () {
        return [];
      },
      getEntriesByType: function () {
        return [];
      },
    };
  }

  if (typeof g.requestAnimationFrame === "undefined") {
    g.requestAnimationFrame = function (callback) {
      return H.setTimeout(
        function () {
          callback(g.performance.now());
        },
        16,
        []
      );
    };
    g.cancelAnimationFrame = function (id) {
      H.clearTimeout(Number(id));
    };
  }

  if (typeof g.crypto === "undefined") {
    var cryptoObj = {};

    cryptoObj.getRandomValues = function (array) {
      if (!array || typeof array.length !== "number" || typeof array.BYTES_PER_ELEMENT !== "number") {
        throw new TypeError("crypto.getRandomValues: argument is not an integer typed array");
      }
      var width = array.BYTES_PER_ELEMENT;
      var bytes = new Uint8Array(H.randomBytes(array.length * width));
      for (var i = 0; i < array.length; i++) {
        var value = 0;
        for (var k = 0; k < width; k++) value = value * 256 + bytes[i * width + k];
        if (width === 2) array[i] = value & 0xffff;
        else if (width === 4) array[i] = value >>> 0;
        else array[i] = value;
      }
      return array;
    };

    cryptoObj.randomUUID = function () {
      var bytes = new Uint8Array(H.randomBytes(16));
      bytes[6] = (bytes[6] & 0x0f) | 0x40;
      bytes[8] = (bytes[8] & 0x3f) | 0x80;
      var hex = "";
      for (var i = 0; i < 16; i++) hex += (bytes[i] + 0x100).toString(16).slice(1);
      return (
        hex.slice(0, 8) +
        "-" +
        hex.slice(8, 12) +
        "-" +
        hex.slice(12, 16) +
        "-" +
        hex.slice(16, 20) +
        "-" +
        hex.slice(20)
      );
    };

    g.crypto = cryptoObj;
  }
})();