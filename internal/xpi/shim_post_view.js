(function () {
  var X = __xpiInternals;
  var H = X.H;
  var noop = X.noop;
  var info = X.info;

  function abs(ref) {
    var s = String(ref === undefined || ref === null ? "" : ref).trim();
    if (!s) return s;
    if (/^[A-Za-z][\w+.-]*:\/\//.test(s) || s.indexOf("resource://") === 0) return s;
    var root = info.rootURI || "";
    if (s.charAt(0) === "/") return root + s.slice(1);
    return root + s;
  }

  function parseJSON(text, fallback) {
    try {
      return JSON.parse(text);
    } catch (e) {
      return fallback;
    }
  }

  function l10nOf(id, args) {
    if (!id) return null;
    var raw;
    try {
      raw = H.l10n(String(id), args ? JSON.stringify(args) : "");
    } catch (e) {
      return null;
    }
    return parseJSON(raw, null);
  }

  function labelOf(id, fallback) {
    var msg = l10nOf(id);
    if (msg && msg.value) return msg.value;
    if (id !== undefined && id !== null && id !== "") return String(id);
    return fallback === undefined ? "" : fallback;
  }

  function applyL10nElement(el, id, args) {
    var msg = l10nOf(id, args);
    if (!msg) return;
    var attrs = msg.attributes || {};
    var wroteAttr = false;
    for (var k in attrs) {
      el.setAttribute(k, String(attrs[k]));
      wroteAttr = true;
    }
    if (msg.value === undefined || msg.value === null || msg.value === "") return;
    var tag = el.localName;
    if (tag === "input" || tag === "textbox" || tag === "menulist" || tag === "select") {
      if (!wroteAttr && el.getAttribute("placeholder") === null) el.setAttribute("placeholder", msg.value);
      return;
    }
    el.textContent = msg.value;
  }

  function applyL10n(root) {
    if (!root || root.nodeType !== 1) return;
    var list = [root];
    var found = root.querySelectorAll("[data-l10n-id]");
    for (var i = 0; i < found.length; i++) list.push(found[i]);
    for (var j = 0; j < list.length; j++) {
      var el = list[j];
      var id = el.getAttribute("data-l10n-id");
      if (!id) continue;
      var args = null;
      var rawArgs = el.getAttribute("data-l10n-args");
      if (rawArgs) args = parseJSON(rawArgs, null);
      applyL10nElement(el, id, args);
    }
  }

  function l10nObject(root) {
    return {
      ready: Promise.resolve(),
      setAttributes: function (el, id, args) {
        if (!el) return;
        el.setAttribute("data-l10n-id", String(id));
        if (args) el.setAttribute("data-l10n-args", JSON.stringify(args));
        applyL10nElement(el, id, args);
      },
      setArgs: function (el, args) {
        if (!el) return;
        el.setAttribute("data-l10n-args", JSON.stringify(args || {}));
        var id = el.getAttribute("data-l10n-id");
        if (id) applyL10nElement(el, id, args);
      },
      translateFragment: function (node) {
        applyL10n(node);
      },
      translateElements: noop,
      formatValue: function (id, args) {
        var msg = l10nOf(id, args);
        return Promise.resolve(msg && msg.value !== undefined ? msg.value : String(id));
      },
      formatValues: function (ids) {
        return Promise.resolve(
          (ids || []).map(function (id) {
            var msg = l10nOf(id);
            return msg && msg.value !== undefined ? msg.value : String(id);
          })
        );
      },
      formatMessages: function (messages) {
        return Promise.resolve(
          (messages || []).map(function (m) {
            var msg = l10nOf(m && m.id, m && m.args);
            return {
              id: m && m.id,
              value: msg && msg.value !== undefined ? msg.value : String(m && m.id),
              attributes: msg && msg.attrs ? msg.attrs : null,
            };
          })
        );
      },
      formatMessagesSync: function (messages) {
        return (messages || []).map(function (m) {
          var msg = l10nOf(m && m.id, m && m.args);
          return {
            id: m && m.id,
            value: msg && msg.value !== undefined ? msg.value : String(m && m.id),
            attributes: msg && msg.attrs ? msg.attrs : null,
          };
        });
      },
      formatValueSync: function (id) {
        var msg = l10nOf(id);
        return msg && msg.value !== undefined ? msg.value : String(id);
      },
    };
  }

  function prefKind(el) {
    var tag = el.localName;
    var type = String(el.getAttribute("type") || "").toLowerCase();
    if (tag === "checkbox") return "checkbox";
    if (tag === "radiogroup") return "radiogroup";
    if (tag === "radio") return "radio";
    if (tag === "menulist" || tag === "select") return "menulist";
    if (tag === "input") {
      if (type === "checkbox") return "checkbox";
      if (type === "radio") return "radio";
      if (type === "number" || type === "range") return "number";
    }
    if (tag === "textbox" && type === "number") return "number";
    return "text";
  }

  function prefsIn(root) {
    var out = [];
    if (!root || root.nodeType !== 1) return out;
    if (root.hasAttribute("preference")) out.push(root);
    var found = root.querySelectorAll("[preference]");
    for (var i = 0; i < found.length; i++) out.push(found[i]);
    return out;
  }

  function syncChoices(el, text) {
    var kids = el.children || [];
    for (var i = 0; i < kids.length; i++) {
      var kid = kids[i];
      if (kid.localName === "option" || kid.localName === "menuitem") {
        var v = kid.getAttribute("value");
        kid.selected = String(v === null ? "" : v) === text;
      } else if (kid.localName === "menupopup" || kid.localName === "optgroup") {
        syncChoices(kid, text);
      }
    }
  }

  function applyPref(el) {
    var key = el.getAttribute("preference");
    if (!key) return;
    var val = H.prefGet(key);
    var kind = prefKind(el);
    if (kind === "checkbox") {
      el.checked = val === true || val === "true" || val === 1;
      return;
    }
    var text = val === undefined || val === null ? "" : String(val);
    if (kind === "radiogroup") {
      var radios = el.querySelectorAll("radio");
      for (var i = 0; i < radios.length; i++) {
        radios[i].checked = String(radios[i].getAttribute("value")) === text;
      }
      el.setAttribute("value", text);
      return;
    }
    if (kind === "radio") {
      el.checked = String(el.getAttribute("value")) === text;
      return;
    }
    if (kind === "menulist") {
      el.setAttribute("value", text);
      syncChoices(el, text);
      return;
    }
    el.setAttribute("value", text);
  }

  function writePref(el) {
    var key = el.getAttribute("preference");
    var kind = prefKind(el);
    if (kind === "checkbox") {
      if (key) H.prefSet(key, !!el.checked);
      return;
    }
    if (kind === "radiogroup") {
      var radios = el.querySelectorAll("radio");
      for (var i = 0; i < radios.length; i++) {
        if (!radios[i].checked) continue;
        var v = radios[i].getAttribute("value");
        var val = v === null ? "" : String(v);
        el.setAttribute("value", val);
        if (key) H.prefSet(key, val);
        return;
      }
      return;
    }
    if (kind === "number") {
      var n = Number(el.value);
      if (key) H.prefSet(key, isNaN(n) ? 0 : n);
      return;
    }
    if (key) H.prefSet(key, el.value === undefined || el.value === null ? "" : String(el.value));
  }

  function bindPrefs(view) {
    var list = prefsIn(view.root);
    for (var i = 0; i < list.length; i++) {
      var el = list[i];
      applyPref(el);
      (function (node) {
        var kind = prefKind(node);
        var handler = function () {
          writePref(node);
        };
        var types =
          kind === "checkbox" || kind === "radio" || kind === "radiogroup"
            ? ["command", "change", "click"]
            : ["input", "change", "command"];
        for (var j = 0; j < types.length; j++) node.addEventListener(types[j], handler);
      })(el);
    }
  }

  function readSource(ref) {
    var raw = H.readSource(abs(ref));
    var parsed = parseJSON(raw, { error: String(raw) });
    if (!parsed || parsed.error) return { error: (parsed && parsed.error) || "xpi: 读取失败" };
    return { text: parsed.text || "" };
  }

  function runScript(ref, doc, win) {
    var src = readSource(ref);
    if (src.error) {
      H.log("error", "script " + ref + ": " + src.error);
      return;
    }
    if (!src.text) return;
    var savedDoc = globalThis.document;
    var savedWin = globalThis.window;
    globalThis.document = doc;
    globalThis.window = win;
    try {
      (0, eval)(src.text);
    } catch (e) {
      H.log("error", "script " + ref + ": " + (e && e.stack ? e.stack : e));
    } finally {
      globalThis.document = savedDoc;
      globalThis.window = savedWin;
    }
  }

  function fireLoad(doc, root) {
    var D = doc._dom;
    var targets = [];
    if (root.nodeType === 1 && root.getAttribute("onload") !== null) targets.push(root);
    var found = root.nodeType === 1 ? root.querySelectorAll("[onload]") : [];
    for (var i = 0; i < found.length; i++) if (found[i] !== root) targets.push(found[i]);
    for (var j = 0; j < targets.length; j++) {
      D.dispatch(targets[j], D.newEvent("load"));
    }
    D.dispatch(root, D.newEvent("load"));
  }

  function pluginName() {
    try {
      var n = H.pluginName();
      if (n) return String(n);
    } catch (e) {}
    return info.id;
  }

  var panes = [];
  var sections = [];
  var views = {};

  X.panes = panes;
  X.sections = sections;
  X.views = views;

  function notifyChange(id) {
    try {
      H.viewChanged(id);
    } catch (e) {
      H.log("error", "viewChanged: " + e);
    }
  }

  function findPane(pluginID, paneID) {
    for (var i = 0; i < panes.length; i++) {
      if (panes[i].id !== paneID) continue;
      if (pluginID && panes[i].pluginID !== pluginID) continue;
      return panes[i];
    }
    return null;
  }

  function findSection(pluginID, paneID) {
    for (var i = 0; i < sections.length; i++) {
      if (sections[i].id !== paneID) continue;
      if (pluginID && sections[i].pluginID !== pluginID) continue;
      return sections[i];
    }
    return null;
  }

  X.PreferencePanes.register = function (options) {
    var opts = options || {};
    var id = opts.id || opts.pluginID || X.nextId("pane");
    var pane = {
      id: String(id),
      pluginID: String(opts.pluginID || info.id),
      src: opts.src ? abs(opts.src) : "",
      label: opts.label ? String(opts.label) : "",
      image: opts.image ? String(opts.image) : "",
      scripts: opts.scripts ? opts.scripts.slice() : [],
      stylesheets: opts.stylesheets ? opts.stylesheets.slice() : [],
      helpURL: opts.helpURL ? String(opts.helpURL) : "",
      defaultXUL: opts.defaultXUL === undefined ? true : !!opts.defaultXUL,
      parent: opts.parent ? String(opts.parent) : "",
    };
    for (var i = 0; i < panes.length; i++) {
      if (panes[i].id === pane.id) {
        panes[i] = pane;
        return Promise.resolve(pane.id);
      }
    }
    panes.push(pane);
    H.reg("pane", 1, pane.label || pane.id || "");
    return Promise.resolve(pane.id);
  };

  X.PreferencePanes.unregister = function (id) {
    var key = id === undefined || id === null ? "" : String(id);
    for (var i = 0; i < panes.length; i++) {
      if (panes[i].id === key || (key !== "" && panes[i].pluginID === key)) {
        var lbl = panes[i].label || panes[i].id || "";
        panes.splice(i, 1);
        H.reg("pane", -1, lbl);
        return;
      }
    }
    if (key === "") H.reg("pane", -1);
  };

  X.ItemPaneManager.registerSection = function (options) {
    var opts = options || {};
    var id = String(opts.paneID || X.nextId("section"));
    var section = {
      id: id,
      paneID: String(opts.paneID || id),
      pluginID: String(opts.pluginID || info.id),
      header: opts.header || {},
      sidenav: opts.sidenav || {},
      bodyXHTML: opts.bodyXHTML ? String(opts.bodyXHTML) : "",
      onInit: opts.onInit,
      onDestroy: opts.onDestroy,
      onItemChange: opts.onItemChange,
      onRender: opts.onRender,
      onAsyncRender: opts.onAsyncRender,
      onToggle: opts.onToggle,
      sectionButtons: opts.sectionButtons || [],
    };
    for (var i = 0; i < sections.length; i++) {
      if (sections[i].id === id) {
        sections[i] = section;
        return id;
      }
    }
    var secLabel = (section.header && section.header.label) || (section.sidenav && section.sidenav.label) || opts.label || "";
    section.regLabel = secLabel ? String(secLabel) : "";
    sections.push(section);
    H.reg("section", 1, section.regLabel);
    return id;
  };

  X.ItemPaneManager.unregisterSection = function (id) {
    var key = id && typeof id === "object" && id.paneID ? String(id.paneID) : String(id === undefined ? "" : id);
    for (var i = 0; i < sections.length; i++) {
      if (sections[i].id === key) {
        var lbl = sections[i].regLabel || "";
        sections.splice(i, 1);
        H.reg("section", -1, lbl);
        return;
      }
    }
    if (key === "") H.reg("section", -1);
  };

  function panesJSON(pluginID) {
    var out = [];
    for (var i = 0; i < panes.length; i++) {
      var pane = panes[i];
      if (pluginID && pane.pluginID !== pluginID) continue;
      out.push({
        ID: pane.id,
        Label: labelOf(pane.label, pane.id),
        PluginID: pane.pluginID,
        PluginName: pluginName(),
        Icon: pane.image,
        Src: pane.src,
      });
    }
    return JSON.stringify(out);
  }

  function sectionsJSON(pluginID) {
    var out = [];
    for (var i = 0; i < sections.length; i++) {
      var sec = sections[i];
      if (pluginID && sec.pluginID !== pluginID) continue;
      out.push({
        PluginID: sec.pluginID,
        PaneID: sec.paneID,
        Label: labelOf(sec.header && sec.header.l10nID, sec.paneID),
        Icon: (sec.header && sec.header.icon) || "",
        Summary: labelOf(sec.sidenav && sec.sidenav.l10nID, ""),
      });
    }
    return JSON.stringify(out);
  }

  function isMetaTag(tag) {
    return tag === "linkset" || tag === "link" || tag === "style" || tag === "script";
  }

  function singleRoot(doc, built) {
    var roots = [];
    var meta = [];
    for (var i = 0; i < built.length; i++) {
      if (built[i].nodeType !== 1) continue;
      if (isMetaTag(built[i].localName)) meta.push(built[i]);
      else roots.push(built[i]);
    }
    if (roots.length === 0 && meta.length === 1) return meta[0];
    if (roots.length === 0) roots = meta;
    if (roots.length === 1) return roots[0];
    var box = doc.createElement("vbox");
    for (var j = 0; j < roots.length; j++) box.appendChild(roots[j]);
    return box;
  }

  function openPane(pluginID, paneID) {
    var pane = findPane(pluginID, paneID);
    if (!pane) throw new Error("xpi: 找不到设置页 " + paneID);
    var doc = X.makeDocument();
    var win = X.makeWindow(doc);
    var parsed = parseJSON(H.parseXHTML(pane.src), null);
    if (!parsed) throw new Error("xpi: 解析设置页失败：" + pane.src);
    if (parsed.error) throw new Error(parsed.error);
    var hint = pane.defaultXUL ? "xul" : "html";
    var built = doc._buildFromJSON(parsed.nodes || [], hint);
    var root = singleRoot(doc, built);
    root.setAttribute("data-plugin-pane", pane.id);
    doc._setRoot(root);
    doc.l10n = l10nObject(root);
    win.l10n = doc.l10n;
    var view = {
      id: X.nextId("view"),
      kind: "pane",
      pluginID: pane.pluginID,
      paneID: pane.id,
      pane: pane,
      doc: doc,
      win: win,
      root: root,
    };
    doc._onchange = function () {
      notifyChange(view.id);
    };
    views[view.id] = view;
    applyL10n(root);
    bindPrefs(view);
    for (var i = 0; i < pane.scripts.length; i++) runScript(pane.scripts[i], doc, win);
    fireLoad(doc, root);
    return JSON.stringify({ id: view.id, tag: root.localName });
  }

  function sectionInfo(view, item) {
    var doc = view.doc;
    return {
      body: view.body,
      item: item,
      tabType: "library",
      editable: true,
      paneID: view.paneID,
      doc: doc,
      setL10nArgs: function (args) {
        if (!args) return;
        view.body.setAttribute("data-l10n-args", JSON.stringify(args));
      },
      setEnabled: function (on) {
        view.body.setAttribute("hidden", on ? "false" : "true");
      },
      setSectionSummary: function (text) {
        view.summary = text === undefined || text === null ? "" : String(text);
      },
      setSectionButtonStatus: function (type, status) {
        if (!view.buttons) view.buttons = {};
        view.buttons[String(type)] = status;
      },
    };
  }

  function callSection(fn, info, name) {
    if (typeof fn !== "function") return;
    try {
      fn(info);
    } catch (e) {
      H.log("error", "section " + name + ": " + (e && e.stack ? e.stack : e));
    }
  }

  function renderSection(view) {
    var sec = view.section;
    var item = null;
    try {
      item = X.getItem(view.itemID);
    } catch (e) {
      item = null;
    }
    var info = sectionInfo(view, item);
    callSection(sec.onItemChange, info, "onItemChange");
    callSection(sec.onRender, info, "onRender");
    if (typeof sec.onAsyncRender === "function") {
      H.setTimeout(function () {
        callSection(sec.onAsyncRender, info, "onAsyncRender");
      }, 0);
    }
  }

  function openSection(pluginID, paneID, itemID) {
    var section = findSection(pluginID, paneID);
    if (!section) throw new Error("xpi: 找不到条目面板 " + paneID);
    var doc = X.makeDocument();
    var win = X.makeWindow(doc);
    var body = doc.createElement("div");
    body.setAttribute("id", "xpi-section-body");
    doc._setRoot(body);
    doc.l10n = l10nObject(body);
    win.l10n = doc.l10n;
    var view = {
      id: X.nextId("view"),
      kind: "section",
      pluginID: section.pluginID,
      paneID: section.id,
      section: section,
      doc: doc,
      win: win,
      root: body,
      body: body,
      itemID: Number(itemID) || 0,
    };
    doc._onchange = function () {
      notifyChange(view.id);
    };
    views[view.id] = view;
    if (section.bodyXHTML) body.innerHTML = section.bodyXHTML;
    var info = sectionInfo(view, null);
    try {
      info.item = X.getItem(view.itemID);
    } catch (e) {
      info.item = null;
    }
    callSection(section.onInit, info, "onInit");
    renderSection(view);
    return JSON.stringify({ id: view.id, tag: body.localName });
  }

  function viewOf(id) {
    var view = views[String(id)];
    if (!view) throw new Error("xpi: 视图不存在 " + id);
    return view;
  }

  function isTrue(v) {
    return v !== undefined && v !== null && v !== "" && v !== "false" && v !== "0";
  }

  function snapshotNode(node) {
    var tag = node.localName;
    if (tag === "script" || tag === "style" || tag === "link" || tag === "linkset") return null;
    if (!node._viewID) {
      var doc = node.ownerDocument;
      doc._vin = (doc._vin || 0) + 1;
      node._viewID = doc._vin;
    }
    var attrs = {};
    for (var k in node._attrs) attrs[k] = node._attrs[k];
    var text = "";
    var kids = [];
    for (var i = 0; i < node._children.length; i++) {
      var c = node._children[i];
      if (c.nodeType === 3) {
        text += c._data;
        continue;
      }
      if (c.nodeType !== 1) continue;
      var sub = snapshotNode(c);
      if (sub) kids.push(sub);
    }
    return {
      ID: node._viewID,
      Tag: tag,
      Attrs: attrs,
      Text: text.replace(/\s+/g, " ").trim(),
      Value: node._attrs.value === undefined ? "" : node._attrs.value,
      Checked: isTrue(node._attrs.checked),
      Disabled: isTrue(node._attrs.disabled),
      Hidden: isTrue(node._attrs.hidden),
      Children: kids,
    };
  }

  function findNode(view, nodeID) {
    var found = null;
    var want = Number(nodeID);
    view.doc._dom.walkAll(view.doc, function (n) {
      if (found || n.nodeType !== 1) return;
      if (n._viewID === want) found = n;
    });
    return found;
  }

  function dispatchAll(el, types) {
    var D = el.ownerDocument._dom;
    for (var i = 0; i < types.length; i++) el.dispatchEvent(D.newEvent(types[i]));
  }

  globalThis.__xpi.panes = function (pluginID) {
    return panesJSON(pluginID || "");
  };
  globalThis.__xpi.sections = function (pluginID) {
    return sectionsJSON(pluginID || "");
  };
  globalThis.__xpi.openPane = function (pluginID, paneID) {
    return openPane(pluginID || "", paneID || "");
  };
  globalThis.__xpi.openSection = function (pluginID, paneID, itemID) {
    return openSection(pluginID || "", paneID || "", itemID);
  };
  globalThis.__xpi.viewSnapshot = function (id) {
    var view = viewOf(id);
    return JSON.stringify(snapshotNode(view.root));
  };
  globalThis.__xpi.viewSetValue = function (id, nodeID, value, checked) {
    var view = viewOf(id);
    var el = findNode(view, nodeID);
    if (!el) throw new Error("xpi: 找不到节点 " + nodeID);
    var kind = prefKind(el);
    if (kind === "checkbox") {
      el.checked = !!checked;
    } else if (kind === "radiogroup") {
      var radios = el.querySelectorAll("radio");
      for (var i = 0; i < radios.length; i++) {
        radios[i].checked = String(radios[i].getAttribute("value")) === String(value);
      }
      el.setAttribute("value", String(value));
    } else if (kind === "radio") {
      el.checked = !!checked;
    } else if (kind === "menulist") {
      el.setAttribute("value", String(value));
      syncChoices(el, String(value));
    } else {
      el.setAttribute("value", String(value));
      if (el.getAttribute("type") === "checkbox") el.checked = !!checked;
    }
    writePref(el);
    dispatchAll(el, ["input", "change", "command"]);
    notifyChange(view.id);
    return "ok";
  };
  globalThis.__xpi.viewCommand = function (id, nodeID) {
    var view = viewOf(id);
    var el = findNode(view, nodeID);
    if (!el) throw new Error("xpi: 找不到节点 " + nodeID);
    dispatchAll(el, ["click", "command"]);
    notifyChange(view.id);
    return "ok";
  };
  globalThis.__xpi.viewSetItem = function (id, itemID) {
    var view = viewOf(id);
    if (view.kind !== "section") throw new Error("xpi: 不是条目面板");
    view.itemID = Number(itemID) || 0;
    renderSection(view);
    notifyChange(view.id);
    return "ok";
  };
  globalThis.__xpi.viewClose = function (id) {
    var view = views[String(id)];
    if (!view) return "ok";
    view.doc._onchange = null;
    if (view.kind === "section" && view.section && typeof view.section.onDestroy === "function") {
      try {
        view.section.onDestroy(sectionInfo(view, null));
      } catch (e) {
        H.log("error", "section onDestroy: " + (e && e.stack ? e.stack : e));
      }
    }
    delete views[String(id)];
    return "ok";
  };

  function makeEventObject(type, init) {
    var doc = globalThis.document;
    var D = doc && doc._dom;
    var ev;
    if (D) {
      ev = D.newEvent(String(type || ""), init || {});
    } else {
      ev = { type: String(type || ""), detail: null };
      ev.preventDefault = noop;
      ev.stopPropagation = noop;
      ev.stopImmediatePropagation = noop;
    }
    return ev;
  }

  globalThis.Event = function Event(type, init) {
    return makeEventObject(type, init);
  };
  globalThis.CustomEvent = function CustomEvent(type, init) {
    var ev = makeEventObject(type, init);
    ev.detail = init && init.detail !== undefined ? init.detail : null;
    return ev;
  };
  globalThis.MouseEvent = function MouseEvent(type, init) {
    var ev = makeEventObject(type, init);
    var opts = init || {};
    ev.button = opts.button === undefined ? 0 : opts.button;
    ev.buttons = opts.buttons === undefined ? 0 : opts.buttons;
    ev.clientX = opts.clientX || 0;
    ev.clientY = opts.clientY || 0;
    return ev;
  };
  globalThis.KeyboardEvent = function KeyboardEvent(type, init) {
    var ev = makeEventObject(type, init);
    var opts = init || {};
    ev.key = opts.key === undefined ? "" : opts.key;
    ev.code = opts.code === undefined ? "" : opts.code;
    ev.altKey = !!opts.altKey;
    ev.ctrlKey = !!opts.ctrlKey;
    ev.shiftKey = !!opts.shiftKey;
    ev.metaKey = !!opts.metaKey;
    return ev;
  };
  globalThis.UIEvent = globalThis.Event;

  globalThis.DOMParser = function DOMParser() {};
  globalThis.DOMParser.prototype.parseFromString = function (str, type) {
    var doc = X.makeDocument();
    X.makeWindow(doc);
    var hint = type === "text/html" ? "html" : "xul";
    var parsed = parseJSON(H.parseMarkup(String(str === undefined ? "" : str), hint), null);
    var built = doc._buildFromJSON((parsed && parsed.nodes) || [], hint);
    var root;
    var roots = [];
    for (var i = 0; i < built.length; i++) if (built[i].nodeType === 1) roots.push(built[i]);
    if (roots.length === 1) {
      root = roots[0];
    } else if (roots.length > 1) {
      root = doc.createElement("div");
      for (var j = 0; j < roots.length; j++) root.appendChild(roots[j]);
    } else {
      root = doc.createElement("parsererror");
      root.textContent = (parsed && parsed.error) || "empty";
    }
    doc._setRoot(root);
    doc.l10n = l10nObject(root);
    return doc;
  };

  globalThis.XMLSerializer = function XMLSerializer() {};
  globalThis.XMLSerializer.prototype.serializeToString = function (node) {
    if (!node) return "";
    var doc = node.nodeType === 9 ? node : node.ownerDocument;
    if (!doc || !doc._dom) return "";
    return doc._dom.serialize(node);
  };

  globalThis.getComputedStyle = function (el) {
    var doc = el && el.ownerDocument ? el.ownerDocument : globalThis.document;
    if (doc && doc._dom) return doc._dom.computedStyle();
    return {};
  };

  function noopObserver(callback) {
    this.callback = callback;
    this.records = [];
  }
  noopObserver.prototype.observe = function () {};
  noopObserver.prototype.unobserve = function () {};
  noopObserver.prototype.disconnect = function () {};
  noopObserver.prototype.takeRecords = function () {
    var out = this.records;
    this.records = [];
    return out;
  };
  globalThis.MutationObserver = noopObserver;
  globalThis.ResizeObserver = noopObserver;
  globalThis.IntersectionObserver = noopObserver;

  function parseXULToFragment(str) {
    var doc = globalThis.document;
    var frag = doc.createDocumentFragment();
    var parsed = parseJSON(H.parseMarkup(String(str === undefined ? "" : str), "xul"), null);
    var built = doc._buildFromJSON((parsed && parsed.nodes) || [], "xul");
    for (var i = 0; i < built.length; i++) frag.appendChild(built[i]);
    return frag;
  }

  function XULElement() {}
  XULElement.prototype.connectedCallback = noop;
  XULElement.prototype.disconnectedCallback = noop;
  XULElement.prototype.attributeChangedCallback = noop;
  function MozXULElement() {}
  MozXULElement.prototype = Object.create(XULElement.prototype);
  MozXULElement.prototype.constructor = MozXULElement;
  MozXULElement.insertFTLIfNeeded = noop;
  MozXULElement.parseXULToFragment = parseXULToFragment;
  MozXULElement.implementCustomInterface = noop;
  function XULElementBase() {}
  XULElementBase.prototype = Object.create(MozXULElement.prototype);
  XULElementBase.prototype.constructor = XULElementBase;
  Object.defineProperty(XULElementBase.prototype, "content", {
    configurable: true,
    get: function () {
      return null;
    },
  });
  XULElementBase.prototype.connectedCallback = function () {
    var content = this.content;
    if (content && typeof this.append === "function") this.append(content);
    this.initialized = true;
    if (typeof this.init === "function") this.init();
  };
  XULElementBase.prototype.disconnectedCallback = function () {
    if (typeof this.destroy === "function") this.destroy();
    this.initialized = false;
  };
  XULElementBase.prototype.init = noop;
  XULElementBase.prototype.destroy = noop;
  XULElementBase.prototype._handleWindowUnload = noop;
  Object.setPrototypeOf(MozXULElement, XULElement);
  Object.setPrototypeOf(XULElementBase, MozXULElement);
  globalThis.XULElement = XULElement;
  globalThis.MozXULElement = MozXULElement;
  globalThis.XULElementBase = XULElementBase;

  var registry = {};
  globalThis.customElements = {
    get: function (name) {
      return registry[String(name)];
    },
    define: function (name, ctor) {
      registry[String(name)] = ctor;
    },
    whenDefined: function (name) {
      return Promise.resolve(registry[String(name)] || function () {});
    },
    upgrade: noop,
  };

  globalThis.Node = {
    ELEMENT_NODE: 1,
    ATTRIBUTE_NODE: 2,
    TEXT_NODE: 3,
    CDATA_SECTION_NODE: 4,
    PROCESSING_INSTRUCTION_NODE: 7,
    COMMENT_NODE: 8,
    DOCUMENT_NODE: 9,
    DOCUMENT_TYPE_NODE: 10,
    DOCUMENT_FRAGMENT_NODE: 11,
    DOCUMENT_POSITION_DISCONNECTED: 1,
    DOCUMENT_POSITION_PRECEDING: 2,
    DOCUMENT_POSITION_FOLLOWING: 4,
    DOCUMENT_POSITION_CONTAINS: 8,
    DOCUMENT_POSITION_CONTAINED_BY: 16,
  };
})();
