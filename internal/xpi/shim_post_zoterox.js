(function () {
  var X = __xpiInternals;
  var H = X.H;
  var Zotero = X.Zotero;

  function DisjointSetForest() {
    this.parent = {};
    this.rank = {};
  }

  DisjointSetForest.prototype.find = function (x) {
    var parent = this.parent;
    var id = x.id;
    if (parent[id] === undefined) {
      parent[id] = x;
      this.rank[id] = 0;
      return x;
    }
    var root = parent[id];
    while (parent[root.id] !== root) root = parent[root.id];
    var node = x;
    while (parent[node.id] !== root) {
      var next = parent[node.id];
      parent[node.id] = root;
      node = next;
    }
    return root;
  };

  DisjointSetForest.prototype.union = function (x, y) {
    var rootX = this.find(x);
    var rootY = this.find(y);
    if (rootX.id === rootY.id) return;
    if (this.rank[rootX.id] < this.rank[rootY.id]) {
      this.parent[rootX.id] = rootY;
    } else if (this.rank[rootX.id] > this.rank[rootY.id]) {
      this.parent[rootY.id] = rootX;
    } else {
      this.parent[rootY.id] = rootX;
      this.rank[rootX.id] = (this.rank[rootX.id] || 0) + 1;
    }
  };

  DisjointSetForest.prototype.sameSet = function (x, y) {
    return this.find(x).id === this.find(y).id;
  };

  DisjointSetForest.prototype.findAll = function (idsOnly) {
    var groups = {};
    var order = [];
    var parent = this.parent;
    for (var key in parent) {
      var root = this.find(parent[key]);
      var rid = String(root.id);
      if (!groups[rid]) {
        groups[rid] = [];
        order.push(rid);
      }
      groups[rid].push(Number(key));
    }
    var out = [];
    for (var i = 0; i < order.length; i++) {
      var list = groups[order[i]];
      if (list.length < 2) continue;
      if (idsOnly) out = out.concat(list);
      else out.push(list);
    }
    return out;
  };

  DisjointSetForest.prototype.findAllInSet = function (item, includeItem) {
    var id = Number(item && item.id);
    var parent = this.parent;
    if (parent[id] === undefined) return [];
    var root = this.find({ id: id });
    var out = [];
    for (var key in parent) {
      if (this.find(parent[key]).id !== root.id) continue;
      var member = Number(key);
      if (!includeItem && member === id) continue;
      out.push(member);
    }
    out.sort(function (a, b) { return a - b; });
    return out;
  };

  function Duplicates(libraryID) {
    this._libraryID = Number(libraryID) || 0;
    this._sets = null;
  }

  Object.defineProperty(Duplicates.prototype, "libraryID", {
    configurable: true,
    get: function () { return Number(this._libraryID) || 0; },
  });

  Object.defineProperty(Duplicates.prototype, "name", {
    configurable: true,
    get: function () {
      if (typeof Zotero.getString === "function") return Zotero.getString("pane.collections.duplicate");
      return "Duplicates";
    },
  });

  Duplicates.prototype._getObjectFromID = function (id) {
    return { id: Number(id) };
  };

  Duplicates.prototype._findDuplicates = function () {
    var self = this;
    return H.zoteroxFindDuplicates(Number(self._libraryID) || 0).then(function (groups) {
      var sets = new DisjointSetForest();
      var list = groups || [];
      for (var i = 0; i < list.length; i++) {
        var ids = list[i] || [];
        for (var j = 1; j < ids.length; j++) {
          sets.union(
            self._getObjectFromID(ids[j - 1]),
            self._getObjectFromID(ids[j])
          );
        }
      }
      self._sets = sets;
      return sets;
    });
  };

  Duplicates.prototype.getSetItemsByItemID = function (itemID) {
    if (!this._sets) return [];
    return this._sets.findAllInSet({ id: Number(itemID) }, true);
  };

  Duplicates.prototype.getSearchObject = function () {
    var self = this;
    return Promise.resolve(self._findDuplicates()).then(function () {
      var ids = self._sets ? self._sets.findAll(true) : [];
      ids.sort(function (a, b) { return a - b; });
      var search = new Zotero.Search({ libraryID: self._libraryID });
      search.search = function () {
        return Promise.resolve(ids.slice());
      };
      search.getConditions = function () {
        return [];
      };
      return search;
    });
  };

  Zotero.DisjointSetForest = DisjointSetForest;
  Zotero.Duplicates = Duplicates;

  var SyncRunner = {
    syncInProgress: false,
    lastSyncStatus: false,
    delayIndefinite: function () {
      return null;
    },
  };

  function SyncAPIClient() {}

  SyncAPIClient.prototype.getDeleted = function () {
    return Promise.resolve({ deleted: { items: [], collections: [], searches: [], settings: [] } });
  };

  Zotero.Sync = {
    Runner: SyncRunner,
    APIClient: SyncAPIClient,
    Data: {
      Local: {
        _saveObjectFromJSON: function () {
          return Promise.resolve();
        },
      },
    },
  };

  function skipSpace(src, i) {
    while (i < src.length && /\s/.test(src.charAt(i))) i++;
    return i;
  }

  function skipQuoted(src, i) {
    var quote = src.charAt(i);
    var j = i + 1;
    while (j < src.length) {
      var ch = src.charAt(j);
      if (ch === "\\") {
        j += 2;
        continue;
      }
      if (ch === quote) return j + 1;
      j++;
    }
    return j;
  }

  function scanPrefs(src) {
    var out = [];
    var i = 0;
    while (i < src.length) {
      var at = src.indexOf("pref(", i);
      if (at < 0) break;
      var j = skipSpace(src, at + 5);
      var quote = src.charAt(j);
      var key = "";
      if (quote === "'" || quote === '"') {
        var end = skipQuoted(src, j);
        key = src.slice(j + 1, end - 1);
        j = skipSpace(src, end);
      }
      if (!key || src.charAt(j) !== ",") {
        i = at + 5;
        continue;
      }
      j++;
      var start = j;
      var depth = 0;
      while (j < src.length) {
        var ch = src.charAt(j);
        if (ch === "'" || ch === '"' || ch === "`") {
          j = skipQuoted(src, j);
          continue;
        }
        if (ch === "(" || ch === "[" || ch === "{") {
          depth++;
        } else if (ch === ")" || ch === "]" || ch === "}") {
          if (depth === 0) break;
          depth--;
        } else if (ch === "," && depth === 0) {
          break;
        }
        j++;
      }
      out.push({ key: key, value: src.slice(start, j).trim() });
      i = j;
    }
    return out;
  }

  function prefValue(expr) {
    var text = String(expr).trim();
    var wrapped = /^JSON\.stringify\s*\(([\s\S]*)\)$/.exec(text);
    if (wrapped) {
      var inner = wrapped[1].trim();
      try {
        JSON.parse(inner);
      } catch (e) {
        return undefined;
      }
      return inner;
    }
    if (text === "true") return true;
    if (text === "false") return false;
    if (/^-?[0-9]+(?:\.[0-9]+)?$/.test(text)) return Number(text);
    var str = /^(['"])([\s\S]*)\1$/.exec(text);
    if (str) return str[2];
    return undefined;
  }

  function loadPrefDefaults() {
    var info = X.info || {};
    var root = String(info.rootURI || "");
    if (!root) return;
    var src = "";
    try {
      src = H.readFile(root + "prefs.js");
    } catch (e) {
      return;
    }
    if (!src) return;
    var list = scanPrefs(src);
    for (var i = 0; i < list.length; i++) {
      if (Zotero.Prefs.get(list[i].key, true) !== undefined) continue;
      var value = prefValue(list[i].value);
      if (value === undefined) continue;
      Zotero.Prefs.set(list[i].key, value, true);
    }
  }

  loadPrefDefaults();

  function headlessEvent() {
    return {
      addListener: function () {},
      removeListener: function () {},
    };
  }

  function installHeadlessViews() {
    var win = Zotero.getMainWindow ? Zotero.getMainWindow() : null;
    var pane = win && win.ZoteroPane;
    if (!pane) return;
    function fill(target, defaults) {
      Object.keys(defaults).forEach(function (key) {
        if (target[key] === undefined) target[key] = defaults[key];
      });
      return target;
    }
    pane.collectionsView = fill(pane.collectionsView || {}, {
      renderItem: function (index, selection, oldDiv, columns) {
        return oldDiv;
      },
      getRow: function () {
        return false;
      },
      onSelect: headlessEvent(),
    });
    pane.itemsView = fill(pane.itemsView || {}, {
      onRefresh: headlessEvent(),
      onSelect: headlessEvent(),
      selection: {},
      waitForLoad: function () {
        return Promise.resolve();
      },
    });
    fill(pane.itemsView.selection, {
      clearSelection: function () {},
      selectEventsSuppressed: false,
    });
  }

  installHeadlessViews();
})();
