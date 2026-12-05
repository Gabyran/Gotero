(function () {
  var X = __xpiInternals;
  var H = X.H;
  var Zotero = X.Zotero;
  var doc = X.doc;
  var win = X.win;

  var registrations = [];
  var sel = { itemIDs: [], collectionID: 0, libraryID: 0, readerItemID: 0 };

  var TARGETS = {
    item: { targets: ["main/library/item"], prefix: "", popups: ["zotero-itemmenu"] },
    collection: { targets: ["main/library/collection"], prefix: "", popups: ["zotero-collectionmenu"] },
    tools: { targets: ["main/menubar/tools"], prefix: "", popups: ["menu_ToolsPopup"] },
    file: { targets: ["main/menubar/file"], prefix: "", popups: ["menu_FilePopup"] },
    edit: { targets: ["main/menubar/edit"], prefix: "", popups: ["menu_EditPopup"] },
    view: { targets: ["main/menubar/view"], prefix: "", popups: ["menu_viewPopup"] },
    help: { targets: ["main/menubar/help"], prefix: "", popups: ["menu_HelpPopup"] },
    reader: { targets: ["reader"], prefix: "reader/", popups: [] },
  };

  var ALL_POPUPS = [
    "zotero-itemmenu",
    "zotero-collectionmenu",
    "menu_FilePopup",
    "menu_EditPopup",
    "menu_viewPopup",
    "menu_goPopup",
    "menu_ToolsPopup",
    "menu_HelpPopup",
  ];

  if (typeof globalThis.WeakRef === "undefined") {
    globalThis.WeakRef = function (target) {
      this.deref = function () {
        return target;
      };
    };
  }

  function noop() {}

  function str(v) {
    return v === undefined || v === null ? "" : String(v);
  }

  function errText(e) {
    if (e && e.stack) return String(e.stack);
    return str(e);
  }

  function l10n(id, args) {
    if (!id) return "";
    return str(H.l10nText(str(id), args || null));
  }

  function attr(el, name) {
    if (!el || typeof el.getAttribute !== "function") return "";
    var v = el.getAttribute(name);
    return v === undefined || v === null ? "" : String(v);
  }

  function attrFlag(el, name) {
    if (!el || typeof el.getAttribute !== "function") return null;
    var raw = el.getAttribute(name);
    if (raw === null || raw === undefined) return null;
    var v = String(raw);
    if (v === "true" || v === "1") return true;
    if (v === "false" || v === "0") return false;
    return true;
  }

  function flag(el, name) {
    if (el && el[name] === true) return true;
    return attrFlag(el, name) === true;
  }

  function elementById(id) {
    if (doc._ids && typeof doc._ids.has === "function" && doc._ids.has(String(id))) {
      return doc._ids.get(String(id));
    }
    return null;
  }

  function targetSpec(name) {
    var key = str(name);
    if (key && Object.prototype.hasOwnProperty.call(TARGETS, key)) return TARGETS[key];
    return null;
  }

  function targetMatches(reg, spec) {
    if (!spec || !reg) return false;
    var target = str(reg.target);
    if (spec.targets.indexOf(target) >= 0) return true;
    if (spec.prefix && target.indexOf(spec.prefix) === 0) return true;
    return false;
  }

  function libraryID() {
    return sel.libraryID || 1;
  }

  function selectionItems() {
    var out = [];
    for (var i = 0; i < sel.itemIDs.length; i++) {
      var item = X.getItem(sel.itemIDs[i]);
      if (item) out.push(item);
    }
    return out;
  }

  function makeCollection(id) {
    return {
      id: id,
      key: "",
      libraryID: libraryID(),
      name: "",
      isCollection: function () {
        return true;
      },
      getChildItems: function () {
        return [];
      },
      getChildCollections: function () {
        return [];
      },
      hasChildItems: function () {
        return false;
      },
    };
  }

  function makeRow() {
    var isCollection = Boolean(sel.collectionID);
    var ref = isCollection
      ? makeCollection(sel.collectionID)
      : {
          id: libraryID(),
          libraryID: libraryID(),
          name: "My Library",
          isLibrary: function () {
            return true;
          },
          getChildItems: function () {
            return [];
          },
        };
    return {
      ref: ref,
      id: isCollection ? sel.collectionID : libraryID(),
      name: ref.name,
      isCollection: function () {
        return isCollection;
      },
      isLibrary: function () {
        return !isCollection;
      },
      isSearch: function () {
        return false;
      },
      isDuplicates: function () {
        return false;
      },
      isPublications: function () {
        return false;
      },
      getChildItems: function () {
        return [];
      },
    };
  }

  function tabContext() {
    var row = makeRow();
    return {
      items: selectionItems(),
      row: row,
      rows: [row],
      tabType: sel.readerItemID ? "reader" : "library",
      tabID: sel.readerItemID ? "reader-" + sel.readerItemID : "library",
      tabSubType: null,
    };
  }

  function setIcon(el, icon) {
    var spec = str(icon);
    if (!spec) return;
    el.setAttribute("image", spec);
    if (el.style) el.style.listStyleImage = "url(" + spec + ")";
  }

  function makeEvent(type, el) {
    return {
      type: type,
      target: el,
      currentTarget: el,
      originalTarget: el,
      srcElement: el,
      button: 0,
      detail: 1,
      cancelBubble: false,
      preventDefault: noop,
      stopPropagation: noop,
    };
  }

  function makeContext(el, def, tab, icon) {
    var ctx = {
      menuElem: el,
      items: tab.items,
      collectionTreeRow: tab.row,
      collectionTreeRows: tab.rows,
      tabType: tab.tabType,
      tabID: tab.tabID,
      tabSubType: tab.tabSubType,
      _visible: true,
      _enabled: true,
      _icon: icon,
      _l10nArgs: def && def.l10nArgs ? def.l10nArgs : null,
      _failed: false,
    };
    ctx.setEnabled = function (value) {
      ctx._enabled = Boolean(value);
      el.disabled = !ctx._enabled;
      if (ctx._enabled) el.removeAttribute("disabled");
      else el.setAttribute("disabled", "true");
    };
    ctx.setVisible = function (value) {
      ctx._visible = Boolean(value);
      el.hidden = !ctx._visible;
      if (ctx._visible) el.removeAttribute("hidden");
      else el.setAttribute("hidden", "true");
    };
    ctx.setIcon = function (value) {
      ctx._icon = str(value);
      setIcon(el, ctx._icon);
    };
    ctx.setL10nArgs = function (value) {
      ctx._l10nArgs = value || null;
    };
    return ctx;
  }

  function nodeType(def) {
    if (!def || typeof def !== "object") return "item";
    var type = str(def.menuType || def.type);
    if (type === "separator" || type === "menuseparator") return "separator";
    if (type === "submenu" || type === "menu") return "submenu";
    if (def.menus && def.menus.length) return "submenu";
    return "item";
  }

  function runShowing(def, ctx) {
    var event = makeEvent("popupshowing", ctx.menuElem);
    try {
      def.onShowing.call(null, event, ctx);
    } catch (e) {
      ctx._failed = true;
      H.log("error", errText(e));
    }
  }

  function nodeLabel(el, def, ctx) {
    var label = attr(el, "label");
    if (!label) label = el && el.label ? str(el.label) : "";
    if (!label) label = str(el && el.textContent);
    if (!label && def && def.l10nID) label = l10n(def.l10nID, ctx._l10nArgs);
    if (!label && def && def.label) label = str(def.label);
    return label;
  }

  function nodeIcon(el, ctx) {
    var image = attr(el, "image");
    if (!image) image = ctx._icon;
    if (!image && el && el.style && el.style.listStyleImage) {
      var m = /url\(["']?([^"')]+)["']?\)/.exec(String(el.style.listStyleImage));
      if (m) image = m[1];
    }
    return str(image);
  }

  function buildNode(def, path, tab, found) {
    var type = nodeType(def);
    var tag = type === "separator" ? "menuseparator" : type === "submenu" ? "menu" : "menuitem";
    var el = doc.createXULElement(tag);
    var icon = def ? str(def.icon) : "";
    if (type !== "separator") {
      if (def && def.label) el.setAttribute("label", str(def.label));
      if (def && def.class) el.setAttribute("class", str(def.class));
      if (def && def.disabled) el.setAttribute("disabled", "true");
      if (def && def.hidden) el.setAttribute("hidden", "true");
      if (def && def.checked) el.setAttribute("checked", "true");
      if (icon) setIcon(el, icon);
    }
    var ctx = makeContext(el, def, tab, icon);
    var hidden = false;
    if (def && def.enableForTabTypes && def.enableForTabTypes.length) {
      if (def.enableForTabTypes.indexOf(tab.tabType) < 0) hidden = true;
    }
    if (type !== "separator" && def && typeof def.onShowing === "function") runShowing(def, ctx);
    var children = [];
    if (type === "submenu") {
      var popup = doc.createXULElement("menupopup");
      el.appendChild(popup);
      var defs = def && def.menus && def.menus.length ? def.menus : [];
      for (var i = 0; i < defs.length; i++) {
        var child = buildNode(defs[i], path + "/" + i, tab, found);
        if (!child) continue;
        children.push(child.node);
        popup.appendChild(child.elem);
      }
    }
    var node = {
      id: path,
      type: type,
      label: type === "separator" ? "" : nodeLabel(el, def, ctx),
      icon: type === "separator" ? "" : nodeIcon(el, ctx),
      disabled: type === "separator" ? false : flag(el, "disabled"),
      hidden: hidden || ctx._failed || (type !== "separator" && flag(el, "hidden")) || flag(el, "collapsed"),
      checked: type === "separator" ? false : flag(el, "checked"),
      children: children,
    };
    if (found) found[path] = { elem: el, def: def, ctx: ctx };
    return { elem: el, node: node };
  }

  function fire(el, type) {
    var event = makeEvent(type, el);
    var listeners = (el._listeners || []).slice();
    for (var i = 0; i < listeners.length; i++) {
      if (listeners[i].type !== type) continue;
      try {
        listeners[i].fn.call(el, event);
      } catch (e) {
        H.log("error", errText(e));
      }
    }
    var prop = el["on" + type];
    if (typeof prop === "function") {
      try {
        prop.call(el, event);
      } catch (e) {
        H.log("error", errText(e));
      }
      return;
    }
    var code = attr(el, "on" + type);
    if (code) evalHandler(el, code, event);
  }

  function evalHandler(el, code, event) {
    try {
      var fn = new Function("event", code);
      fn.call(el, event);
    } catch (e) {
      H.log("error", errText(e));
    }
  }

  function domLabel(el) {
    var label = attr(el, "label");
    if (!label) label = el.label ? str(el.label) : "";
    if (!label) label = str(el.textContent);
    if (!label) {
      var id = attr(el, "data-l10n-id");
      if (id) label = l10n(id, null);
    }
    return label;
  }

  function domIcon(el) {
    var image = attr(el, "image");
    if (!image && el.style && el.style.listStyleImage) {
      var m = /url\(["']?([^"')]+)["']?\)/.exec(String(el.style.listStyleImage));
      if (m) image = m[1];
    }
    return str(image);
  }

  function placeholder(el) {
    if (str(el.id)) return false;
    if (attr(el, "label") || (el.label && str(el.label))) return false;
    if (attr(el, "image") || attr(el, "data-l10n-id")) return false;
    if (attr(el, "oncommand") || typeof el.oncommand === "function") return false;
    if ((el._listeners || []).length) return false;
    if ((el._children || []).length) return false;
    return true;
  }

  function domType(el) {
    var tag = str(el && el.tagName).toLowerCase();
    if (tag === "menuitem") return "item";
    if (tag === "menu") return "submenu";
    if (tag === "menuseparator" || tag === "separator") return "separator";
    return "";
  }

  function readDomChildren(parent, base, found) {
    var out = [];
    var seen = {};
    var kids = parent._children || parent.children || [];
    for (var i = 0; i < kids.length; i++) {
      var el = kids[i];
      var type = domType(el);
      if (!type) continue;
      var id = str(el.id) || base + "/" + i;
      if (str(el.id)) {
        if (seen[id]) continue;
        seen[id] = true;
      }
      if (type === "separator") {
        out.push({ id: id, type: type, label: "", icon: "", disabled: false, hidden: false, checked: false, children: [] });
        if (found) found[id] = { elem: el, def: null, ctx: null };
        continue;
      }
      var node = {
        id: id,
        type: type,
        label: domLabel(el),
        icon: domIcon(el),
        disabled: flag(el, "disabled"),
        hidden: flag(el, "hidden") || flag(el, "collapsed") || placeholder(el),
        checked: flag(el, "checked"),
        children: [],
      };
      if (type === "submenu") {
        var popup = null;
        var inner = el._children || [];
        for (var k = 0; k < inner.length; k++) {
          if (str(inner[k].tagName).toLowerCase() === "menupopup") {
            popup = inner[k];
            break;
          }
        }
        if (popup) {
          fire(popup, "popupshowing");
          node.children = readDomChildren(popup, id, found);
        } else {
          node.children = readDomChildren(el, id, found);
        }
      }
      node.hidden = node.hidden || flag(el, "hidden") || flag(el, "collapsed");
      out.push(node);
      if (found) found[id] = { elem: el, def: null, ctx: null };
    }
    return out;
  }

  function domNodes(popupIDs, found) {
    var out = [];
    for (var i = 0; i < popupIDs.length; i++) {
      var popup = elementById(popupIDs[i]);
      if (!popup) continue;
      fire(popup, "popupshowing");
      out = out.concat(readDomChildren(popup, popupIDs[i], found));
    }
    return out;
  }

  function registeredNodes(spec, found) {
    var tab = tabContext();
    var out = [];
    for (var i = 0; i < registrations.length; i++) {
      var reg = registrations[i];
      if (spec && !targetMatches(reg, spec)) continue;
      if (!reg.menus) continue;
      if (!Array.isArray(reg.menus)) throw new Error("xpi: 菜单定义不是数组");
      for (var j = 0; j < reg.menus.length; j++) {
        var built = buildNode(reg.menus[j], reg.id + "/" + j, tab, found);
        if (built) out.push(built.node);
      }
    }
    return out;
  }

  function runCommand(def, ctx) {
    if (!def || typeof def.onCommand !== "function") return;
    var event = makeEvent("command", ctx.menuElem);
    var result;
    try {
      result = def.onCommand.call(null, event, ctx);
    } catch (e) {
      H.log("error", errText(e));
      return;
    }
    if (result && typeof result.then === "function" && typeof result.catch === "function") {
      result.catch(function (e) {
        H.log("error", errText(e));
      });
    }
  }

  function collectAll() {
    var found = {};
    registeredNodes(null, found);
    domNodes(ALL_POPUPS, found);
    return found;
  }

  function installPane() {
    var pane = win.ZoteroPane || {};
    pane.getSelectedItems = function (asIDs) {
      var items = selectionItems();
      if (asIDs) {
        return items.map(function (item) {
          return item.id;
        });
      }
      return items;
    };
    pane.getSelectedCollection = function () {
      return sel.collectionID ? makeCollection(sel.collectionID) : false;
    };
    pane.getSelectedCollections = function () {
      return sel.collectionID ? [makeCollection(sel.collectionID)] : [];
    };
    pane.getSelectedLibraryID = function () {
      return libraryID();
    };
    pane.getCollectionTreeRow = function () {
      return makeRow();
    };
    win.ZoteroPane = pane;
    if (typeof globalThis.ZoteroPane === "undefined") globalThis.ZoteroPane = pane;
  }

  function menuRegLabel(opts) {
    if (!opts) return "";
    if (opts.label) return String(opts.label);
    if (Array.isArray(opts.menus)) {
      for (var i = 0; i < opts.menus.length; i++) {
        if (opts.menus[i] && opts.menus[i].label) return String(opts.menus[i].label);
      }
    }
    return "";
  }

  Zotero.MenuManager.registerMenu = function (options) {
    var opts = options || {};
    var lbl = menuRegLabel(opts);
    H.reg("menu", 1, lbl);
    var id = opts.menuID ? String(opts.menuID) : X.nextId("menu");
    registrations.push({
      id: id,
      pluginID: str(opts.pluginID),
      target: str(opts.target),
      menus: opts.menus,
      options: opts,
      regLabel: lbl,
    });
    return id;
  };

  Zotero.MenuManager.unregisterMenu = function (id) {
    var key = str(id);
    for (var i = 0; i < registrations.length; i++) {
      if (registrations[i].id === key) {
        var lbl = registrations[i].regLabel || "";
        registrations.splice(i, 1);
        H.reg("menu", -1, lbl);
        return;
      }
    }
  };

  Zotero.MenuManager.getMenu = function (id) {
    var key = str(id);
    for (var i = 0; i < registrations.length; i++) {
      if (registrations[i].id === key) return registrations[i];
    }
    return null;
  };

  installPane();

  globalThis.__xpi.setSelection = function (json) {
    var raw = {};
    try {
      raw = JSON.parse(str(json) || "{}") || {};
    } catch (e) {
      raw = {};
    }
    var ids = [];
    var list = raw.ItemIDs && raw.ItemIDs.length ? raw.ItemIDs : [];
    for (var i = 0; i < list.length; i++) {
      var id = Number(list[i]);
      if (isFinite(id) && id > 0) ids.push(id);
    }
    sel = {
      itemIDs: ids,
      collectionID: Number(raw.CollectionID) || 0,
      libraryID: Number(raw.LibraryID) || 0,
      readerItemID: Number(raw.ReaderItemID) || 0,
    };
    return "";
  };

  globalThis.__xpi.menus = function (target) {
    var spec = targetSpec(target);
    if (!spec) return "[]";
    var nodes = registeredNodes(spec, null).concat(domNodes(spec.popups, null));
    return JSON.stringify(nodes);
  };

  globalThis.__xpi.invokeMenu = function (nodeID) {
    var key = str(nodeID);
    var found = collectAll();
    var hit = found[key];
    if (!hit) throw new Error("xpi: 菜单节点 " + key + " 不存在");
    if (hit.def) runCommand(hit.def, hit.ctx);
    else fire(hit.elem, "command");
    return "";
  };
})();
