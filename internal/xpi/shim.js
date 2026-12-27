(function () {
  var H = __host;
  var info = H.info();
  var seq = 0;

  function noop() {}

  function nextId(prefix) {
    seq++;
    return prefix + "-" + seq;
  }

  function track(prefix, obj) {
    return new Proxy(obj, {
      get: function (target, key, receiver) {
        if (typeof key === "symbol") {
          return Reflect.get(target, key, receiver);
        }
        if (key in target) {
          return Reflect.get(target, key, receiver);
        }
        H.missing(prefix + "." + key);
        return undefined;
      },
    });
  }

  function makeElement(doc, tag, ns) {
    var D = doc._dom;
    var name = String(tag === undefined || tag === null ? "" : tag);
    var prefix = "";
    var colon = name.indexOf(":");
    if (colon > 0) {
      prefix = name.slice(0, colon);
      name = name.slice(colon + 1);
    }
    if (prefix === "html") ns = D.html;
    else if (prefix === "xul") ns = D.xul;
    else if (prefix === "svg") ns = D.svg;
    if (ns === undefined || ns === null || ns === "") ns = D.xul;
    ns = String(ns);
    var local = name.toLowerCase();
    var isHTML = ns === D.html;

    var el = {};
    D.initNode(el, 1, isHTML ? local.toUpperCase() : local);
    el.ownerDocument = doc;
    el.namespaceURI = ns;
    el.prefix = prefix || null;
    el.localName = local;
    el.tagName = el.nodeName;
    el._tag = local;
    el._local = local;
    el._attrs = {};
    el._id = "";
    el._viewID = 0;
    el._inline = null;
    el._cache = null;
    el.isContentEditable = false;

    el.getAttribute = function (k) {
      var key = String(k).toLowerCase();
      return Object.prototype.hasOwnProperty.call(el._attrs, key) ? el._attrs[key] : null;
    };
    el.hasAttribute = function (k) {
      return Object.prototype.hasOwnProperty.call(el._attrs, String(k).toLowerCase());
    };
    el.hasAttributes = function () {
      return Object.keys(el._attrs).length > 0;
    };
    el.getAttributeNames = function () {
      return Object.keys(el._attrs);
    };
    el.setAttribute = function (k, v) {
      var key = String(k).toLowerCase();
      var val = v === null || v === undefined ? "" : String(v);
      if (Object.prototype.hasOwnProperty.call(el._attrs, key) && el._attrs[key] === val) return;
      el._attrs[key] = val;
      if (key === "id") {
        el._id = val;
        doc._ids.set(val, el);
      } else if (key === "style" && el._cache && el._cache.styleParse) {
        el._cache.styleParse(val);
      }
      D.changed(el);
    };
    el.removeAttribute = function (k) {
      var key = String(k).toLowerCase();
      if (!Object.prototype.hasOwnProperty.call(el._attrs, key)) return;
      delete el._attrs[key];
      if (key === "id") el._id = "";
      else if (key === "style" && el._cache && el._cache.styleParse) el._cache.styleParse("");
      D.changed(el);
    };
    el.toggleAttribute = function (k, force) {
      var on = el.hasAttribute(k);
      var want = force === undefined ? !on : !!force;
      if (want === on) return want;
      if (want) el.setAttribute(k, "true");
      else el.removeAttribute(k);
      return want;
    };
    el.getAttributeNS = function (nsArg, k) {
      return el.getAttribute(k);
    };
    el.setAttributeNS = function (nsArg, k, v) {
      el.setAttribute(k, v);
    };

    Object.defineProperty(el, "attributes", {
      enumerable: true,
      get: function () {
        var out = [];
        for (var k in el._attrs) out.push({ name: k, nodeName: k, localName: k, value: el._attrs[k] });
        return out;
      },
    });

    function reflectString(prop, attr) {
      Object.defineProperty(el, prop, {
        enumerable: true,
        configurable: true,
        get: function () {
          var v = el._attrs[attr];
          return v === undefined ? "" : v;
        },
        set: function (v) {
          if (v === null || v === undefined) el.removeAttribute(attr);
          else el.setAttribute(attr, String(v));
        },
      });
    }

    function reflectBool(prop, attr) {
      Object.defineProperty(el, prop, {
        enumerable: true,
        configurable: true,
        get: function () {
          return D.truthy(el._attrs[attr]);
        },
        set: function (v) {
          el.setAttribute(attr, v ? "true" : "false");
        },
      });
    }

    Object.defineProperty(el, "id", {
      enumerable: true,
      get: function () {
        return el._attrs.id === undefined ? "" : el._attrs.id;
      },
      set: function (v) {
        el.setAttribute("id", String(v));
      },
    });
    Object.defineProperty(el, "className", {
      enumerable: true,
      get: function () {
        return el._attrs["class"] === undefined ? "" : el._attrs["class"];
      },
      set: function (v) {
        el.setAttribute("class", String(v));
      },
    });
    Object.defineProperty(el, "classList", {
      enumerable: true,
      get: function () {
        return D.classListOf(el);
      },
    });
    Object.defineProperty(el, "dataset", {
      enumerable: true,
      get: function () {
        return D.datasetOf(el);
      },
    });
    Object.defineProperty(el, "style", {
      enumerable: true,
      get: function () {
        return D.styleOf(el);
      },
    });

    reflectString("title", "title");
    reflectString("value", "value");
    reflectString("label", "label");
    reflectString("type", "type");
    reflectString("name", "name");
    reflectString("src", "src");
    reflectString("href", "href");
    reflectString("rel", "rel");
    reflectString("target", "target");
    reflectString("control", "control");
    reflectString("placeholder", "placeholder");
    reflectString("tooltiptext", "tooltiptext");
    reflectString("image", "image");
    reflectString("align", "align");
    reflectString("orient", "orient");
    reflectString("pack", "pack");
    reflectString("flex", "flex");
    reflectString("width", "width");
    reflectString("height", "height");
    reflectString("size", "size");
    reflectString("accesskey", "accesskey");
    reflectBool("hidden", "hidden");
    reflectBool("disabled", "disabled");
    reflectBool("checked", "checked");
    reflectBool("selected", "selected");
    reflectBool("readonly", "readonly");
    reflectBool("required", "required");
    reflectBool("collapsed", "collapsed");
    reflectBool("open", "open");

    Object.defineProperty(el, "selectedIndex", {
      enumerable: true,
      configurable: true,
      get: function () {
        var want = el._attrs.value;
        var kids = el._children;
        for (var i = 0; i < kids.length; i++) {
          if (kids[i].nodeType === 1 && kids[i]._attrs.value === want) return i;
        }
        return -1;
      },
      set: function (v) {
        var kids = el._children;
        var i = Number(v);
        if (i >= 0 && i < kids.length && kids[i].nodeType === 1) el.setAttribute("value", kids[i]._attrs.value || "");
      },
    });
    Object.defineProperty(el, "selectedItem", {
      enumerable: true,
      configurable: true,
      get: function () {
        var want = el._attrs.value;
        var kids = el._children;
        for (var i = 0; i < kids.length; i++) {
          if (kids[i].nodeType === 1 && kids[i]._attrs.value === want) return kids[i];
        }
        return null;
      },
    });
    el.appendItem = function (label, value) {
      var item = makeElement(doc, "menuitem", D.xul);
      item.setAttribute("label", label === undefined || label === null ? "" : label);
      if (value !== undefined && value !== null) item.setAttribute("value", String(value));
      el.appendChild(item);
      return item;
    };

    Object.defineProperty(el, "innerHTML", {
      enumerable: true,
      configurable: true,
      get: function () {
        return D.serializeChildren(el);
      },
      set: function (v) {
        D.setInner(el, v);
      },
    });
    Object.defineProperty(el, "outerHTML", {
      enumerable: true,
      configurable: true,
      get: function () {
        return D.serialize(el);
      },
      set: function (v) {
        var p = el.parentNode;
        if (!p) return;
        var nodes = D.parseFragment(doc, v, el.namespaceURI);
        for (var i = 0; i < nodes.length; i++) D.insert(p, nodes[i], el);
        D.removeChildNode(p, el);
      },
    });
    Object.defineProperty(el, "innerText", {
      enumerable: true,
      configurable: true,
      get: function () {
        return D.textOf(el);
      },
      set: function (v) {
        D.setText(el, v);
      },
    });

    el.insertAdjacentHTML = function (position, markup) {
      D.insertAdjacent(el, position, D.parseFragment(doc, markup, el.namespaceURI));
    };
    el.insertAdjacentElement = function (position, node) {
      D.insertAdjacent(el, position, [node]);
      return node;
    };
    el.insertAdjacentText = function (position, text) {
      D.insertAdjacent(el, position, [D.newText(text)]);
    };

    el.querySelector = function (sel) {
      var list = D.queryAll(el, String(sel));
      return list.length ? list[0] : null;
    };
    el.querySelectorAll = function (sel) {
      return D.queryAll(el, String(sel));
    };
    el.getElementsByTagName = function (tag) {
      return D.byTag(el, tag);
    };
    el.getElementsByClassName = function (names) {
      return D.byClass(el, names);
    };
    el.matches = function (sel) {
      return D.matches(el, String(sel));
    };
    el.webkitMatchesSelector = el.matches;
    el.mozMatchesSelector = el.matches;
    el.closest = function (sel) {
      var s = String(sel);
      var n = el;
      while (n && n.nodeType === 1) {
        if (D.matches(n, s)) return n;
        n = n.parentNode;
      }
      return null;
    };

    el.getBoundingClientRect = function () {
      return { x: 0, y: 0, width: 0, height: 0, top: 0, left: 0, right: 0, bottom: 0 };
    };
    el.getClientRects = function () {
      return [];
    };
    el.focus = noop;
    el.blur = noop;
    el.scrollIntoView = noop;
    el.select = noop;
    el.click = function () {
      var isBox = el._tag === "checkbox" || el._tag === "radio" || el.getAttribute("type") === "checkbox";
      if (isBox && el._tag !== "radio" && el.getAttribute("type") !== "radio") {
        el.checked = !el.checked;
      }
      D.dispatch(el, D.newEvent("click"));
      if (D.isCommandElement(el)) D.dispatch(el, D.newEvent("command"));
    };

    return el;
  }

  function walk(el, fn) {
    fn(el);
    var kids = el._children;
    if (!kids) return;
    for (var i = 0; i < kids.length; i++) walk(kids[i], fn);
  }

  function matches(el, sel) {
    if (!el || el.nodeType !== 1 || typeof sel !== "string") return false;
    var d = el.ownerDocument;
    if (!d || !d._dom) return false;
    return d._dom.matches(el, sel);
  }

  function queryIn(scope, sel) {
    if (!scope || typeof sel !== "string") return null;
    var d = scope.nodeType === 9 ? scope : scope.ownerDocument;
    if (!d || !d._dom) return null;
    var found = d._dom.queryAll(scope, sel);
    return found.length ? found[0] : null;
  }

  function makeDocument() {
    var doc = {
      nodeType: 9,
      nodeName: "#document",
      location: { href: "chrome://zotero/content/standalone/standalone.xul" },
      readyState: "complete",
      contentType: "application/xhtml+xml",
      _ids: new Map(),
      _mute: false,
      _onchange: null,
      _vin: 0,
      _hidden: null,
      defaultView: null,
    };
    doc.URL = doc.location.href;
    doc.ownerDocument = null;

    var D = {};
    doc._dom = D;
    D.html = "http://www.w3.org/1999/xhtml";
    D.xul = "http://www.mozilla.org/keymaster/gatekeeper/there.is.only.xul";
    D.svg = "http://www.w3.org/2000/svg";
    D.empty = [];
    D.noop = noop;

    D.truthy = function (v) {
      return v !== undefined && v !== null && v !== "" && v !== "false" && v !== "0";
    };
    D.changed = function (node) {
      if (!node || doc._mute || typeof doc._onchange !== "function") return;
      doc._onchange(node);
    };

    D.initNode = function (node, type, name) {
      node.nodeType = type;
      node.nodeName = name;
      node.parentNode = null;
      node._children = [];
      node._listeners = [];
      node.ownerDocument = doc;

      Object.defineProperty(node, "parentElement", {
        enumerable: true,
        configurable: true,
        get: function () {
          var p = node.parentNode;
          return p && p.nodeType === 1 ? p : null;
        },
      });
      Object.defineProperty(node, "childNodes", {
        enumerable: true,
        configurable: true,
        get: function () {
          return node._children || D.empty;
        },
      });
      Object.defineProperty(node, "children", {
        enumerable: true,
        configurable: true,
        get: function () {
          var out = [];
          var kids = node._children || D.empty;
          for (var i = 0; i < kids.length; i++) if (kids[i].nodeType === 1) out.push(kids[i]);
          return out;
        },
      });
      Object.defineProperty(node, "childElementCount", {
        enumerable: true,
        configurable: true,
        get: function () {
          var n = 0;
          var kids = node._children || D.empty;
          for (var i = 0; i < kids.length; i++) if (kids[i].nodeType === 1) n++;
          return n;
        },
      });
      Object.defineProperty(node, "firstChild", {
        enumerable: true,
        configurable: true,
        get: function () {
          return node._children && node._children.length ? node._children[0] : null;
        },
      });
      Object.defineProperty(node, "lastChild", {
        enumerable: true,
        configurable: true,
        get: function () {
          return node._children && node._children.length ? node._children[node._children.length - 1] : null;
        },
      });
      Object.defineProperty(node, "firstElementChild", {
        enumerable: true,
        configurable: true,
        get: function () {
          var kids = node._children || D.empty;
          for (var i = 0; i < kids.length; i++) if (kids[i].nodeType === 1) return kids[i];
          return null;
        },
      });
      Object.defineProperty(node, "lastElementChild", {
        enumerable: true,
        configurable: true,
        get: function () {
          var kids = node._children || D.empty;
          for (var i = kids.length - 1; i >= 0; i--) if (kids[i].nodeType === 1) return kids[i];
          return null;
        },
      });
      Object.defineProperty(node, "nextSibling", {
        enumerable: true,
        configurable: true,
        get: function () {
          return D.sibling(node, 1, false);
        },
      });
      Object.defineProperty(node, "previousSibling", {
        enumerable: true,
        configurable: true,
        get: function () {
          return D.sibling(node, -1, false);
        },
      });
      Object.defineProperty(node, "nextElementSibling", {
        enumerable: true,
        configurable: true,
        get: function () {
          return D.sibling(node, 1, true);
        },
      });
      Object.defineProperty(node, "previousElementSibling", {
        enumerable: true,
        configurable: true,
        get: function () {
          return D.sibling(node, -1, true);
        },
      });
      Object.defineProperty(node, "isConnected", {
        enumerable: true,
        configurable: true,
        get: function () {
          return D.isConnected(node);
        },
      });
      Object.defineProperty(node, "textContent", {
        enumerable: true,
        configurable: true,
        get: function () {
          if (node.nodeType === 3 || node.nodeType === 8) return node._data;
          return D.textOf(node);
        },
        set: function (v) {
          if (node.nodeType === 3 || node.nodeType === 8) {
            node._data = v === null || v === undefined ? "" : String(v);
            D.changed(node);
            return;
          }
          D.setText(node, v);
        },
      });
      if (type === 3 || type === 8) {
        Object.defineProperty(node, "data", {
          enumerable: true,
          configurable: true,
          get: function () {
            return node._data;
          },
          set: function (v) {
            node._data = v === null || v === undefined ? "" : String(v);
            D.changed(node);
          },
        });
        Object.defineProperty(node, "nodeValue", {
          enumerable: true,
          configurable: true,
          get: function () {
            return node._data;
          },
          set: function (v) {
            node._data = v === null || v === undefined ? "" : String(v);
            D.changed(node);
          },
        });
        Object.defineProperty(node, "length", {
          enumerable: true,
          configurable: true,
          get: function () {
            return node._data.length;
          },
        });
      } else {
        Object.defineProperty(node, "nodeValue", {
          enumerable: true,
          configurable: true,
          get: function () {
            return null;
          },
          set: function () {},
        });
      }

      node.hasChildNodes = function () {
        return !!(node._children && node._children.length);
      };
      node.getRootNode = function () {
        var n = node;
        while (n.parentNode) n = n.parentNode;
        return n;
      };
      node.contains = function (other) {
        var n = other;
        while (n) {
          if (n === node) return true;
          n = n.parentNode;
        }
        return false;
      };
      node.compareDocumentPosition = function (other) {
        return D.compare(node, other);
      };
      node.normalize = noop;
      node.appendChild = function (child) {
        return D.insert(node, D.asNode(child));
      };
      node.insertBefore = function (child, ref) {
        return D.insert(node, D.asNode(child), ref || null);
      };
      node.removeChild = function (child) {
        D.removeChildNode(node, child);
        return child;
      };
      node.replaceChild = function (nw, old) {
        var node2 = D.asNode(nw);
        if (node2 !== old) D.insert(node, node2, old);
        D.removeChildNode(node, old);
        return old;
      };
      node.append = function () {
        D.appendArgs(node, arguments);
      };
      node.prepend = function () {
        var ref = node._children.length ? node._children[0] : null;
        for (var i = 0; i < arguments.length; i++) D.insert(node, D.asNode(arguments[i]), ref);
      };
      node.replaceChildren = function () {
        D.clearChildren(node);
        D.appendArgs(node, arguments);
      };
      node.remove = function () {
        if (node.parentNode) D.removeChildNode(node.parentNode, node);
      };
      node.before = function () {
        var p = node.parentNode;
        if (!p) return;
        for (var i = 0; i < arguments.length; i++) D.insert(p, D.asNode(arguments[i]), node);
      };
      node.after = function () {
        var p = node.parentNode;
        if (!p) return;
        var ref = node.nextSibling;
        for (var i = 0; i < arguments.length; i++) D.insert(p, D.asNode(arguments[i]), ref);
      };
      node.replaceWith = function () {
        var p = node.parentNode;
        if (!p) return;
        var ref = node.nextSibling;
        for (var i = 0; i < arguments.length; i++) D.insert(p, D.asNode(arguments[i]), ref);
        D.removeChildNode(p, node);
      };
      node.cloneNode = function (deep) {
        return D.clone(node, !!deep);
      };
      node.addEventListener = function (type, fn, options) {
        D.addListener(node, type, fn, options);
      };
      node.removeEventListener = function (type, fn, options) {
        D.removeListener(node, type, fn, options);
      };
      node.dispatchEvent = function (ev) {
        return D.dispatch(node, ev);
      };
      return node;
    };

    D.sibling = function (node, dir, elementsOnly) {
      var p = node.parentNode;
      if (!p || !p._children) return null;
      var i = p._children.indexOf(node);
      if (i < 0) return null;
      i += dir;
      while (i >= 0 && i < p._children.length) {
        var n = p._children[i];
        if (!elementsOnly || n.nodeType === 1) return n;
        i += dir;
      }
      return null;
    };
    D.isConnected = function (node) {
      var n = node;
      while (n) {
        if (n.nodeType === 9) return true;
        n = n.parentNode;
      }
      return false;
    };
    D.compare = function (a, b) {
      if (a === b) return 0;
      if (!a || !b) return 1;
      if (a.contains(b)) return 20;
      if (b.contains(a)) return 10;
      var ra = a.getRootNode ? a.getRootNode() : null;
      var rb = b.getRootNode ? b.getRootNode() : null;
      if (ra !== rb) return 33;
      var order = [];
      D.walkAll(ra, function (n) {
        order.push(n);
      });
      return order.indexOf(a) < order.indexOf(b) ? 4 : 2;
    };

    D.asNode = function (v) {
      if (v && typeof v === "object" && typeof v.nodeType === "number") return v;
      return D.newText(v);
    };
    D.insert = function (parent, child, ref) {
      if (!parent || !child) return child;
      if (child.nodeType === 11) {
        var kids = child._children.slice();
        for (var i = 0; i < kids.length; i++) D.insert(parent, kids[i], ref);
        return child;
      }
      if (child.parentNode) D.removeChildNode(child.parentNode, child);
      var list = parent._children;
      var idx = ref ? list.indexOf(ref) : -1;
      if (idx < 0) list.push(child);
      else list.splice(idx, 0, child);
      child.parentNode = parent;
      D.changed(parent);
      return child;
    };
    D.removeChildNode = function (parent, child) {
      if (!parent || !child) return child;
      var list = parent._children;
      var i = list.indexOf(child);
      if (i < 0) return child;
      list.splice(i, 1);
      child.parentNode = null;
      D.changed(parent);
      return child;
    };
    D.clearChildren = function (node) {
      var kids = node._children.slice();
      for (var i = 0; i < kids.length; i++) D.removeChildNode(node, kids[i]);
      if (node._children.length) node._children = [];
    };
    D.appendArgs = function (node, args) {
      for (var i = 0; i < args.length; i++) D.insert(node, D.asNode(args[i]));
    };
    D.insertAdjacent = function (el, position, nodes) {
      var pos = String(position).toLowerCase();
      var p = el.parentNode;
      if (pos === "beforebegin") {
        if (!p) return;
        for (var i = 0; i < nodes.length; i++) D.insert(p, nodes[i], el);
      } else if (pos === "afterbegin") {
        var ref = el._children.length ? el._children[0] : null;
        for (var j = 0; j < nodes.length; j++) D.insert(el, nodes[j], ref);
      } else if (pos === "beforeend") {
        for (var k = 0; k < nodes.length; k++) D.insert(el, nodes[k]);
      } else if (pos === "afterend") {
        if (!p) return;
        var after = el.nextSibling;
        for (var m = 0; m < nodes.length; m++) D.insert(p, nodes[m], after);
      }
    };
    D.textOf = function (node) {
      if (!node) return "";
      if (node.nodeType === 3) return node._data || "";
      if (node.nodeType === 8) return "";
      var out = "";
      var kids = node._children || D.empty;
      for (var i = 0; i < kids.length; i++) out += D.textOf(kids[i]);
      return out;
    };
    D.setText = function (node, value) {
      var text = value === null || value === undefined ? "" : String(value);
      D.clearChildren(node);
      if (text !== "") D.insert(node, D.newText(text));
      D.changed(node);
    };

    D.newText = function (data) {
      var n = { _data: data === null || data === undefined ? "" : String(data) };
      D.initNode(n, 3, "#text");
      return n;
    };
    D.newComment = function (data) {
      var n = { _data: data === null || data === undefined ? "" : String(data) };
      D.initNode(n, 8, "#comment");
      return n;
    };
    D.newFragment = function () {
      var n = {};
      D.initNode(n, 11, "#document-fragment");
      return n;
    };

    D.clone = function (node, deep) {
      if (!node) return null;
      var copy = null;
      if (node.nodeType === 1) {
        copy = makeElement(node.ownerDocument, node.prefix ? node.prefix + ":" + node._tag : node._tag, node.namespaceURI);
        for (var k in node._attrs) copy._attrs[k] = node._attrs[k];
        copy._id = node._attrs.id === undefined ? "" : node._attrs.id;
      } else if (node.nodeType === 3) {
        copy = D.newText(node._data);
      } else if (node.nodeType === 8) {
        copy = D.newComment(node._data);
      } else if (node.nodeType === 11) {
        copy = D.newFragment();
      } else if (node.nodeType === 9) {
        copy = makeDocument();
      }
      if (!copy) return null;
      if (deep && node._children) {
        for (var i = 0; i < node._children.length; i++) D.insert(copy, D.clone(node._children[i], true));
      }
      return copy;
    };

    D.qname = function (node) {
      return (node.prefix ? node.prefix + ":" : "") + node._tag;
    };
    D.escapeText = function (s) {
      return String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
    };
    D.escapeAttr = function (s) {
      return String(s)
        .replace(/&/g, "&amp;")
        .replace(/</g, "&lt;")
        .replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
    };
    D.serializeChildren = function (node) {
      var out = "";
      var kids = node._children || D.empty;
      for (var i = 0; i < kids.length; i++) out += D.serialize(kids[i]);
      return out;
    };
    D.serialize = function (node) {
      if (!node) return "";
      var t = node.nodeType;
      if (t === 3) return D.escapeText(node._data);
      if (t === 8) return "<!--" + (node._data || "") + "-->";
      if (t === 9 || t === 11) return D.serializeChildren(node);
      var tag = D.qname(node);
      var out = "<" + tag;
      for (var k in node._attrs) out += " " + k + '="' + D.escapeAttr(node._attrs[k]) + '"';
      if (!node._children.length) return out + "/>";
      return out + ">" + D.serializeChildren(node) + "</" + tag + ">";
    };

    D.setInner = function (node, value) {
      D.clearChildren(node);
      var text = value === null || value === undefined ? "" : String(value);
      if (text === "") return;
      var ns = node.nodeType === 1 && node.namespaceURI === D.html ? "html" : "xul";
      D.parseInto(node, text, ns);
    };
    D.parseFragment = function (d, markup, ns) {
      var frag = D.newFragment();
      var hint = ns === D.html ? "html" : "xul";
      D.parseInto(frag, markup, hint);
      var kids = frag._children.slice();
      for (var i = 0; i < kids.length; i++) kids[i].parentNode = null;
      frag._children = [];
      return kids;
    };
    D.parseInto = function (target, markup, hint) {
      var text = markup === null || markup === undefined ? "" : String(markup);
      if (text === "") return;
      var parsed = null;
      try {
        parsed = JSON.parse(H.parseMarkup(text, hint || "xul"));
      } catch (e) {
        H.log("error", "parse markup: " + e);
        return;
      }
      if (!parsed || !parsed.nodes) return;
      D.buildNodes(target, parsed.nodes, hint || "xul");
    };
    D.buildNodes = function (target, nodes, hint) {
      for (var i = 0; i < nodes.length; i++) {
        var raw = nodes[i];
        if (!raw) continue;
        if (raw.type === "text") {
          D.insert(target, D.newText(raw.text));
          continue;
        }
        if (raw.type === "comment") {
          D.insert(target, D.newComment(raw.text));
          continue;
        }
        var ns = D.nsOf(raw.ns, raw.name, hint);
        var el = makeElement(doc, raw.name, ns);
        if (raw.attrs) {
          for (var k in raw.attrs) el.setAttribute(k, raw.attrs[k]);
        }
        D.insert(target, el);
        if (raw.children && raw.children.length) {
          D.buildNodes(el, raw.children, ns === D.html ? "html" : "xul");
        }
      }
    };
    D.nsOf = function (nsName, name, hint) {
      if (nsName === "html") return D.html;
      if (nsName === "xul") return D.xul;
      if (nsName === "svg") return D.svg;
      var at = String(name).indexOf(":");
      if (at > 0) {
        var p = name.slice(0, at);
        if (p === "html") return D.html;
        if (p === "xul") return D.xul;
        if (p === "svg") return D.svg;
      }
      return hint === "html" ? D.html : D.xul;
    };

    D.hasClass = function (el, name) {
      var c = el._attrs["class"];
      if (!c) return false;
      var parts = String(c).split(/\s+/);
      for (var i = 0; i < parts.length; i++) if (parts[i] === name) return true;
      return false;
    };

    D.classListOf = function (el) {
      if (el._cache && el._cache.classList) return el._cache.classList;
      function list() {
        var c = el._attrs["class"];
        var out = [];
        if (!c) return out;
        var parts = String(c).split(/\s+/);
        for (var i = 0; i < parts.length; i++) if (parts[i]) out.push(parts[i]);
        return out;
      }
      function save(arr) {
        if (arr.length) el.setAttribute("class", arr.join(" "));
        else el.removeAttribute("class");
      }
      var api = {
        add: function () {
          var cur = list();
          for (var i = 0; i < arguments.length; i++) {
            var n = String(arguments[i]);
            if (cur.indexOf(n) < 0) cur.push(n);
          }
          save(cur);
        },
        remove: function () {
          var cur = list();
          for (var i = 0; i < arguments.length; i++) {
            var j = cur.indexOf(String(arguments[i]));
            if (j >= 0) cur.splice(j, 1);
          }
          save(cur);
        },
        contains: function (n) {
          return list().indexOf(String(n)) >= 0;
        },
        toggle: function (n, force) {
          var name = String(n);
          var has = list().indexOf(name) >= 0;
          var want = force === undefined ? !has : !!force;
          if (want === has) return want;
          if (want) api.add(name);
          else api.remove(name);
          return want;
        },
        replace: function (a, b) {
          var cur = list();
          var i = cur.indexOf(String(a));
          if (i < 0) return false;
          cur[i] = String(b);
          save(cur);
          return true;
        },
        item: function (i) {
          return list()[i] === undefined ? null : list()[i];
        },
        forEach: function (fn, thisArg) {
          var cur = list();
          for (var i = 0; i < cur.length; i++) fn.call(thisArg, cur[i], i, proxy);
        },
      };
      var proxy = new Proxy(api, {
        get: function (t, key) {
          if (typeof key === "symbol") return undefined;
          var k = String(key);
          if (k in t) return t[k];
          if (k === "length") return list().length;
          if (k === "value") return el._attrs["class"] === undefined ? "" : el._attrs["class"];
          if (/^\d+$/.test(k)) return list()[Number(k)] === undefined ? null : list()[Number(k)];
          return undefined;
        },
        set: function (t, key, v) {
          var k = String(key);
          if (k === "value") {
            save(String(v).split(/\s+/).filter(Boolean));
            return true;
          }
          if (/^\d+$/.test(k)) {
            var cur = list();
            cur[Number(k)] = String(v);
            save(cur);
            return true;
          }
          t[k] = v;
          return true;
        },
        has: function (t, key) {
          return typeof key !== "symbol" && String(key) in t;
        },
        ownKeys: function () {
          return Object.keys(api);
        },
        getOwnPropertyDescriptor: function (t, key) {
          return { value: api[String(key)], enumerable: true, configurable: true, writable: true };
        },
      });
      if (!el._cache) el._cache = {};
      el._cache.classList = proxy;
      return proxy;
    };

    D.datasetOf = function (el) {
      if (el._cache && el._cache.dataset) return el._cache.dataset;
      function dash(k) {
        return String(k).replace(/[A-Z]/g, function (m) {
          return "-" + m.toLowerCase();
        });
      }
      function camel(k) {
        return String(k).replace(/-([a-z])/g, function (m, c) {
          return c.toUpperCase();
        });
      }
      var proxy = new Proxy(
        {},
        {
          get: function (t, key) {
            if (typeof key === "symbol") return undefined;
            var v = el._attrs["data-" + dash(key)];
            return v === undefined ? undefined : v;
          },
          set: function (t, key, v) {
            el.setAttribute("data-" + dash(key), String(v));
            return true;
          },
          has: function (t, key) {
            return typeof key !== "symbol" && "data-" + dash(key) in el._attrs;
          },
          deleteProperty: function (t, key) {
            delete el._attrs["data-" + dash(key)];
            D.changed(el);
            return true;
          },
          ownKeys: function () {
            var out = [];
            for (var k in el._attrs) if (k.indexOf("data-") === 0) out.push(camel(k.slice(5)));
            return out;
          },
          getOwnPropertyDescriptor: function (t, key) {
            var v = el._attrs["data-" + dash(key)];
            if (v === undefined) return undefined;
            return { value: v, enumerable: true, configurable: true, writable: true };
          },
        }
      );
      if (!el._cache) el._cache = {};
      el._cache.dataset = proxy;
      return proxy;
    };

    D.styleOf = function (el) {
      if (el._cache && el._cache.style) return el._cache.style;
      var map = {};
      function parse(text) {
        map = {};
        var parts = String(text === undefined || text === null ? "" : text).split(";");
        for (var i = 0; i < parts.length; i++) {
          var part = parts[i];
          var c = part.indexOf(":");
          if (c < 0) continue;
          var k = part.slice(0, c).trim();
          var v = part.slice(c + 1).trim();
          if (k) map[k] = v;
        }
      }
      function text() {
        var out = [];
        for (var k in map) out.push(k + ": " + map[k] + ";");
        return out.join(" ");
      }
      function write() {
        var t = text();
        if (t) el._attrs.style = t;
        else delete el._attrs.style;
        D.changed(el);
      }
      parse(el._attrs.style);
      var api = {
        setProperty: function (n, v) {
          if (!n) return;
          map[String(n)] = String(v);
          write();
        },
        getPropertyValue: function (n) {
          var v = map[String(n)];
          return v === undefined ? "" : v;
        },
        removeProperty: function (n) {
          var k = String(n);
          var old = map[k] === undefined ? "" : map[k];
          delete map[k];
          write();
          return old;
        },
        item: function (i) {
          var keys = Object.keys(map);
          return keys[i] === undefined ? "" : keys[i];
        },
      };
      var proxy = new Proxy(api, {
        get: function (t, key) {
          if (typeof key === "symbol") return undefined;
          var k = String(key);
          if (k in t) return t[k];
          if (k === "cssText") return text();
          if (k === "length") return Object.keys(map).length;
          if (/^\d+$/.test(k)) {
            var keys = Object.keys(map);
            return keys[Number(k)] === undefined ? "" : keys[Number(k)];
          }
          return map[k] === undefined ? "" : map[k];
        },
        set: function (t, key, v) {
          var k = String(key);
          if (k === "cssText") {
            parse(v);
            write();
            return true;
          }
          if (k in t) {
            t[k] = v;
            return true;
          }
          var val = v === null || v === undefined ? "" : String(v);
          if (val === "") delete map[k];
          else map[k] = val;
          write();
          return true;
        },
        has: function (t, key) {
          if (typeof key === "symbol") return false;
          var k = String(key);
          return k in t || map[k] !== undefined;
        },
        deleteProperty: function (t, key) {
          delete map[String(key)];
          write();
          return true;
        },
        ownKeys: function () {
          return Object.keys(map);
        },
        getOwnPropertyDescriptor: function (t, key) {
          var v = map[String(key)];
          if (v === undefined) return undefined;
          return { value: v, enumerable: true, configurable: true, writable: true };
        },
      });
      if (!el._cache) el._cache = {};
      el._cache.style = proxy;
      el._cache.styleParse = parse;
      return proxy;
    };

    D.computedStyle = function () {
      var api = {
        getPropertyValue: function () {
          return "";
        },
        item: function () {
          return "";
        },
      };
      return new Proxy(api, {
        get: function (t, key) {
          if (typeof key === "symbol") return undefined;
          var k = String(key);
          if (k in t) return t[k];
          if (k === "length") return 0;
          if (k === "cssText") return "";
          return "";
        },
        set: function () {
          return true;
        },
        has: function () {
          return true;
        },
        ownKeys: function () {
          return Object.keys(api);
        },
        getOwnPropertyDescriptor: function () {
          return { value: "", enumerable: true, configurable: true, writable: true };
        },
      });
    };

    D.walkAll = function (node, fn) {
      fn(node);
      var kids = node._children;
      if (!kids) return;
      var copy = kids.slice();
      for (var i = 0; i < copy.length; i++) D.walkAll(copy[i], fn);
    };
    D.byTag = function (root, tag) {
      var want = String(tag).toLowerCase();
      var out = [];
      D.walkAll(root, function (n) {
        if (n.nodeType !== 1 || n === root) return;
        if (want === "*" || n._local === want) out.push(n);
      });
      return out;
    };
    D.byClass = function (root, names) {
      var want = String(names).split(/\s+/).filter(Boolean);
      var out = [];
      D.walkAll(root, function (n) {
        if (n.nodeType !== 1 || n === root) return;
        for (var i = 0; i < want.length; i++) if (!D.hasClass(n, want[i])) return;
        out.push(n);
      });
      return out;
    };

    function closing(s, start, open, close) {
      var depth = 0;
      for (var i = start; i < s.length; i++) {
        var c = s.charAt(i);
        if (c === open) depth++;
        else if (c === close) {
          depth--;
          if (depth === 0) return i;
        }
      }
      return -1;
    }

    D.parseCompound = function (text) {
      var comp = { tag: "", id: "", classes: [], attrs: [], pseudos: [] };
      var s = String(text);
      var i = 0;
      var stop = /[\s#.\[:>]/;
      while (i < s.length) {
        var c = s.charAt(i);
        if (c === "#") {
          i++;
          var st = i;
          while (i < s.length && !stop.test(s.charAt(i))) i++;
          comp.id += s.slice(st, i);
        } else if (c === ".") {
          i++;
          var st2 = i;
          while (i < s.length && !stop.test(s.charAt(i))) i++;
          comp.classes.push(s.slice(st2, i));
        } else if (c === "[") {
          var end = closing(s, i, "[", "]");
          if (end < 0) end = s.length - 1;
          var body = s.slice(i + 1, end);
          i = end + 1;
          var m = /^\s*([^\^$*~|=\s]+)\s*(\^=|\$=|\*=|~=|\|=|=)?\s*([\s\S]*?)\s*$/.exec(body);
          if (m) {
            var val = m[3] === undefined ? "" : m[3];
            if ((val.charAt(0) === '"' && val.charAt(val.length - 1) === '"') || (val.charAt(0) === "'" && val.charAt(val.length - 1) === "'")) {
              val = val.slice(1, val.length - 1);
            }
            comp.attrs.push({ name: m[1].toLowerCase(), op: m[2] || null, value: val });
          }
        } else if (c === ":") {
          i++;
          var name = "";
          while (i < s.length && /[A-Za-z0-9_-]/.test(s.charAt(i))) {
            name += s.charAt(i);
            i++;
          }
          var arg = null;
          if (s.charAt(i) === "(") {
            var end2 = closing(s, i, "(", ")");
            if (end2 < 0) end2 = s.length - 1;
            arg = s.slice(i + 1, end2);
            i = end2 + 1;
          }
          comp.pseudos.push({ name: name.toLowerCase(), arg: arg });
        } else {
          var st3 = i;
          while (i < s.length && !stop.test(s.charAt(i))) i++;
          comp.tag += s.slice(st3, i);
        }
      }
      comp.tag = comp.tag.toLowerCase();
      return comp;
    };

    D.parseSelector = function (selector) {
      var s = String(selector);
      var groups = [];
      var parts = [];
      var buf = "";
      var comb = null;
      var pending = " ";
      var i = 0;
      while (i < s.length) {
        var c = s.charAt(i);
        if (c === "(" || c === "[") {
          var end = closing(s, i, c, c === "(" ? ")" : "]");
          if (end < 0) end = s.length - 1;
          buf += s.slice(i, end + 1);
          i = end + 1;
          continue;
        }
        if (c === ",") {
          if (buf) {
            parts.push({ compound: D.parseCompound(buf), comb: comb });
            buf = "";
          }
          if (parts.length) groups.push(parts);
          parts = [];
          comb = null;
          pending = " ";
          i++;
          continue;
        }
        if (c === ">" || c === " ") {
          if (buf) {
            parts.push({ compound: D.parseCompound(buf), comb: comb });
            buf = "";
            comb = pending;
          }
          if (c === ">") {
            comb = ">";
            pending = ">";
          }
          i++;
          continue;
        }
        buf += c;
        i++;
      }
      if (buf) parts.push({ compound: D.parseCompound(buf), comb: comb });
      if (parts.length) groups.push(parts);
      return groups;
    };

    D.matchCompound = function (el, c) {
      if (c.tag && c.tag !== "*") {
        var t = c.tag;
        var ci = t.indexOf(":");
        if (ci > 0) {
          var p = t.slice(0, ci);
          var l = t.slice(ci + 1);
          if (el._local !== l) return false;
          if (p === "html" && el.namespaceURI !== D.html) return false;
          if (p === "xul" && el.namespaceURI !== D.xul) return false;
        } else if (el._local !== t) {
          return false;
        }
      }
      if (c.id && (el._attrs.id === undefined ? "" : el._attrs.id) !== c.id) return false;
      for (var i = 0; i < c.classes.length; i++) {
        if (!D.hasClass(el, c.classes[i])) return false;
      }
      for (var j = 0; j < c.attrs.length; j++) {
        var a = c.attrs[j];
        var v = el._attrs[a.name];
        if (v === undefined) return false;
        if (!a.op) continue;
        if (a.op === "=") {
          if (v !== a.value) return false;
        } else if (a.op === "^=") {
          if (v.indexOf(a.value) !== 0) return false;
        } else if (a.op === "$=") {
          if (v.length < a.value.length || v.slice(v.length - a.value.length) !== a.value) return false;
        } else if (a.op === "*=") {
          if (v.indexOf(a.value) < 0) return false;
        } else if (a.op === "~=") {
          if ((" " + v + " ").indexOf(" " + a.value + " ") < 0) return false;
        } else if (a.op === "|=") {
          if (v !== a.value && v.indexOf(a.value + "-") !== 0) return false;
        }
      }
      for (var k = 0; k < c.pseudos.length; k++) {
        var ps = c.pseudos[k];
        if (ps.name === "not") {
          if (!ps.arg || D.matches(el, ps.arg)) return false;
        } else if (ps.name === "first-child") {
          if (D.sibling(el, -1, true)) return false;
        } else if (ps.name === "last-child") {
          if (D.sibling(el, 1, true)) return false;
        } else if (ps.name === "checked") {
          if (!D.truthy(el._attrs.checked)) return false;
        } else if (ps.name === "disabled") {
          if (!D.truthy(el._attrs.disabled)) return false;
        } else if (ps.name === "enabled") {
          if (D.truthy(el._attrs.disabled)) return false;
        } else if (ps.name === "empty") {
          if (el._children.length) return false;
        } else if (ps.name === "root") {
          if (doc.documentElement !== el) return false;
        }
      }
      return true;
    };

    D.matchFrom = function (el, parts, idx) {
      if (!D.matchCompound(el, parts[idx].compound)) return false;
      if (idx === 0) return true;
      var comb = parts[idx].comb;
      var parent = el.parentNode;
      if (comb === ">") {
        return parent && parent.nodeType === 1 ? D.matchFrom(parent, parts, idx - 1) : false;
      }
      while (parent && parent.nodeType === 1) {
        if (D.matchFrom(parent, parts, idx - 1)) return true;
        parent = parent.parentNode;
      }
      return false;
    };
    D.matchComplex = function (el, parts) {
      if (!parts.length) return false;
      return D.matchFrom(el, parts, parts.length - 1);
    };
    D.matches = function (el, selector) {
      if (!el || el.nodeType !== 1) return false;
      var groups = D.parseSelector(selector);
      for (var i = 0; i < groups.length; i++) {
        if (D.matchComplex(el, groups[i])) return true;
      }
      return false;
    };
    D.queryAll = function (root, selector) {
      var groups = D.parseSelector(selector);
      var out = [];
      if (!groups.length) return out;
      D.walkAll(root, function (n) {
        if (n.nodeType !== 1 || n === root) return;
        for (var i = 0; i < groups.length; i++) {
          if (D.matchComplex(n, groups[i])) {
            out.push(n);
            return;
          }
        }
      });
      return out;
    };

    D.isCommandElement = function (el) {
      var t = el._tag;
      return (
        t === "button" ||
        t === "checkbox" ||
        t === "radio" ||
        t === "menuitem" ||
        t === "menu" ||
        t === "toolbarbutton" ||
        t === "colorpicker" ||
        t === "datepicker" ||
        (t === "input" && (el._attrs.type === "button" || el._attrs.type === "submit" || el._attrs.type === "checkbox" || el._attrs.type === "radio"))
      );
    };

    D.newEvent = function (type, init) {
      var ev = {
        type: String(type),
        bubbles: true,
        cancelable: true,
        defaultPrevented: false,
        target: null,
        currentTarget: null,
        eventPhase: 2,
        detail: null,
        timeStamp: 0,
        isTrusted: false,
        _stopped: false,
        _stoppedImmediate: false,
      };
      ev.preventDefault = function () {
        ev.defaultPrevented = true;
      };
      ev.stopPropagation = function () {
        ev._stopped = true;
      };
      ev.stopImmediatePropagation = function () {
        ev._stopped = true;
        ev._stoppedImmediate = true;
      };
      ev.composedPath = function () {
        return [];
      };
      ev.initEvent = function (t, bubbles, cancelable) {
        ev.type = String(t);
        ev.bubbles = !!bubbles;
        ev.cancelable = !!cancelable;
      };
      if (init) for (var k in init) ev[k] = init[k];
      return ev;
    };

    D.addListener = function (node, type, fn, options) {
      if (!fn) return;
      var capture = false;
      var once = false;
      if (typeof options === "boolean") capture = options;
      else if (options && typeof options === "object") {
        capture = !!options.capture;
        once = !!options.once;
      }
      if (!node._listeners) node._listeners = [];
      node._listeners.push({ type: String(type), fn: fn, capture: capture, once: once });
    };
    D.removeListener = function (node, type, fn, options) {
      var t = String(type);
      var list = node._listeners || [];
      for (var i = list.length - 1; i >= 0; i--) {
        if (list[i].type === t && list[i].fn === fn) {
          list.splice(i, 1);
          return;
        }
      }
    };
    D.callListener = function (node, l, ev) {
      try {
        if (typeof l.fn === "function") l.fn.call(node, ev);
        else if (l.fn && typeof l.fn.handleEvent === "function") l.fn.handleEvent(ev);
      } catch (e) {
        H.log("error", "listener: " + (e && e.stack ? e.stack : e));
      }
    };
    D.inlineHandler = function (node, type) {
      var code = node._attrs ? node._attrs["on" + type] : null;
      if (!code) return null;
      if (!node._inline) node._inline = {};
      var cache = node._inline;
      var key = "h:" + code;
      if (!(key in cache)) {
        try {
          cache[key] = new Function("event", "document", "window", code);
        } catch (e) {
          H.log("error", "inline handler: " + e);
          cache[key] = null;
        }
      }
      return cache[key];
    };
    D.fire = function (node, ev) {
      var list = node._listeners ? node._listeners.slice() : [];
      for (var i = 0; i < list.length; i++) {
        var l = list[i];
        if (l.type !== ev.type && l.type !== "*") continue;
        if (l.once) D.removeListener(node, l.type, l.fn);
        D.callListener(node, l, ev);
        if (ev._stoppedImmediate) return;
      }
      var inline = D.inlineHandler(node, ev.type);
      if (inline) {
        var d = node.nodeType === 9 ? node : node.ownerDocument;
        var w = d && d.defaultView ? d.defaultView : globalThis;
        try {
          inline.call(node, ev, d, w);
        } catch (e) {
          H.log("error", "inline: " + (e && e.stack ? e.stack : e));
        }
      }
      var prop = node["on" + ev.type];
      if (typeof prop === "function") {
        try {
          prop.call(node, ev);
        } catch (e2) {
          H.log("error", "handler: " + (e2 && e2.stack ? e2.stack : e2));
        }
      }
    };
    D.dispatch = function (target, ev) {
      if (!ev) return true;
      if (!ev.type) ev.type = "";
      if (typeof ev.preventDefault !== "function") {
        ev.preventDefault = function () {
          ev.defaultPrevented = true;
        };
        ev.stopPropagation = function () {
          ev._stopped = true;
        };
        ev.stopImmediatePropagation = function () {
          ev._stopped = true;
          ev._stoppedImmediate = true;
        };
      }
      ev.target = target;
      ev._stopped = false;
      ev._stoppedImmediate = false;
      var path = [];
      var n = target;
      while (n) {
        path.push(n);
        n = n.parentNode;
      }
      for (var i = 0; i < path.length; i++) {
        ev.currentTarget = path[i];
        D.fire(path[i], ev);
        if (ev._stopped) break;
      }
      ev.currentTarget = null;
      return !ev.defaultPrevented;
    };

    D.initNode(doc, 9, "#document");
    Object.defineProperty(doc, "textContent", {
      enumerable: true,
      configurable: true,
      get: function () {
        return null;
      },
      set: function () {},
    });

    D.createElement = function (tag) {
      return makeElement(doc, tag, D.html);
    };
    doc.createElement = D.createElement;
    doc.createElementNS = function (ns, tag) {
      if (ns && typeof ns === "object") {
        return makeElement(doc, ns.qualifiedName || ns.localName || String(tag), ns.namespaceURI);
      }
      return makeElement(doc, tag, ns);
    };
    doc.createXULElement = function (tag) {
      return makeElement(doc, tag, D.xul);
    };
    doc.createTextNode = function (data) {
      return D.newText(data);
    };
    doc.createComment = function (data) {
      return D.newComment(data);
    };
    doc.createDocumentFragment = function () {
      return D.newFragment();
    };
    doc.createAttribute = function (name) {
      return { name: String(name), value: "", nodeName: String(name), nodeType: 2 };
    };
    doc.createEvent = function (type) {
      return D.newEvent(type || "Event");
    };
    D.adopt = function (node, target) {
      (function adopt(n) {
        n.ownerDocument = target;
        var kids = n._children || D.empty;
        for (var i = 0; i < kids.length; i++) adopt(kids[i]);
      })(node);
      return node;
    };
    doc.importNode = function (node, deep) {
      return D.adopt(D.clone(node, !!deep), doc);
    };
    doc.adoptNode = function (node) {
      return D.adopt(node, doc);
    };
    doc.createTreeWalker = function (root, whatToShow, filter) {
      var walker = {
        root: root,
        currentNode: root,
        whatToShow: whatToShow === undefined ? 0xffffffff : whatToShow,
        filter: filter || null,
        nextNode: function () {
          var n = walker.currentNode;
          if (n._children && n._children.length) {
            walker.currentNode = n._children[0];
            return walker.currentNode;
          }
          while (n && n !== root) {
            if (n.nextSibling) {
              walker.currentNode = n.nextSibling;
              return walker.currentNode;
            }
            n = n.parentNode;
          }
          return null;
        },
        parentNode: function () {
          var p = walker.currentNode.parentNode;
          if (!p || !root.contains(p)) return null;
          walker.currentNode = p;
          return p;
        },
      };
      return walker;
    };
    doc.createRange = function () {
      var range = {
        selectNodeContents: function (node) {
          range._node = node;
        },
        selectNode: function (node) {
          range._node = node.parentNode;
        },
        extractContents: function () {
          var frag = D.newFragment();
          if (!range._node) return frag;
          var kids = range._node._children.slice();
          for (var i = 0; i < kids.length; i++) D.insert(frag, kids[i]);
          return frag;
        },
        setStart: noop,
        setEnd: noop,
        cloneContents: function () {
          var frag = D.newFragment();
          if (!range._node) return frag;
          var kids = range._node._children.slice();
          for (var i = 0; i < kids.length; i++) D.insert(frag, D.clone(kids[i], true));
          return frag;
        },
      };
      return range;
    };

    doc.getElementsByTagName = function (tag) {
      return D.byTag(doc, tag);
    };
    doc.getElementsByClassName = function (names) {
      return D.byClass(doc, names);
    };
    doc.querySelector = function (sel) {
      var list = D.queryAll(doc, String(sel));
      return list.length ? list[0] : null;
    };
    doc.querySelectorAll = function (sel) {
      return D.queryAll(doc, String(sel));
    };
    doc.getElementById = function (id) {
      var key = String(id);
      var hit = doc._ids.get(key);
      if (hit && hit.isConnected && hit._attrs.id === key) return hit;
      var found = null;
      D.walkAll(doc, function (n) {
        if (found || n.nodeType !== 1) return;
        if (n._attrs.id === key) found = n;
      });
      if (found) {
        doc._ids.set(key, found);
        return found;
      }
      var el = makeElement(doc, "div", D.xul);
      el.setAttribute("id", key);
      D.missingHolder().appendChild(el);
      H.missing("document.getElementById:" + key);
      return el;
    };
    doc.getSelection = function () {
      return { rangeCount: 0, toString: function () { return ""; }, removeAllRanges: noop, addRange: noop };
    };
    doc.hasFocus = function () {
      return false;
    };
    doc.exitFullscreen = function () {
      return Promise.resolve();
    };
    doc.elementFromPoint = function () {
      return null;
    };

    D.missingHolder = function () {
      if (doc._hidden && doc._hidden.parentNode) return doc._hidden;
      var holder = makeElement(doc, "vbox", D.xul);
      holder.setAttribute("id", "_missing_elements");
      holder.setAttribute("hidden", "true");
      var host = doc.body || doc.documentElement;
      if (host) host.appendChild(holder);
      else doc.appendChild(holder);
      doc._hidden = holder;
      return holder;
    };

    var head = makeElement(doc, "head", D.xul);
    var body = makeElement(doc, "body", D.xul);
    var root = makeElement(doc, "window", D.xul);
    root.appendChild(head);
    root.appendChild(body);
    doc.documentElement = root;
    doc.head = head;
    doc.body = body;
    doc.appendChild(root);

    Object.defineProperty(doc, "title", {
      enumerable: true,
      configurable: true,
      get: function () {
        var found = null;
        D.walkAll(head, function (n) {
          if (!found && n.nodeType === 1 && n._local === "title") found = n;
        });
        return found ? D.textOf(found) : "";
      },
      set: function (v) {
        var found = null;
        D.walkAll(head, function (n) {
          if (!found && n.nodeType === 1 && n._local === "title") found = n;
        });
        if (!found) {
          found = makeElement(doc, "title", D.xul);
          head.appendChild(found);
        }
        found.textContent = String(v);
      },
    });

    var presets = [
      "zotero-itemmenu",
      "zotero-collectionmenu",
      "menu_FilePopup",
      "menu_EditPopup",
      "menu_viewPopup",
      "menu_goPopup",
      "menu_ToolsPopup",
      "menu_HelpPopup",
      "sortSubmenuKeys",
      "zotero-tabs-menu",
      "zotero-items-tree",
      "zotero-collections-tree",
      "zotero-item-pane",
      "zotero-item-pane-content",
      "zotero-items-toolbar",
      "zotero-search-box",
      "zotero-tag-selector",
    ];
    for (var pi = 0; pi < presets.length; pi++) {
      var preset = makeElement(doc, "div", D.xul);
      preset.setAttribute("id", presets[pi]);
      D.missingHolder().appendChild(preset);
    }
    doc._buildFromJSON = function (nodes, hint) {
      var frag = D.newFragment();
      D.buildNodes(frag, nodes || [], hint || "xul");
      var kids = frag._children.slice();
      for (var i = 0; i < kids.length; i++) kids[i].parentNode = null;
      frag._children = [];
      return kids;
    };
    doc._setRoot = function (el) {
      if (doc.documentElement && doc.documentElement !== el) D.removeChildNode(doc, doc.documentElement);
      doc.documentElement = el;
      D.insert(doc, el);
    };

    return doc;
  }

  function makeWindow(doc) {
    var listeners = [];
    var win = {
      document: doc,
      location: { href: "chrome://zotero/content/standalone/standalone.xul" },
      ZoteroPane: {},
      get MozXULElement() {
        return globalThis.MozXULElement || { insertFTLIfNeeded: noop };
      },
      get XULElementBase() {
        return globalThis.XULElementBase;
      },
      innerWidth: 1440,
      innerHeight: 900,
      outerWidth: 1440,
      outerHeight: 900,
      devicePixelRatio: 2,
      navigator: { userAgent: "Zotero", platform: "MacIntel", language: "en-US" },
      screen: { width: 1440, height: 900 },
      activeElement: null,
      addEventListener: function (type, fn, options) {
        if (!fn) return;
        var once = !!(options && typeof options === "object" && options.once);
        listeners.push({ type: String(type), fn: fn, once: once });
      },
      removeEventListener: function (type, fn) {
        var t = String(type);
        for (var i = listeners.length - 1; i >= 0; i--) {
          if (listeners[i].type === t && listeners[i].fn === fn) {
            listeners.splice(i, 1);
            return;
          }
        }
      },
      dispatchEvent: function (ev) {
        var list = listeners.slice();
        for (var i = 0; i < list.length; i++) {
          if (list[i].type !== ev.type) continue;
          if (list[i].once) listeners.splice(listeners.indexOf(list[i]), 1);
          try {
            list[i].fn.call(win, ev);
          } catch (e) {
            H.log("error", "window listener: " + (e && e.stack ? e.stack : e));
          }
        }
        return true;
      },
      getComputedStyle: function () {
        return doc._dom.computedStyle();
      },
      matchMedia: function () {
        return { matches: false, addEventListener: noop, addListener: noop, removeEventListener: noop, removeListener: noop };
      },
      openDialog: noop,
      open: noop,
      close: noop,
      focus: noop,
      blur: noop,
      alert: noop,
      confirm: function () {
        return false;
      },
      prompt: function () {
        return null;
      },
      requestAnimationFrame: function (fn) {
        return globalThis.setTimeout(function () {
          fn(0);
        }, 16);
      },
      cancelAnimationFrame: function (id) {
        globalThis.clearTimeout(id);
      },
      setInterval: function (fn, ms) {
        return globalThis.setTimeout(fn, ms);
      },
      clearInterval: function (id) {
        globalThis.clearTimeout(id);
      },
      setTimeout: function (fn, ms) {
        return globalThis.setTimeout(fn, ms);
      },
      clearTimeout: function (id) {
        globalThis.clearTimeout(id);
      },
      fetch: function () {
        return Promise.reject(new Error("xpi: fetch 不可用"));
      },
    };
    win.window = win;
    win.self = win;
    win.top = win;
    win.parent = win;
    win.content = win;
    doc.defaultView = win;
    doc._dom.win = win;
    return win;
  }
  function Localization(resources, sync) {
    this.resources = resources;
    this.sync = sync;
  }
  Localization.prototype.formatMessagesSync = function (messages) {
    return (messages || []).map(function (m) {
      return { id: m.id, value: m.id, attributes: null };
    });
  };
  Localization.prototype.formatValueSync = function (id) {
    return String(id);
  };
  Localization.prototype.formatMessages = function (messages) {
    return Promise.resolve(this.formatMessagesSync(messages));
  };

  function ConsoleAPI(options) {
    this.options = options || {};
  }
  ConsoleAPI.prototype.log = noop;
  ConsoleAPI.prototype.debug = noop;
  ConsoleAPI.prototype.info = noop;
  ConsoleAPI.prototype.warn = noop;
  ConsoleAPI.prototype.error = noop;
  ConsoleAPI.prototype.trace = noop;
  ConsoleAPI.prototype.group = noop;
  ConsoleAPI.prototype.groupCollapsed = noop;
  ConsoleAPI.prototype.groupEnd = noop;

  function ProgressWindow(options) {
    this.options = options || {};
  }
  ProgressWindow.prototype.changeHeadline = noop;
  ProgressWindow.prototype.show = noop;
  ProgressWindow.prototype.close = noop;
  ProgressWindow.prototype.startCloseTimer = noop;
  ProgressWindow.prototype.ItemProgress = function (icon, text) {
    this.icon = icon;
    this.text = text;
  };
  ProgressWindow.prototype.ItemProgress.prototype.setProgress = noop;
  ProgressWindow.prototype.ItemProgress.prototype.setText = noop;
  ProgressWindow.prototype.ItemProgress.prototype.setIcon = noop;
  ProgressWindow.prototype.ItemProgress.prototype.setError = noop;

  var doc = makeDocument();
  var win = makeWindow(doc);

  var columns = [];
  var observers = [];
  var prefObservers = [];
  var pluginObservers = [];
  var readers = [];

  function prefKey(key, isGlobal) {
    var k = String(key);
    if (isGlobal === true || isGlobal === 1) return k;
    return "extensions.zotero." + k;
  }

  function notify(event, type, ids, extraData) {
    var data = extraData || {};
    observers.slice().forEach(function (o) {
      if (o.types && o.types.indexOf(type) < 0) return;
      if (o.ref && typeof o.ref.notify === "function") {
        try {
          o.ref.notify(event, type, ids, data);
        } catch (e) {
          H.log("error", String(e));
        }
      }
    });
  }

  var ItemPrototype = {
    getField: function (name) {
      var v = this._fields[String(name)];
      return v === undefined || v === null ? "" : String(v);
    },
    setField: function (name, value) {
      var key = String(name);
      var next = String(value);
      if (next === this.getField(key)) return;
      this._fields[key] = next;
      this._changed[key] = true;
    },
    getTags: function () {
      return this._tags.map(function (tag) {
        return { tag: tag };
      });
    },
    addTag: function (tag) {
      var t = String(tag);
      if (this._tags.indexOf(t) >= 0) return;
      this._tags.push(t);
      this._tagAdds[t] = true;
      delete this._tagRemoves[t];
    },
    removeTag: function (tag) {
      var t = String(tag);
      var i = this._tags.indexOf(t);
      if (i < 0) return;
      this._tags.splice(i, 1);
      this._tagRemoves[t] = true;
      delete this._tagAdds[t];
    },
    isRegularItem: function () {
      return ["attachment", "note", "annotation"].indexOf(this.itemType) < 0;
    },
    isAttachment: function () {
      return this.itemType === "attachment";
    },
    isNote: function () {
      return this.itemType === "note";
    },
    getCollections: function () {
      return [];
    },
    getDisplayTitle: function () {
      return this.getField("title");
    },
    saveTx: function () {
      var changed = Object.keys(this._changed);
      var adds = Object.keys(this._tagAdds);
      var removes = Object.keys(this._tagRemoves);
      if (!changed.length && !adds.length && !removes.length) {
        return Promise.resolve(this.id);
      }
      var fields = {};
      for (var i = 0; i < changed.length; i++) {
        fields[changed[i]] = this._fields[changed[i]];
      }
      H.saveItem(
        JSON.stringify({
          ID: this.id,
          Key: this.key,
          LibraryID: this.libraryID,
          ItemType: this.itemType,
          Fields: fields,
          TagsAdded: adds,
          TagsRemoved: removes,
          Deleted: this.deleted,
        })
      );
      this._changed = {};
      this._tagAdds = {};
      this._tagRemoves = {};
      notify("modify", "item", [this.id], {});
      return Promise.resolve(this.id);
    },
    eraseTx: function () {
      this.deleted = true;
      notify("delete", "item", [this.id], {});
      return Promise.resolve();
    },
  };

  function itemFromData(d) {
    var item = Object.create(ItemPrototype);
    item.id = d.ID;
    item.key = d.Key;
    item.libraryID = d.LibraryID;
    item.itemType = d.ItemType;
    item._fields = d.Fields || {};
    item._tags = (d.Tags || []).slice();
    item._changed = {};
    item._tagAdds = {};
    item._tagRemoves = {};
    item.deleted = Boolean(d.Deleted);
    return item;
  }

  function getItem(id) {
    var d = H.item(Number(id));
    return d ? itemFromData(d) : null;
  }

  function Item(id) {
    var item = getItem(id);
    if (!item) throw new Error("item not found: " + id);
    return item;
  }

  var windowPrefStates = [];
  var windowPrefObservers = [];

  function findWindowPrefState(targetWin, create) {
    var w = targetWin || win;
    for (var i = 0; i < windowPrefStates.length; i++) {
      if (windowPrefStates[i].win === w) return windowPrefStates[i];
    }
    if (!create) return null;
    var entry = { win: w, values: {}, has: {} };
    windowPrefStates.push(entry);
    return entry;
  }

  function notifyPrefObservers(fullKey, value) {
    prefObservers.slice().forEach(function (o) {
      if (o.key !== fullKey || typeof o.handler !== "function") return;
      try {
        o.handler(value);
      } catch (e) {
        H.log("error", "pref observer: " + String(e));
      }
    });
  }

  function notifyWindowPrefObservers(targetWin, fullKey, value) {
    var w = targetWin || win;
    windowPrefObservers.slice().forEach(function (o) {
      if (o.win !== w || o.key !== fullKey || typeof o.handler !== "function") return;
      try {
        o.handler(value);
      } catch (e) {
        H.log("error", "window pref observer: " + String(e));
      }
    });
  }

  var Prefs = track("Zotero.Prefs", {
    get: function (key, isGlobal) {
      return H.prefGet(prefKey(key, isGlobal));
    },
    set: function (key, value, isGlobal) {
      var fullKey = prefKey(key, isGlobal);
      var prev = H.prefGet(fullKey);
      H.prefSet(fullKey, value);
      if (prev !== value) {
        notifyPrefObservers(fullKey, value);
        windowPrefObservers.slice().forEach(function (o) {
          if (o.key !== fullKey || typeof o.handler !== "function") return;
          var st = findWindowPrefState(o.win, false);
          if (st && st.has[fullKey]) return;
          try {
            o.handler(value);
          } catch (e) {
            H.log("error", "window pref observer: " + String(e));
          }
        });
      }
    },
    clear: function (key, isGlobal) {
      H.prefClear(prefKey(key, isGlobal));
    },
    registerObserver: function (key, handler, isGlobal) {
      var id = nextId("prefobs");
      prefObservers.push({ id: id, key: prefKey(key, isGlobal), handler: handler });
      return id;
    },
    unregisterObserver: function (id) {
      for (var i = 0; i < prefObservers.length; i++) {
        if (prefObservers[i].id === id) {
          prefObservers.splice(i, 1);
          return;
        }
      }
      for (var j = 0; j < windowPrefObservers.length; j++) {
        if (windowPrefObservers[j].id === id) {
          windowPrefObservers.splice(j, 1);
          return;
        }
      }
    },
    getForWindow: function (targetWin, key, isGlobal) {
      var fullKey = prefKey(key, isGlobal);
      var st = findWindowPrefState(targetWin, false);
      if (st && st.has[fullKey]) return st.values[fullKey];
      return H.prefGet(fullKey);
    },
    setForWindow: function (targetWin, key, value, isGlobal) {
      var w = targetWin || win;
      var fullKey = prefKey(key, isGlobal);
      var st = findWindowPrefState(w, true);
      var had = Boolean(st.has[fullKey]);
      var prev = st.values[fullKey];
      st.values[fullKey] = value;
      st.has[fullKey] = true;
      if (!had || prev !== value) {
        notifyWindowPrefObservers(w, fullKey, value);
      }
    },
    clearForWindow: function (targetWin, key, isGlobal) {
      var w = targetWin || win;
      var fullKey = prefKey(key, isGlobal);
      var st = findWindowPrefState(w, false);
      if (!st || !st.has[fullKey]) return;
      delete st.values[fullKey];
      delete st.has[fullKey];
      notifyWindowPrefObservers(w, fullKey, H.prefGet(fullKey));
    },
    observeForWindow: function (targetWin, key, handler, isGlobal) {
      var w = targetWin || win;
      var id = nextId("winprefobs");
      windowPrefObservers.push({ id: id, win: w, key: prefKey(key, isGlobal), handler: handler });
      return id;
    },
  });

  var Items = track("Zotero.Items", {
    get: function (ids) {
      if (Array.isArray(ids)) {
        return ids.map(getItem).filter(function (it) {
          return it;
        });
      }
      return getItem(ids);
    },
    getAsync: function (ids) {
      return Promise.resolve(Items.get(ids));
    },
    getAll: function (libraryID) {
      var out = H.itemIDs()
        .map(getItem)
        .filter(function (it) {
          return it;
        });
      if (typeof libraryID === "number") {
        out = out.filter(function (it) {
          return it.libraryID === libraryID;
        });
      }
      return Promise.resolve(out);
    },
    getTopLevel: function (items) {
      var list = Array.isArray(items) ? items : items ? [items] : [];
      var out = [];
      var seen = {};
      list.forEach(function (it) {
        if (!it) return;
        var top = it.topLevelItem || it;
        if (seen[top.id]) return;
        seen[top.id] = true;
        out.push(top);
      });
      return out;
    },
  });

  var PreferencePanes = track("Zotero.PreferencePanes", {
    register: function (options) {
      H.reg("pane", 1);
      return Promise.resolve(options && options.id ? options.id : nextId("pane"));
    },
    unregister: function () {
      H.reg("pane", -1);
    },
  });

  var ItemTreeManager = track("Zotero.ItemTreeManager", {
    registerColumn: function (options) {
      var id = nextId("column");
      columns.push({ id: id, dataKey: options && options.dataKey, dataProvider: options && options.dataProvider });
      H.reg("column", 1);
      return id;
    },
    registerColumns: function (list) {
      return (list || []).map(function (options) {
        return ItemTreeManager.registerColumn(options);
      });
    },
    unregisterColumn: function (id) {
      for (var i = 0; i < columns.length; i++) {
        if (columns[i].id === id) {
          columns.splice(i, 1);
          H.reg("column", -1);
          return;
        }
      }
    },
  });

  var ItemPaneManager = track("Zotero.ItemPaneManager", {
    registerSection: function () {
      H.reg("section", 1);
      return nextId("section");
    },
    unregisterSection: function () {
      H.reg("section", -1);
    },
    registerInfoRow: function () {
      H.reg("section", 1);
      return nextId("inforow");
    },
  });

  var MenuManager = track("Zotero.MenuManager", {
    registerMenu: function (options) {
      H.reg("menu", 1);
      return options && options.menuID ? options.menuID : nextId("menu");
    },
    unregisterMenu: function () {
      H.reg("menu", -1);
    },
  });

  var Notifier = track("Zotero.Notifier", {
    registerObserver: function (ref, types) {
      var id = nextId("observer");
      observers.push({ id: id, ref: ref, types: types && types.slice ? types.slice() : types });
      H.reg("notifier", 1);
      return id;
    },
    unregisterObserver: function (id) {
      for (var i = 0; i < observers.length; i++) {
        if (observers[i].id === id) {
          observers.splice(i, 1);
          H.reg("notifier", -1);
          return;
        }
      }
    },
    trigger: function (event, type, ids, extraData) {
      notify(event, type, ids, extraData);
    },
  });

  var Reader = track("Zotero.Reader", {
    _readers: readers,
    registerEventListener: function () {
      H.reg("reader", 1);
      return nextId("reader");
    },
    unregisterEventListener: function () {
      H.reg("reader", -1);
    },
    getByTabID: function (tabID) {
      for (var i = 0; i < readers.length; i++) {
        if (readers[i].tabID === tabID) return readers[i];
      }
      return null;
    },
  });

  var Plugins = track("Zotero.Plugins", {
    addObserver: function (observer, types) {
      pluginObservers.push({ observer: observer, types: types });
      return observer;
    },
    removeObserver: function (observer) {
      for (var i = 0; i < pluginObservers.length; i++) {
        if (pluginObservers[i].observer === observer) {
          pluginObservers.splice(i, 1);
          return;
        }
      }
    },
    getIDList: function () {
      return [info.id];
    },
  });

  var Utilities = track("Zotero.Utilities", {
    randomString: function (length) {
      var chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789";
      var out = "";
      var n = Number(length) || 8;
      for (var i = 0; i < n; i++) out += chars.charAt(Math.floor(Math.random() * chars.length));
      return out;
    },
    cleanDOI: function (doi) {
      return String(doi || "").trim();
    },
    Internal: track("Zotero.Utilities.Internal", {
      itemToExportFormat: function () {
        return {};
      },
      openPreferences: function () {
        return Promise.resolve();
      },
    }),
  });

  var DB = track("Zotero.DB", {
    executeTransaction: function (fn) {
      return fn();
    },
  });

  var Libraries = track("Zotero.Libraries", {
    userLibraryID: 1,
    get: function (id) {
      return { libraryID: Number(id), id: Number(id), name: "My Library", type: "user", editable: true };
    },
    getAll: function () {
      return [Libraries.get(1)];
    },
  });

  var ZoteroPromise = {
    delay: function (ms, value) {
      return new Promise(function (resolve) {
        setTimeout(function () {
          resolve(value);
        }, ms);
      });
    },
    defer: function () {
      var deferred = {};
      deferred.promise = new Promise(function (resolve, reject) {
        deferred.resolve = resolve;
        deferred.reject = reject;
      });
      return deferred;
    },
    resolve: function (value) {
      return Promise.resolve(value);
    },
    reject: function (value) {
      return Promise.reject(value);
    },
    all: function (values) {
      return Promise.all(values);
    },
  };

  var uiReady = Promise.resolve();
  var Zotero = track("Zotero", {
    debug: function (msg) {
      H.log("debug", String(msg));
    },
    log: function (msg, level) {
      H.log(level ? String(level) : "info", String(msg));
    },
    logError: function (msg) {
      H.log("error", msg && msg.stack ? String(msg.stack) : String(msg));
    },
    initializationPromise: Promise.resolve(),
    unlockPromise: Promise.resolve(),
    get uiReadyPromise() {
      H.uiReady();
      return uiReady;
    },
    version: "11.0",
    platformMajorVersion: 140,
    isMac: true,
    hiDPI: false,
    getMainWindow: function () {
      return win;
    },
    getMainWindows: function () {
      return [win];
    },
    getActiveZoteroPane: function () {
      return win.ZoteroPane;
    },
    getZoteroPanes: function () {
      return [win.ZoteroPane];
    },
    Prefs: Prefs,
    Items: Items,
    Item: Item,
    PreferencePanes: PreferencePanes,
    ItemTreeManager: ItemTreeManager,
    ItemPaneManager: ItemPaneManager,
    MenuManager: MenuManager,
    Notifier: Notifier,
    Reader: Reader,
    Plugins: Plugins,
    Utilities: Utilities,
    DB: DB,
    Libraries: Libraries,
    Promise: ZoteroPromise,
    ProgressWindow: ProgressWindow,
    Intl: track("Zotero.Intl", {
      strings: {},
      getString: function (key) {
        return String(key);
      },
    }),
  });

  win.Zotero = Zotero;

  var aomStartup = {
    registerChrome: function (manifest, entries) {
      (entries || []).forEach(function (e) {
        if (!e || e.length < 3) return;
        H.registerChrome(String(e[0]), String(e[1]), String(e[e.length - 1]));
      });
      return { destruct: noop };
    },
  };

  var interfaces = new Proxy(
    {},
    {
      get: function (target, key) {
        if (typeof key === "symbol") return undefined;
        if (!(key in target)) target[key] = {};
        return target[key];
      },
    }
  );

  var classes = new Proxy(
    {},
    {
      get: function (target, key) {
        if (typeof key === "symbol") return undefined;
        var name = String(key);
        if (!(name in target)) {
          target[name] = {
            getService: function () {
              if (name === "@mozilla.org/addons/addon-manager-startup;1") return aomStartup;
              if (name === "@zotero.org/Zotero;1") return { wrappedJSObject: Zotero };
              if (name === "@mozilla.org/intl/stringbundle;1") return { flushBundles: noop };
              return {};
            },
            createInstance: function () {
              return {};
            },
          };
        }
        return target[name];
      },
    }
  );

  var ChromeUtils = {
    import: function (url) {
      var name = String(url);
      if (name.indexOf("Console.jsm") >= 0) return { ConsoleAPI: ConsoleAPI };
      if (name.indexOf("Services.jsm") >= 0) return { Services: Services };
      return {};
    },
    importESModule: function () {
      return {};
    },
  };

  var Components = {
    classes: classes,
    interfaces: interfaces,
    results: {},
    utils: {},
    Constructor: function () {
      return function () {};
    },
    ID: function () {
      return {};
    },
  };

  var Services = track("Services", {
    scriptloader: track("Services.scriptloader", {
      loadSubScript: function (url, scope) {
        if (!scope) {
          var err = H.runScript(String(url));
          if (err) {
            var m = /^([A-Za-z]+Error): ([\s\S]*)$/.exec(err);
            if (m && m[1] === "SyntaxError") throw new SyntaxError(m[2]);
            throw new Error(err);
          }
          return undefined;
        }
        var src = H.readFile(String(url));
        return (function () {
          with (scope) {
            return eval(src);
          }
        }).call(globalThis);
      },
    }),
    prefs: track("Services.prefs", {
      getBoolPref: function (key, fallback) {
        var v = H.prefGet(String(key));
        return v === undefined ? fallback : Boolean(v);
      },
      getStringPref: function (key, fallback) {
        var v = H.prefGet(String(key));
        return v === undefined ? fallback : String(v);
      },
      getIntPref: function (key, fallback) {
        var v = H.prefGet(String(key));
        return v === undefined ? fallback : Number(v);
      },
      setBoolPref: function (key, value) {
        H.prefSet(String(key), Boolean(value));
      },
      setStringPref: function (key, value) {
        H.prefSet(String(key), String(value));
      },
      setIntPref: function (key, value) {
        H.prefSet(String(key), Number(value));
      },
      clearUserPref: function (key) {
        H.prefClear(String(key));
      },
      getDefaultBranch: function () {
        return {
          setBoolPref: noop,
          setStringPref: noop,
          setIntPref: noop,
        };
      },
    }),
    io: track("Services.io", {
      newURI: function (spec) {
        return { spec: String(spec) };
      },
      getProtocolHandler: function () {
        return { wrappedJSObject: { _extensions: {} } };
      },
    }),
    wm: track("Services.wm", {
      getMostRecentWindow: function () {
        return win;
      },
      addListener: noop,
      removeListener: noop,
      getEnumerator: function () {
        return {
          hasMoreElements: function () {
            return false;
          },
          getNext: function () {
            return null;
          },
        };
      },
    }),
    obs: track("Services.obs", {
      addObserver: noop,
      removeObserver: noop,
      notifyObservers: noop,
    }),
    strings: track("Services.strings", {
      createBundle: function () {
        return {
          GetStringFromName: function (name) {
            return String(name);
          },
          GetStringFromID: function (id) {
            return String(id);
          },
          formatStringFromName: function (name) {
            return String(name);
          },
        };
      },
    }),
    prompt: track("Services.prompt", {
      alert: noop,
      confirm: function () {
        return true;
      },
      prompt: function () {
        return null;
      },
    }),
    vc: track("Services.vc", {
      compare: function (a, b) {
        var pa = String(a === undefined || a === null ? "" : a).trim().split(".");
        var pb = String(b === undefined || b === null ? "" : b).trim().split(".");
        var n = Math.max(pa.length, pb.length);
        for (var i = 0; i < n; i++) {
          var sa = i < pa.length && pa[i] !== "" ? pa[i] : "0";
          var sb = i < pb.length && pb[i] !== "" ? pb[i] : "0";
          if (sa === sb) continue;
          if (sa === "*") return 1;
          if (sb === "*") return -1;
          var na = Number(sa);
          var nb = Number(sb);
          if (!isNaN(na) && !isNaN(nb) && /^\d+$/.test(sa) && /^\d+$/.test(sb)) {
            if (na < nb) return -1;
            if (na > nb) return 1;
            continue;
          }
          if (sa < sb) return -1;
          return 1;
        }
        return 0;
      },
    }),
    logins: track("Services.logins", {
      searchLoginsAsync: function () {
        return Promise.resolve([]);
      },
      addLoginAsync: function () {
        return Promise.resolve();
      },
      removeLogin: noop,
      modifyLogin: noop,
      findLogins: function () {
        return [];
      },
    }),
  });

  var consoleShim = {
    log: function () {
      H.log("log", Array.prototype.map.call(arguments, String).join(" "));
    },
    debug: function () {
      H.log("debug", Array.prototype.map.call(arguments, String).join(" "));
    },
    info: noop,
    warn: noop,
    error: noop,
    trace: noop,
    group: noop,
    groupCollapsed: noop,
    groupEnd: noop,
    time: noop,
    timeEnd: noop,
  };

  globalThis.Zotero = Zotero;
  globalThis.Services = Services;
  globalThis.Components = Components;
  globalThis.Cc = classes;
  globalThis.Ci = interfaces;
  globalThis.Cu = {
    unload: noop,
    import: ChromeUtils.import,
    isModuleLoaded: function () {
      return false;
    },
  };
  globalThis.ChromeUtils = ChromeUtils;
  globalThis.console = consoleShim;
  globalThis.window = win;
  globalThis.document = doc;
  globalThis.Localization = Localization;
  globalThis.dump = noop;
  globalThis.APP_STARTUP = 1;
  globalThis.APP_SHUTDOWN = 2;
  globalThis.ADDON_ENABLE = 3;
  globalThis.ADDON_DISABLE = 4;
  globalThis.ADDON_INSTALL = 5;
  globalThis.ADDON_UNINSTALL = 6;
  globalThis.ADDON_UPGRADE = 7;
  globalThis.ADDON_DOWNGRADE = 8;
  globalThis.ProgressWindow = ProgressWindow;

  globalThis.setTimeout = function (fn, delay) {
    var extra = Array.prototype.slice.call(arguments, 2);
    return H.setTimeout(fn, Number(delay) || 0, extra);
  };
  globalThis.clearTimeout = function (id) {
    H.clearTimeout(Number(id));
  };

  globalThis.__xpi = {
    columnDataKey: function (i) {
      var column = columns[i];
      return column ? column.dataKey : "";
    },
    columnValue: function (i, id) {
      var column = columns[i];
      if (!column || typeof column.dataProvider !== "function") return "";
      var item = getItem(id);
      if (!item) return "";
      var v = column.dataProvider(item, column.dataKey);
      if (v === undefined || v === null) return "";
      return String(v);
    },
  };

  globalThis.__xpiInternals = {
    H: H,
    info: info,
    noop: noop,
    nextId: nextId,
    track: track,
    makeElement: makeElement,
    makeDocument: makeDocument,
    makeWindow: makeWindow,
    walk: walk,
    matches: matches,
    queryIn: queryIn,
    doc: doc,
    win: win,
    columns: columns,
    observers: observers,
    prefObservers: prefObservers,
    pluginObservers: pluginObservers,
    readers: readers,
    notify: notify,
    getItem: getItem,
    itemFromData: itemFromData,
    ItemPrototype: ItemPrototype,
    Item: Item,
    Prefs: Prefs,
    Items: Items,
    PreferencePanes: PreferencePanes,
    ItemTreeManager: ItemTreeManager,
    ItemPaneManager: ItemPaneManager,
    MenuManager: MenuManager,
    Notifier: Notifier,
    Reader: Reader,
    Plugins: Plugins,
    Utilities: Utilities,
    DB: DB,
    Libraries: Libraries,
    ZoteroPromise: ZoteroPromise,
    ProgressWindow: ProgressWindow,
    Localization: Localization,
    prefKey: prefKey,
    Zotero: Zotero,
    Services: Services,
    Components: Components,
    ChromeUtils: ChromeUtils,
    classes: classes,
    interfaces: interfaces,
  };
})();