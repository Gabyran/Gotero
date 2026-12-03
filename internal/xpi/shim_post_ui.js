(function () {
  var X = __xpiInternals;
  var H = X.H;
  var Zotero = X.Zotero;
  var doc = X.doc;
  var win = X.win;

  function str(v) {
    return v === undefined || v === null ? "" : String(v);
  }

  function parseResult(raw) {
    try {
      var v = JSON.parse(str(raw) || "{}");
      return { ok: Boolean(v && v.ok), value: str(v && v.value) };
    } catch (e) {
      return { ok: false, value: "" };
    }
  }

  function ItemProgress(a, b, c) {
    if (arguments.length >= 3) {
      this._window = a;
      this._icon = str(b);
      this.text = str(c);
    } else {
      this._window = null;
      this._icon = str(a);
      this.text = str(b);
    }
    this.progress = 0;
    this.error = "";
    this._image = doc.createElement("image");
    this._image.dataset.itemType = this._icon;
    this._image.style.backgroundImage = "";
  }

  ItemProgress.prototype.setIcon = function (icon) {
    this._icon = str(icon);
    this._image.dataset.itemType = this._icon;
    return this;
  };

  ItemProgress.prototype.setItemTypeAndIcon = function (icon) {
    return this.setIcon(icon);
  };

  ItemProgress.prototype.setText = function (text) {
    this.text = str(text);
    return this;
  };

  ItemProgress.prototype.setProgress = function (value) {
    this.progress = Number(value) || 0;
    return this;
  };

  ItemProgress.prototype.setError = function () {
    this.error = "error";
    this._icon = "chrome://zotero/skin/cross.png";
    this._image.dataset.itemType = this._icon;
    return this;
  };

  function ProgressWindow(options) {
    this.options = options || {};
    this._headline = "";
    this._descriptions = [];
    this._lines = [];
    this._closed = false;
    this._notified = false;
    this._lastText = "";
    this._lastAt = 0;
    var self = this;
    this.ItemProgress = function (a, b, c) {
      var line = arguments.length >= 3 ? new ItemProgress(a, b, c) : new ItemProgress(a, b);
      self._lines.push(line);
      return line;
    };
  }

  ProgressWindow.prototype.body = function () {
    var parts = [];
    if (this._headline) parts.push(this._headline);
    for (var i = 0; i < this._descriptions.length; i++) parts.push(this._descriptions[i]);
    for (var j = 0; j < this._lines.length; j++) {
      if (this._lines[j].text) parts.push(this._lines[j].text);
    }
    return parts.join("\n");
  };

  ProgressWindow.prototype.changeHeadline = function (text, icon, postText) {
    this._headline = str(text) + str(postText);
    return this;
  };

  ProgressWindow.prototype.addDescription = function (text) {
    if (str(text)) this._descriptions.push(str(text));
    return this;
  };

  ProgressWindow.prototype.addLines = function (labels) {
    var list = labels && labels.length ? labels : [];
    for (var i = 0; i < list.length; i++) {
      this._lines.push(new ItemProgress("", list[i]));
    }
    return this;
  };

  ProgressWindow.prototype.addLine = function (options) {
    var opts = options || {};
    var line = new ItemProgress(str(opts.icon), str(opts.text));
    if (typeof opts.progress === "number") line.setProgress(opts.progress);
    this._lines.push(line);
    return line;
  };

  ProgressWindow.prototype.show = function () {
    if (this._closed) return this;
    var body = this.body();
    if (!body) return this;
    var now = Date.now();
    if (this._notified && body === this._lastText) return this;
    if (now - this._lastAt < 500) return this;
    this._notified = true;
    this._lastText = body;
    this._lastAt = now;
    H.notify(body);
    return this;
  };

  ProgressWindow.prototype.startCloseTimer = function (ms) {
    this._closeAfter = Number(ms) || 0;
    return this;
  };

  ProgressWindow.prototype.close = function () {
    this._closed = true;
    return this;
  };

  ProgressWindow.prototype.ItemProgress = ItemProgress;
  ProgressWindow.ItemProgress = ItemProgress;

  Zotero.ProgressWindow = ProgressWindow;
  Zotero.ProgressWindowSet = {
    closeAll: function () {},
    getProgressWindow: function () {
      return null;
    },
  };
  globalThis.ProgressWindow = ProgressWindow;

  var prompt = X.Services.prompt;
  prompt.BUTTON_POS_0 = 0;
  prompt.BUTTON_POS_1 = 1;
  prompt.BUTTON_POS_2 = 2;
  prompt.BUTTON_TITLE_OK = 1;
  prompt.BUTTON_TITLE_CANCEL = 2;
  prompt.BUTTON_TITLE_YES = 3;
  prompt.BUTTON_TITLE_NO = 4;
  prompt.BUTTON_TITLE_SAVE = 5;
  prompt.BUTTON_TITLE_DONT_SAVE = 6;
  prompt.BUTTON_TITLE_REVERT = 7;
  prompt.BUTTON_TITLE_IS_STRING = 127;
  prompt.BUTTON_POS_0_DEFAULT = 0;
  prompt.BUTTON_POS_1_DEFAULT = 0x01000000;
  prompt.BUTTON_POS_2_DEFAULT = 0x02000000;
  prompt.STD_OK_CANCEL_BUTTONS = 0x0102;
  prompt.STD_YES_NO_BUTTONS = 0x0304;
  prompt.STD_YES_NO_CANCEL_BUTTONS = 0x030402;

  prompt.alert = function (parent, title, text) {
    H.alert(str(title), str(text));
  };

  prompt.confirm = function (parent, title, text) {
    return Boolean(H.confirm(str(title), str(text)));
  };

  prompt.confirmEx = function (parent, title, text, flags, button0, button1, button2, checkMsg, checkState) {
    if (H.confirm(str(title), str(text))) return 0;
    return 1;
  };

  prompt.prompt = function (parent, title, text, value, checkMsg, checkState) {
    var current = "";
    var boxed = Boolean(value && typeof value === "object");
    if (boxed) current = str(value.value);
    else current = str(value);
    var out = parseResult(H.prompt(str(title), str(text), current));
    if (!out.ok) return false;
    if (boxed) value.value = out.value;
    return true;
  };

  prompt.select = function () {
    return false;
  };

  Zotero.alert = function (parent, title, text) {
    if (text === undefined || text === null) {
      H.alert("", str(parent));
      return;
    }
    H.alert(str(title), str(text));
  };
  Zotero.warn = Zotero.alert;

  Zotero.launchURL = function (url) {
    H.openURL(str(url));
  };

  Zotero.launchFile = function (path) {
    H.showFile(str(path));
  };

  Zotero.openInViewer = function (url, location, forceUpdateReader) {
    var spec = str(url);
    if (/^(https?|mailto):/i.test(spec)) {
      H.openURL(spec);
    } else if (spec) {
      H.showFile(spec.replace(/^file:\/\//i, ""));
    }
    return Promise.resolve();
  };

  Zotero.getString = function (key) {
    var value = H.l10nText(str(key), null);
    return value ? value : str(key);
  };

  win.alert = function (text) {
    H.alert("", str(text));
  };

  win.confirm = function (text) {
    return Boolean(H.confirm("", str(text)));
  };

  win.prompt = function (text, value) {
    var out = parseResult(H.prompt("", str(text), str(value)));
    return out.ok ? out.value : null;
  };

  win.open = function (url) {
    H.openURL(str(url));
    return { closed: false, focus: function () {}, close: function () {}, location: { href: str(url) } };
  };

  globalThis.alert = function (text) {
    H.alert("", str(text));
  };

  globalThis.confirm = function (text) {
    return Boolean(H.confirm("", str(text)));
  };

  globalThis.prompt = function (text, value) {
    var out = parseResult(H.prompt("", str(text), str(value)));
    return out.ok ? out.value : null;
  };
})();
