(function () {
  var X = __xpiInternals;
  var H = X.H;
  var noop = X.noop;
  var doc = X.doc;
  var win = X.win;

  function lookup(id, args) {
    var payload = "{}";
    if (args) {
      try {
        payload = JSON.stringify(args);
      } catch (e) {
        payload = "{}";
      }
    }
    var raw = H.l10n(String(id), payload);
    if (!raw) return null;
    try {
      return JSON.parse(raw);
    } catch (e) {
      return null;
    }
  }

  function attrList(data) {
    if (!data || !data.attributes) return null;
    var out = [];
    Object.keys(data.attributes).forEach(function (name) {
      out.push({ name: name, value: data.attributes[name] });
    });
    return out.length ? out : null;
  }

  function formatMessagesSync(messages) {
    return (messages || []).map(function (msg) {
      var id = msg && msg.id !== undefined && msg.id !== null ? String(msg.id) : "";
      var data = lookup(id, msg && msg.args);
      if (!data) return { id: id, value: id, attributes: null };
      return { id: id, value: data.value, attributes: attrList(data) };
    });
  }

  function formatValueSync(id, args) {
    var data = lookup(id, args);
    if (!data) return String(id);
    return data.value === undefined || data.value === null ? "" : String(data.value);
  }

  function Localization(resources, sync) {
    this.resources = resources ? [].concat(resources) : [];
    this.sync = sync;
    this.resourceIds = [];
  }
  Localization.prototype.formatMessagesSync = formatMessagesSync;
  Localization.prototype.formatValueSync = formatValueSync;
  Localization.prototype.formatMessages = function (messages) {
    return Promise.resolve(formatMessagesSync(messages));
  };
  Localization.prototype.formatValue = function (id, args) {
    return Promise.resolve(formatValueSync(id, args));
  };
  Localization.prototype.formatValues = function (ids) {
    return Promise.resolve((ids || []).map(function (id) {
      return formatValueSync(id);
    }));
  };
  Localization.prototype.addResourceIds = function (ids) {
    this.resourceIds = this.resourceIds.concat(ids || []);
  };
  Localization.prototype.removeResourceIds = function (ids) {
    var drop = (ids || []).map(String);
    this.resourceIds = this.resourceIds.filter(function (id) {
      return drop.indexOf(String(id)) < 0;
    });
  };
  Localization.prototype.setAttributes = function (elem, id, args) {
    setAttributes(elem, id, args);
  };

  globalThis.Localization = Localization;

  function setAttributes(elem, id, args) {
    if (!elem || !elem.setAttribute) return;
    var key = String(id);
    var dot = key.lastIndexOf(".");
    if (dot > 0) {
      var messageID = key.slice(0, dot);
      var base = lookup(messageID, args);
      var attr = key.slice(dot + 1);
      if (base && base.attributes && base.attributes[attr] !== undefined) {
        elem.setAttribute(attr, base.attributes[attr]);
        elem.setAttribute("data-l10n-id", messageID);
      }
      return;
    }
    var data = lookup(key, args);
    if (!data || !data.attributes) return;
    Object.keys(data.attributes).forEach(function (name) {
      elem.setAttribute(name, data.attributes[name]);
    });
    elem.setAttribute("data-l10n-id", key);
  }

  function getAttributes(elem) {
    if (!elem || !elem.getAttribute) return null;
    var id = elem.getAttribute("data-l10n-id");
    if (!id) return null;
    var data = lookup(id, null);
    if (!data || !data.attributes) return null;
    var out = {};
    Object.keys(data.attributes).forEach(function (name) {
      out[name] = data.attributes[name];
    });
    return out;
  }

  function l10nAttrs(elem) {
    var raw = elem.getAttribute("data-l10n-attrs");
    if (!raw) return null;
    var list = String(raw).split(/\s+/).filter(function (name) {
      return name;
    });
    return list.length ? list : null;
  }

  function translateElement(elem) {
    if (!elem || !elem.getAttribute) return false;
    var id = elem.getAttribute("data-l10n-id");
    if (!id) return false;
    var data = lookup(id, null);
    if (!data) return false;
    var explicit = l10nAttrs(elem);
    if (explicit) {
      explicit.forEach(function (name) {
        if (data.attributes && data.attributes[name] !== undefined) {
          elem.setAttribute(name, data.attributes[name]);
        }
      });
    } else if (data.attributes) {
      Object.keys(data.attributes).forEach(function (name) {
        elem.setAttribute(name, data.attributes[name]);
      });
    }
    if (!explicit && data.value !== undefined && data.value !== null && data.value !== "") {
      elem.textContent = data.value;
    }
    return true;
  }

  function translateTree(root) {
    var out = [];
    if (!root) return out;
    X.walk(root, function (el) {
      if (el && el.getAttribute && el.getAttribute("data-l10n-id") && translateElement(el)) {
        out.push(el);
      }
    });
    return out;
  }

  var domL10n = {
    formatValue: function (id, args) {
      return Promise.resolve(formatValueSync(id, args));
    },
    formatValues: function (ids, args) {
      return Promise.resolve((ids || []).map(function (id) {
        return formatValueSync(id, args);
      }));
    },
    formatMessages: function (messages) {
      return Promise.resolve(formatMessagesSync(messages));
    },
    formatMessagesSync: formatMessagesSync,
    setAttributes: setAttributes,
    getAttributes: getAttributes,
    translateElements: function (elements) {
      var out = [];
      [].concat(elements || []).forEach(function (elem) {
        if (elem && elem !== doc && translateElement(elem)) out.push(elem);
      });
      return Promise.resolve(out);
    },
    translateFragment: function (frag) {
      return Promise.resolve(translateTree(frag));
    },
    connectRoot: function (root) {
      translateTree(root);
      return Promise.resolve();
    },
    disconnectRoot: noop,
    translateDocument: function () {
      return Promise.resolve(translateTree(doc.documentElement));
    },
  };

  doc.l10n = domL10n;
  if (win && win.document) win.document.l10n = domL10n;
  globalThis.document.l10n = domL10n;

  function formatProps(text, args) {
    var list = Array.isArray(args) ? args : args === undefined || args === null ? [] : [args];
    var seq = 0;
    return String(text).replace(/%%|%(\d+)\$S|%S/g, function (match, num) {
      if (match === "%%") return "%";
      var index = num ? Number(num) - 1 : seq++;
      if (index < 0 || index >= list.length) return match;
      return String(list[index]);
    });
  }

  function bundleMap(ref) {
    var raw = H.bundle(String(ref));
    if (!raw) return null;
    try {
      return JSON.parse(raw);
    } catch (e) {
      return null;
    }
  }

  X.Services.strings.createBundle = function (url) {
    var map = bundleMap(url) || {};
    function lookupString(name) {
      var key = String(name);
      return map[key] === undefined ? key : String(map[key]);
    }
    return {
      GetStringFromName: function (name) {
        return lookupString(name);
      },
      GetStringFromAUTF8Name: function (name) {
        return lookupString(name);
      },
      GetStringFromID: function (id) {
        return String(id);
      },
      FormatStringFromName: function (name, args) {
        return formatProps(lookupString(name), args);
      },
      formatStringFromName: function (name, args) {
        return formatProps(lookupString(name), args);
      },
      FormatStringFromAUTF8Name: function (name, args) {
        return formatProps(lookupString(name), args);
      },
    };
  };

  var propMap = {};
  try {
    propMap = JSON.parse(H.intlAll()) || {};
  } catch (e) {
    propMap = {};
  }

  X.Zotero.Intl.strings = propMap;
  X.Zotero.Intl.getString = function (key, args) {
    var k = String(key);
    var text = propMap[k] === undefined ? k : propMap[k];
    return args ? formatProps(text, args) : String(text);
  };

  X.Zotero.ftl = {
    addResourceIds: noop,
    removeResourceIds: noop,
    getResourceIds: function () {
      return [];
    },
  };
})();
