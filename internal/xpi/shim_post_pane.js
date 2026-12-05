(function () {
  var X = __xpiInternals;
  var H = X.H;
  var noop = X.noop;
  var win = X.win;
  var doc = X.doc;
  var columns = X.columns;

  var infoRows = [];
  var readerListeners = [];

  function findColumn(key) {
    var k = String(key);
    for (var i = 0; i < columns.length; i++) {
      if (columns[i].id === k || columns[i].dataKey === k) return i;
    }
    return -1;
  }

  function labelOf(options) {
    var label = options ? options.label : undefined;
    if (label && typeof label === "object") {
      return { text: "", l10nID: label.l10nID ? String(label.l10nID) : "" };
    }
    return { text: label === undefined || label === null ? "" : String(label), l10nID: "" };
  }

  function registerColumn(options) {
    if (!options || typeof options !== "object") return undefined;
    var dataKey = options.dataKey === undefined || options.dataKey === null ? "" : String(options.dataKey);
    var entry = {
      id: X.nextId("column"),
      dataKey: dataKey,
      label: options.label,
      pluginID: options.pluginID === undefined || options.pluginID === null ? "" : String(options.pluginID),
      width: Number(options.width) || 0,
      fixedWidth: Boolean(options.fixedWidth),
      noSort: Boolean(options.noSort),
      zoteroPersist: Array.isArray(options.zoteroPersist) ? options.zoteroPersist.slice() : [],
      dataProvider: options.dataProvider,
      renderCell: options.renderCell,
      htmlLabel: options.htmlLabel,
    };
    var existing = dataKey ? findColumn(dataKey) : -1;
    if (existing >= 0) {
      columns[existing] = entry;
      return entry.id;
    }
    columns.push(entry);
    H.reg("column", 1, entry.label || entry.dataKey || "");
    return entry.id;
  }

  X.ItemTreeManager.registerColumns = function (list) {
    return (list || []).map(function (options) {
      return registerColumn(options);
    });
  };
  X.ItemTreeManager.registerColumn = function (options) {
    if (Array.isArray(options)) return X.ItemTreeManager.registerColumns(options);
    return registerColumn(options);
  };
  X.ItemTreeManager.unregisterColumn = function (key) {
    var i = findColumn(key);
    if (i < 0) return;
    var lbl = columns[i].label || columns[i].dataKey || "";
    columns.splice(i, 1);
    H.reg("column", -1, lbl);
  };
  X.ItemTreeManager.isCustomColumn = function (key) {
    return findColumn(key) >= 0;
  };
  X.ItemTreeManager.refreshColumns = noop;

  globalThis.__xpi.columns = function () {
    return JSON.stringify(
      columns.map(function (c) {
        var lp = labelOf(c);
        return {
          id: c.id,
          dataKey: c.dataKey,
          label: lp.text,
          l10nID: lp.l10nID,
          pluginID: c.pluginID,
          width: c.width,
          fixedWidth: c.fixedWidth,
          noSort: c.noSort,
          zoteroPersist: c.zoteroPersist || [],
        };
      })
    );
  };

  function settleColumnValue(value, id, out, dataKey) {
    return Promise.resolve(value).then(
      function (v) {
        out[String(id)] = v === undefined || v === null ? "" : String(v);
      },
      function (e) {
        H.log("error", "column " + dataKey + " " + id + ": " + String(e));
        out[String(id)] = "";
      }
    );
  }

  globalThis.__xpi.columnValues = function (dataKey, idsJSON) {
    var ids = [];
    try {
      ids = JSON.parse(idsJSON || "[]") || [];
    } catch (e) {
      ids = [];
    }
    var index = findColumn(dataKey);
    var out = {};
    var waits = [];
    for (var i = 0; i < ids.length; i++) {
      var id = Number(ids[i]);
      out[String(id)] = "";
      if (index < 0) continue;
      var column = columns[index];
      var item = X.getItem(id);
      if (!item) continue;
      try {
        var value = "";
        if (typeof column.dataProvider === "function") {
          value = column.dataProvider(item, column.dataKey);
        } else if (typeof column.renderCell === "function") {
          var el = column.renderCell(i, "", column, false, doc);
          if (el) {
            value = el.textContent !== undefined && el.textContent !== "" ? el.textContent : el.innerText;
          }
        }
        if (value && typeof value.then === "function") {
          waits.push(settleColumnValue(value, id, out, dataKey));
          continue;
        }
        out[String(id)] = value === undefined || value === null ? "" : String(value);
      } catch (e) {
        H.log("error", "column " + dataKey + ": " + String(e));
        out[String(id)] = "";
      }
    }
    if (!waits.length) return JSON.stringify(out);
    return Promise.all(waits).then(function () {
      return JSON.stringify(out);
    });
  };

  X.ItemPaneManager.registerInfoRow = function (options) {
    var opts = options || {};
    var id = X.nextId("inforow");
    var infoLbl = opts.label ? String(opts.label) : (opts.rowID ? String(opts.rowID) : "");
    infoRows.push({
      id: id,
      rowID: opts.rowID ? String(opts.rowID) : id,
      pluginID: opts.pluginID === undefined || opts.pluginID === null ? "" : String(opts.pluginID),
      label: opts.label,
      position: opts.position ? String(opts.position) : "",
      multiline: Boolean(opts.multiline),
      nowrap: Boolean(opts.nowrap),
      editable: Boolean(opts.editable),
      onGetData: opts.onGetData,
      onSetData: opts.onSetData,
      onItemChange: opts.onItemChange,
      regLabel: infoLbl,
    });
    H.reg("section", 1, infoLbl);
    return id;
  };
  X.ItemPaneManager.unregisterInfoRow = function (key) {
    var k = String(key);
    for (var i = 0; i < infoRows.length; i++) {
      if (infoRows[i].id === k || infoRows[i].rowID === k) {
        var lbl = infoRows[i].regLabel || "";
        infoRows.splice(i, 1);
        H.reg("section", -1, lbl);
        return;
      }
    }
  };

  function settleRowValue(value, meta, rowID) {
    return Promise.resolve(value).then(
      function (v) {
        meta.value = v === undefined || v === null ? "" : String(v);
      },
      function (e) {
        H.log("error", "info row " + rowID + ": " + String(e));
        meta.value = "";
      }
    );
  }

  globalThis.__xpi.infoRows = function (itemID) {
    var item = X.getItem(Number(itemID));
    var out = [];
    var waits = [];
    for (var i = 0; i < infoRows.length; i++) {
      var row = infoRows[i];
      var lp = labelOf(row);
      var value = "";
      var pending = null;
      try {
        if (typeof row.onGetData === "function") {
          var r = row.onGetData({ item: item, rowID: row.rowID, tabType: "library", editable: row.editable });
          if (r !== undefined && r !== null && typeof r.then === "function") pending = r;
          else if (r !== undefined && r !== null) value = String(r);
        }
      } catch (e) {
        H.log("error", "info row " + row.rowID + ": " + String(e));
      }
      var meta = {
        pluginID: row.pluginID,
        rowID: row.rowID,
        label: lp.text,
        l10nID: lp.l10nID,
        value: value,
        multiline: row.multiline,
        editable: row.editable,
        position: row.position,
      };
      out.push(meta);
      if (pending) waits.push(settleRowValue(pending, meta, row.rowID));
    }
    if (!waits.length) return JSON.stringify(out);
    return Promise.all(waits).then(function () {
      return JSON.stringify(out);
    });
  };

  globalThis.__xpi.setInfoRow = function (pluginID, rowID, itemID, value) {
    var row = null;
    for (var i = 0; i < infoRows.length; i++) {
      var rowPlugin = infoRows[i].pluginID;
      if (infoRows[i].rowID === String(rowID) && (!rowPlugin || rowPlugin === String(pluginID))) {
        row = infoRows[i];
        break;
      }
    }
    if (!row) return "error: 找不到信息行 " + rowID;
    var item = X.getItem(Number(itemID));
    if (!item) return "error: 找不到条目 " + itemID;
    try {
      if (typeof row.onSetData === "function") {
        row.onSetData({ item: item, value: String(value), rowID: row.rowID, tabType: "library", editable: row.editable });
      }
    } catch (e) {
      return "error: " + String(e && e.message ? e.message : e);
    }
    return "";
  };

  var selection = { itemIDs: [], collectionID: 0, libraryID: 1, readerItemID: 0 };

  function selectedItems() {
    var out = [];
    for (var i = 0; i < selection.itemIDs.length; i++) {
      var item = X.getItem(selection.itemIDs[i]);
      if (item) out.push(item);
    }
    return out;
  }

  function collectionObject(id) {
    var cid = Number(id);
    return {
      id: cid,
      libraryID: selection.libraryID,
      name: "Collection " + cid,
      isCollection: function () {
        return true;
      },
      isLibrary: function () {
        return false;
      },
      getChildItems: function () {
        return [];
      },
      getChildCollections: function () {
        return [];
      },
      getChildItemsAsIDs: function () {
        return [];
      },
    };
  }

  function libraryObject(id) {
    var lid = Number(id);
    return {
      libraryID: lid,
      id: lid,
      name: "My Library",
      type: "user",
      editable: true,
      isCollection: function () {
        return false;
      },
      isLibrary: function () {
        return true;
      },
    };
  }

  function treeRow() {
    var collection = Boolean(selection.collectionID);
    return {
      ref: collection ? collectionObject(selection.collectionID) : libraryObject(selection.libraryID),
      isCollection: function () {
        return collection;
      },
      isLibrary: function () {
        return !collection;
      },
      isDuplicates: function () {
        return false;
      },
      isSearch: function () {
        return false;
      },
      isPublications: function () {
        return false;
      },
      isFeed: function () {
        return false;
      },
    };
  }

  var pane = win.ZoteroPane;
  pane.getSelectedItems = function (asIDs) {
    return asIDs ? selection.itemIDs.slice() : selectedItems();
  };
  pane.getSelectedCollection = function (asID) {
    if (!selection.collectionID) return false;
    return asID ? Number(selection.collectionID) : collectionObject(selection.collectionID);
  };
  pane.getSelectedCollections = function () {
    return selection.collectionID ? [collectionObject(selection.collectionID)] : [];
  };
  pane.getSelectedLibraryID = function () {
    return selection.libraryID;
  };
  pane.getCollectionTreeRow = treeRow;
  pane.getSortedItems = function () {
    var items = selectedItems();
    items.sort(function (a, b) {
      return a.id - b.id;
    });
    return items;
  };
  pane.itemsView = {
    getSelectedItems: function () {
      return selectedItems();
    },
    selection: { count: 0, focused: true },
  };
  pane.collectionsView = {
    selectedTreeRow: null,
    getSelectedItems: function () {
      return selection.collectionID ? [collectionObject(selection.collectionID)] : [];
    },
  };
  pane.selectItem = function (itemID) {
    selection.itemIDs = [Number(itemID)];
    syncSelection();
  };
  pane.selectCollection = function (collectionID) {
    selection.collectionID = Number(collectionID) || 0;
    syncSelection();
  };

  var tabs = win.Zotero_Tabs || {};
  tabs._tabs = [{ id: "zotero-pane", type: "library", data: {}, title: "" }];
  tabs.selectedIndex = 0;
  tabs.selectedID = "zotero-pane";
  tabs.selectedType = "library";
  tabs.getTabIDByItemID = function (itemID) {
    return "reader-" + Number(itemID);
  };
  tabs.getTabID = function (index) {
    var tab = tabs._tabs[Number(index)];
    return tab ? tab.id : "";
  };
  tabs.getState = function () {
    return { selectedID: tabs.selectedID, selectedType: tabs.selectedType };
  };
  tabs.select = noop;
  tabs.close = noop;
  tabs.add = function (options) {
    return options && options.id ? String(options.id) : X.nextId("tab");
  };
  win.Zotero_Tabs = tabs;

  function syncSelection() {
    pane.itemsView.selection.count = selection.itemIDs.length;
    pane.itemsView.selection.focused = true;
    pane.collectionsView.selectedTreeRow = selection.collectionID ? treeRow() : null;
    syncTabs();
  }

  function readerTab(itemID) {
    return {
      id: "reader-" + itemID,
      type: "reader",
      data: { itemID: itemID, readerType: "pdf" },
      title: "",
    };
  }

  function syncTabs() {
    var list = [{ id: "zotero-pane", type: "library", data: {}, title: "" }];
    var seen = {};
    X.readers.forEach(function (r) {
      if (seen[r.itemID]) return;
      seen[r.itemID] = true;
      list.push(readerTab(r.itemID));
    });
    var cur = selection.readerItemID;
    if (cur && !seen[cur]) list.push(readerTab(cur));
    tabs._tabs = list;
    tabs.selectedIndex = 0;
    tabs.selectedType = "library";
    tabs.selectedID = "zotero-pane";
    if (cur) {
      for (var i = 0; i < list.length; i++) {
        if (list[i].id === "reader-" + cur) {
          tabs.selectedIndex = i;
          tabs.selectedType = "reader";
          tabs.selectedID = list[i].id;
        }
      }
    }
  }

  var menuSetSelection = globalThis.__xpi.setSelection;
  globalThis.__xpi.setSelection = function (json) {
    if (menuSetSelection) menuSetSelection(json);
    var raw = {};
    try {
      raw = JSON.parse(json || "{}") || {};
    } catch (e) {
      raw = {};
    }
    function num(v) {
      var n = Number(v);
      return isNaN(n) ? 0 : n;
    }
    function list(v) {
      if (!Array.isArray(v)) return [];
      return v
        .map(Number)
        .filter(function (n) {
          return !isNaN(n);
        });
    }
    var ids = raw.ItemIDs !== undefined ? raw.ItemIDs : raw.itemIDs;
    var collection = raw.CollectionID !== undefined ? raw.CollectionID : raw.collectionID;
    var library = raw.LibraryID !== undefined ? raw.LibraryID : raw.libraryID;
    var readerItem = raw.ReaderItemID !== undefined ? raw.ReaderItemID : raw.readerItemID;
    selection = {
      itemIDs: list(ids),
      collectionID: num(collection),
      libraryID: num(library) || 1,
      readerItemID: num(readerItem),
    };
    syncSelection();
    return "";
  };

  globalThis.__xpi.notify = function (event, type, idsJSON, extraJSON) {
    var ids = [];
    var extra = {};
    try {
      ids = JSON.parse(idsJSON || "[]") || [];
    } catch (e) {
      ids = [];
    }
    try {
      extra = JSON.parse(extraJSON || "{}") || {};
    } catch (e) {
      extra = {};
    }
    var name = String(event);
    var kind = String(type);
    X.observers.slice().forEach(function (observer) {
      if (observer.types && observer.types.indexOf(kind) < 0) return;
      if (!observer.ref || typeof observer.ref.notify !== "function") return;
      try {
        var result = observer.ref.notify(name, kind, ids, extra);
        if (result && typeof result.then === "function") {
          result.then(null, function (err) {
            H.log("error", "notify " + kind + ": " + String(err && err.message ? err.message : err));
          });
        }
      } catch (err) {
        H.log("error", "notify " + kind + ": " + String(err && err.message ? err.message : err));
      }
    });
    return "";
  };

  var Reader = X.Reader;

  function readerFor(itemID) {
    var id = Number(itemID);
    for (var i = 0; i < X.readers.length; i++) {
      if (X.readers[i].itemID === id) return X.readers[i];
    }
    return null;
  }

  function makeReader(itemID) {
    var id = Number(itemID);
    var reader = {
      itemID: id,
      tabID: "reader-" + id,
      type: "pdf",
      title: "",
      state: "ready",
      _iframeWindow: { document: doc, window: win },
      getItem: function () {
        return X.getItem(id);
      },
      navigate: noop,
      setAnnotations: noop,
      close: noop,
    };
    X.readers.push(reader);
    return reader;
  }

  Reader.registerEventListener = function (type, handler, pluginID) {
    var id = X.nextId("reader");
    readerListeners.push({
      id: id,
      type: String(type),
      handler: handler,
      pluginID: pluginID === undefined || pluginID === null ? "" : String(pluginID),
    });
    H.reg("reader", 1);
    return id;
  };
  function dropReaderListeners(match) {
    for (var i = readerListeners.length - 1; i >= 0; i--) {
      if (match(readerListeners[i])) {
        readerListeners.splice(i, 1);
        H.reg("reader", -1);
      }
    }
  }
  Reader.unregisterEventListener = function (type, handler) {
    if (typeof handler === "function") {
      var kind = String(type);
      dropReaderListeners(function (l) {
        return l.type === kind && l.handler === handler;
      });
      return;
    }
    var key = String(type);
    dropReaderListeners(function (l) {
      return l.id === key;
    });
  };
  Reader._unregisterEventListenerByPluginID = function (pluginID) {
    var key = String(pluginID);
    dropReaderListeners(function (l) {
      return l.pluginID === key;
    });
  };
  Reader.getByTabID = function (tabID) {
    var key = String(tabID);
    for (var i = 0; i < X.readers.length; i++) {
      if (X.readers[i].tabID === key) return X.readers[i];
    }
    return null;
  };
  Reader.getByItemID = function (itemID) {
    return readerFor(itemID);
  };
  Reader.getOpenStates = function () {
    return {};
  };

  globalThis.__xpi.notifyReader = function (itemID, event) {
    var id = Number(itemID);
    var name = String(event);
    var reader = readerFor(id);
    var notify = globalThis.__xpi.notify;
    if (name === "close") {
      if (reader) {
        var index = X.readers.indexOf(reader);
        if (index >= 0) X.readers.splice(index, 1);
        notify("close", "tab", JSON.stringify([reader.tabID]), "{}");
        syncTabs();
      }
      return "";
    }
    var added = !reader;
    if (added) reader = makeReader(id);
    if (name === "open" || name === "select") reader.state = "ready";
    if (added) {
      syncTabs();
      var extra = {};
      extra[reader.tabID] = { type: "reader", itemID: id };
      notify("add", "tab", JSON.stringify([reader.tabID]), JSON.stringify(extra));
    }
    if (name === "open") notify("open", "file", JSON.stringify([id]), "{}");
    return "";
  };

  globalThis.ZoteroPane = pane;
  globalThis.Zotero_Tabs = tabs;
})();
