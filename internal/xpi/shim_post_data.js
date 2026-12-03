(function () {
  var X = __xpiInternals;
  var H = X.H;
  var Zotero = X.Zotero;
  var ItemPrototype = X.ItemPrototype;
  var Items = X.Items;
  var Libraries = X.Libraries;
  var noop = X.noop;
  var track = X.track;
  var getItem = X.getItem;

  var S = H.dataSchema() || { Types: [], Fields: [], CreatorTypes: [], Bases: {} };
  var typeID = {}, typeName = {}, typeLocalized = {}, typeFieldIDs = {}, typeCreatorTypeIDs = {};
  var typePrimaryCT = {}, typeBases = {};
  (S.Types || []).forEach(function (t) {
    typeID[t.name] = t.id;
    typeName[t.id] = t.name;
    typeLocalized[t.name] = t.localized || t.name;
    typeFieldIDs[t.id] = t.fieldIDs || [];
    typeCreatorTypeIDs[t.id] = t.creatorTypeIDs || [];
    typePrimaryCT[t.id] = t.primaryCreatorTypeID || 0;
  });
  Object.keys(S.Bases || {}).forEach(function (name) {
    typeBases[name] = S.Bases[name] || {};
  });

  var fieldID = {}, fieldName = {}, fieldLocalized = {}, fieldBase = {}, fieldBaseID = {}, baseGroups = {};
  (S.Fields || []).forEach(function (f) {
    fieldID[f.name] = f.id;
    fieldName[f.id] = f.name;
    fieldLocalized[f.name] = f.localized || f.name;
    fieldBase[f.name] = f.base || "";
    fieldBaseID[f.name] = f.baseID || 0;
    if (f.base) {
      if (!baseGroups[f.base]) baseGroups[f.base] = [];
      baseGroups[f.base].push(f.name);
    }
  });

  var ctID = {}, ctName = {}, ctLocalized = {};
  (S.CreatorTypes || []).forEach(function (c) {
    ctID[c.name] = c.id;
    ctName[c.id] = c.name;
    ctLocalized[c.name] = c.localized || c.name;
  });

  function typeIDOf(name) {
    return typeID[String(name)] || 0;
  }
  function typeOf(id) {
    return typeName[Number(id)] || "";
  }
  function validFieldForType(name, tid) {
    return (typeFieldIDs[tid] || []).indexOf(fieldID[name]) >= 0;
  }
  function fieldForBase(tid, base) {
    if (validFieldForType(base, tid)) return base;
    var m = typeBases[typeName[tid]] || {};
    return m[base] || "";
  }
  function idsOf(v) {
    if (v === undefined || v === null || v === false) return [];
    if (Object.prototype.toString.call(v) === "[object Array]") return v.map(Number);
    return [Number(v)];
  }
  function plainText(html) {
    return String(html || "").replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
  }
  function baseName(path) {
    var s = String(path || "");
    var i = Math.max(s.lastIndexOf("/"), s.lastIndexOf("\\"));
    return i >= 0 ? s.slice(i + 1) : s;
  }
  function record(item) {
    if (item._xpiRecord === undefined) {
      item._xpiRecord = item.id && H.dataHas() ? H.dataItem(Number(item.id)) : null;
    }
    return item._xpiRecord;
  }
  function invalidate(item) {
    item._xpiRecord = undefined;
  }
  function recValue(item, key, fallback) {
    var r = record(item);
    if (r && r[key] !== undefined && r[key] !== null) return r[key];
    return fallback;
  }
  function fieldsOf(item) {
    if (!item._fields) item._fields = {};
    return item._fields;
  }
  function notify(event, type, id) {
    X.notify(event, type, [Number(id)], {});
  }

  function primaryCreatorTypeName(item) {
    return ctName[typePrimaryCT[item.itemTypeID] || 0] || "";
  }

  function firstCreatorCreators(item) {
    var list = item.getCreators();
    var primary = primaryCreatorTypeName(item);
    var picked = primary
      ? list.filter(function (c) { return c.creatorType === primary; })
      : [];
    if (!picked.length) picked = list.filter(function (c) { return c.creatorType === "editor"; });
    if (!picked.length && !primary) picked = list;
    return picked;
  }

  function firstCreatorText(item) {
    var names = firstCreatorCreators(item).map(function (c) {
      return String(c.lastName || c.name || c.firstName || "");
    }).filter(function (n) { return n !== ""; });
    if (!names.length) return "";
    if (names.length === 1) return names[0];
    if (names.length === 2) return names[0] + " and " + names[1];
    return names[0] + " et al.";
  }

  ItemPrototype.getField = function (name, unformatted, includeBaseMapped) {
    var key = String(name);
    if (key === "firstCreator") return firstCreatorText(this);
    var fields = fieldsOf(this);
    var v = fields[key];
    if (v !== undefined && v !== null && v !== "") return String(v);
    var tid = this.itemTypeID;
    if (includeBaseMapped !== false) {
      var mapped = fieldForBase(tid, key);
      if (mapped && mapped !== key && fields[mapped] !== undefined && fields[mapped] !== "")
        return String(fields[mapped]);
    }
    return v === undefined || v === null ? "" : String(v);
  };

  ItemPrototype.setField = function (name, value, loadIn) {
    var key = String(name);
    if (key === "firstCreator") return;
    var next = value === undefined || value === null ? "" : String(value);
    if (!validFieldForType(key, this.itemTypeID)) {
      var mapped = fieldForBase(this.itemTypeID, fieldBase[key] || key);
      if (mapped) key = mapped;
    }
    var fields = fieldsOf(this);
    if (next === (fields[key] === undefined ? "" : String(fields[key]))) return;
    fields[key] = next;
    this._changed[key] = true;
  };

  ItemPrototype.getFieldID = function (name) {
    return fieldID[String(name)] || false;
  };

  Object.defineProperty(ItemPrototype, "firstCreator", {
    configurable: true,
    get: function () { return firstCreatorText(this); },
    set: function () {},
  });

  Object.defineProperty(ItemPrototype, "itemTypeID", {
    configurable: true,
    get: function () {
      return typeIDOf(this.itemType);
    },
    set: function (v) {
      var name = typeOf(v);
      if (name) this.itemType = name;
    },
  });

  Object.defineProperty(ItemPrototype, "version", {
    configurable: true,
    get: function () { return Number(recValue(this, "Version", 0)); },
    set: function (v) { this._xpiVersion = Number(v); },
  });

  Object.defineProperty(ItemPrototype, "dateAdded", {
    configurable: true,
    get: function () { return String(this._xpiDateAddedValue !== undefined ? this._xpiDateAddedValue : recValue(this, "DateAdded", "")); },
    set: function (v) {
      this._xpiDateAddedValue = String(v);
      this._xpiDateAdded = String(v);
    },
  });

  Object.defineProperty(ItemPrototype, "dateModified", {
    configurable: true,
    get: function () { return String(recValue(this, "DateModified", "")); },
    set: function (v) { this._xpiDateModified = String(v); },
  });

  Object.defineProperty(ItemPrototype, "parentID", {
    configurable: true,
    get: function () {
      if (this._xpiParentID !== undefined) return Number(this._xpiParentID);
      return Number(recValue(this, "ParentID", 0));
    },
    set: function (v) {
      this._xpiParentID = Number(v) || 0;
      this._xpiParentChanged = true;
    },
  });

  Object.defineProperty(ItemPrototype, "deleted", {
    configurable: true,
    get: function () {
      if (this._xpiForceNotDeleted) return false;
      if (this._xpiDeleted !== undefined) return Boolean(this._xpiDeleted);
      return Boolean(recValue(this, "Deleted", false));
    },
    set: function (v) {
      this._xpiDeleted = Boolean(v);
    },
  });

  Object.defineProperty(ItemPrototype, "parentKey", {
    configurable: true,
    get: function () { return String(recValue(this, "ParentKey", "")); },
  });

  Object.defineProperty(ItemPrototype, "parentItem", {
    configurable: true,
    get: function () {
      var id = this.parentID;
      return id ? getItem(id) : null;
    },
    set: function (v) {
      if (!v) {
        this.parentID = 0;
        return;
      }
      this.parentID = Number(v.id);
    },
  });

  Object.defineProperty(ItemPrototype, "topLevelItem", {
    configurable: true,
    get: function () {
      var cur = this;
      for (var i = 0; i < 8 && cur.parentID; i++) {
        var next = getItem(cur.parentID);
        if (!next) break;
        cur = next;
      }
      return cur;
    },
  });

  ItemPrototype.isTopLevelItem = function () {
    return !this.parentID;
  };
  ItemPrototype.isAnnotation = function () {
    return this.itemType === "annotation";
  };
  ItemPrototype.isEditable = function () {
    return true;
  };
  ItemPrototype.loadDataTypes = function () {
    return Promise.resolve(true);
  };
  ItemPrototype.loadAllData = function () {
    return Promise.resolve(true);
  };
  ItemPrototype.load = function () {
    return Promise.resolve(true);
  };

  function annotationState(item) {
    if (item._xpiAnn === undefined) {
      var rec = item.id && H.dataHas() ? H.dataAnnotation(Number(item.id)) : null;
      item._xpiAnn = rec || {};
    }
    return item._xpiAnn;
  }

  function annotationText(item, key) {
    var v = annotationState(item)[key];
    return v === undefined || v === null ? "" : String(v);
  }

  function setAnnotationText(item, key, value) {
    var next = value === undefined || value === null ? "" : String(value);
    var ann = annotationState(item);
    if (String(ann[key] === undefined || ann[key] === null ? "" : ann[key]) === next) return;
    ann[key] = next;
    item._xpiAnnChanged = true;
  }

  function saveAnnotationChanges(item) {
    if (!item._xpiAnnChanged) return;
    if (!item.id || !H.dataHas()) return;
    H.dataSetAnnotation(Number(item.id), JSON.stringify({
      annotationText: annotationText(item, "annotationText"),
      annotationComment: annotationText(item, "annotationComment"),
      annotationColor: annotationText(item, "annotationColor"),
    }));
    item._xpiAnnChanged = false;
    item._xpiAnn = undefined;
    invalidate(item);
    notify("modify", "item", item.id);
  }

  Object.defineProperty(ItemPrototype, "annotationType", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationType") : ""; },
  });

  Object.defineProperty(ItemPrototype, "annotationText", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationText") : ""; },
    set: function (v) { setAnnotationText(this, "annotationText", v); },
  });

  Object.defineProperty(ItemPrototype, "annotationComment", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationComment") : ""; },
    set: function (v) { setAnnotationText(this, "annotationComment", v); },
  });

  Object.defineProperty(ItemPrototype, "annotationColor", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationColor") : ""; },
    set: function (v) { setAnnotationText(this, "annotationColor", v); },
  });

  Object.defineProperty(ItemPrototype, "annotationPageLabel", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationPageLabel") : ""; },
  });

  Object.defineProperty(ItemPrototype, "annotationSortIndex", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationSortIndex") : ""; },
  });

  Object.defineProperty(ItemPrototype, "annotationPosition", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationPosition") : ""; },
  });

  Object.defineProperty(ItemPrototype, "annotationAuthorName", {
    configurable: true,
    get: function () { return this.isAnnotation() ? annotationText(this, "annotationAuthorName") : ""; },
  });

  Object.defineProperty(ItemPrototype, "annotationIsExternal", {
    configurable: true,
    get: function () { return this.isAnnotation() ? Boolean(annotationState(this).annotationIsExternal) : false; },
  });

  function normalizeCreator(c) {
    if (!c) return null;
    var mode = c.fieldMode === undefined || c.fieldMode === null ? (c.name ? 1 : 0) : Number(c.fieldMode);
    var type = c.creatorType || "";
    if (!type && c.creatorTypeID) type = ctName[Number(c.creatorTypeID)] || "";
    var first = c.firstName === undefined || c.firstName === null ? "" : String(c.firstName);
    var last = c.lastName === undefined || c.lastName === null ? "" : String(c.lastName);
    var name = c.name === undefined || c.name === null ? "" : String(c.name);
    if (mode === 1) {
      if (!name) name = last;
      last = name;
      first = "";
    }
    if (!first && !last && !name) return null;
    return { firstName: first, lastName: last, name: mode === 1 ? last : name, creatorType: type, fieldMode: mode };
  }

  ItemPrototype.getCreators = function () {
    if (!this._xpiCreators) {
      var r = record(this);
      var list = (r && r.Creators) || [];
      this._xpiCreators = list.map(normalizeCreator).filter(function (c) { return c; });
    }
    return this._xpiCreators.map(function (c) {
      return { firstName: c.firstName, lastName: c.lastName, name: c.name, creatorType: c.creatorType, fieldMode: c.fieldMode };
    });
  };

  ItemPrototype.getCreator = function (index) {
    var list = this.getCreators();
    return list[Number(index)] || false;
  };

  ItemPrototype.numCreators = function () {
    return this.getCreators().length;
  };

  ItemPrototype.getCreatorsJSON = function () {
    return JSON.stringify(this.getCreators());
  };

  ItemPrototype.setCreators = function (list) {
    var next = (list || []).map(normalizeCreator).filter(function (c) { return c; });
    this._xpiCreators = next;
    if (!this.id || !H.dataHas()) return;
    H.dataSetCreators(Number(this.id), JSON.stringify(next));
    invalidate(this);
    notify("modify", "item", this.id);
  };

  ItemPrototype.setCreator = function (index, creator) {
    var list = this.getCreators();
    var c = normalizeCreator(creator);
    if (!c) return;
    list[Number(index)] = c;
    this.setCreators(list);
  };

  ItemPrototype.getNotes = function () {
    if (!this.id) return (this._xpiNotes || []).slice();
    return (recValue(this, "Notes", []) || []).slice();
  };

  ItemPrototype.getAttachments = function () {
    if (!this.id) return (this._xpiAttachments || []).slice();
    return (recValue(this, "Attachments", []) || []).slice();
  };

  ItemPrototype.numNotes = function () {
    return this.getNotes().length;
  };

  ItemPrototype.numAttachments = function () {
    return this.getAttachments().length;
  };

  ItemPrototype.getAnnotations = function (includeTrashed) {
    if (!this.id || !H.dataHas()) return [];
    var list = H.dataAnnotations(JSON.stringify({
      ParentID: Number(this.id),
      IncludeTrashed: Boolean(includeTrashed),
    })) || [];
    var out = [];
    for (var i = 0; i < list.length; i++) {
      var item = getItem(Number(list[i].ID));
      if (!item) continue;
      item._xpiAnn = list[i];
      out.push(item);
    }
    return out;
  };

  function attachmentScore(item) {
    if (!item) return -1;
    if (item.isPDFAttachment()) return 4;
    if (item.isEPUBAttachment()) return 3;
    if (item.isFileAttachment()) return 2;
    if (item.isAttachment()) return 1;
    return 0;
  }

  ItemPrototype.getBestAttachments = function () {
    var self = this;
    var list = this.getAttachments().map(getItem).filter(function (it) { return it; });
    list.sort(function (a, b) { return attachmentScore(b) - attachmentScore(a); });
    return list;
  };

  ItemPrototype.getBestAttachment = function () {
    var list = this.getBestAttachments();
    return list.length ? list[0] : false;
  };

  ItemPrototype.getCollections = function () {
    if (!this.id) return (this._xpiCollections || []).slice();
    return (recValue(this, "Collections", []) || []).slice();
  };

  ItemPrototype.addToCollection = function (id) {
    var collID = Number(id);
    if (!collID) return false;
    if (!this.id) {
      var list = (this._xpiCollections || []).slice();
      if (list.indexOf(collID) < 0) list.push(collID);
      this._xpiCollections = list;
      return true;
    }
    H.dataAddToCollection(collID, JSON.stringify([Number(this.id)]));
    invalidate(this);
    notify("modify", "item", this.id);
    return true;
  };

  ItemPrototype.removeFromCollection = function (id) {
    var collID = Number(id);
    if (!collID) return;
    if (!this.id) {
      this._xpiCollections = (this._xpiCollections || []).filter(function (c) { return c !== collID; });
      return;
    }
    H.dataRemoveFromCollection(collID, JSON.stringify([Number(this.id)]));
    invalidate(this);
    notify("modify", "item", this.id);
  };

  ItemPrototype.setCollections = function (ids) {
    var list = idsOf(ids);
    if (!this.id) {
      this._xpiCollections = list;
      return;
    }
    H.dataSetCollections(Number(this.id), JSON.stringify(list));
    invalidate(this);
    notify("modify", "item", this.id);
  };

  ItemPrototype.inCollection = function (id) {
    return this.getCollections().indexOf(Number(id)) >= 0;
  };

  ItemPrototype.getRelations = function () {
    var out = {};
    var src = this._xpiRelations || recValue(this, "Relations", {}) || {};
    Object.keys(src).forEach(function (pred) {
      var v = src[pred];
      out[pred] = Object.prototype.toString.call(v) === "[object Array]" ? v.slice() : [v];
    });
    return out;
  };

  ItemPrototype.getRelationsByPredicate = function (predicate) {
    return (this.getRelations()[String(predicate)] || []).slice();
  };

  ItemPrototype.setRelations = function (relations) {
    var out = {};
    var src = relations || {};
    Object.keys(src).forEach(function (pred) {
      var v = src[pred];
      out[pred] = Object.prototype.toString.call(v) === "[object Array]" ? v.map(String) : [String(v)];
    });
    this._xpiRelations = out;
    if (!this.id) return;
    H.dataSetRelations(Number(this.id), JSON.stringify(out));
    invalidate(this);
    notify("modify", "item", this.id);
  };

  ItemPrototype.addRelation = function (predicate, object) {
    var rel = this.getRelations();
    var pred = String(predicate);
    var list = rel[pred] || [];
    if (list.indexOf(String(object)) < 0) list.push(String(object));
    rel[pred] = list;
    this.setRelations(rel);
  };

  ItemPrototype.removeRelation = function (predicate, object) {
    var rel = this.getRelations();
    var pred = String(predicate);
    rel[pred] = (rel[pred] || []).filter(function (o) { return o !== String(object); });
    if (!rel[pred].length) delete rel[pred];
    this.setRelations(rel);
  };

  var LINK_MODES = {
    LINK_MODE_IMPORTED_FILE: 0,
    LINK_MODE_IMPORTED_URL: 1,
    LINK_MODE_LINKED_FILE: 2,
    LINK_MODE_LINKED_URL: 3,
    LINK_MODE_EMBEDDED_IMAGE: 4,
  };

  function linkModeNumber(name) {
    var key = "LINK_MODE_" + String(name || "").toUpperCase();
    return LINK_MODES[key] === undefined ? -1 : LINK_MODES[key];
  }

  function linkModeNameOf(v) {
    var n = Number(v);
    for (var k in LINK_MODES) {
      if (LINK_MODES[k] === n) return k.slice("LINK_MODE_".length).toLowerCase();
    }
    return "";
  }

  function attachmentState(item) {
    if (!item._xpiAtt) {
      var meta = recValue(item, "Attachment", {}) || {};
      item._xpiAtt = {
        linkMode: meta.linkMode || "",
        contentType: meta.contentType || "",
        path: meta.path || "",
        filename: meta.filename || "",
        hash: meta.hash || "",
        mtime: meta.mtime || 0,
      };
    }
    return item._xpiAtt;
  }

  function pushAttachment(item) {
    if (!item.id || !H.dataHas()) return;
    var a = attachmentState(item);
    if (a.changed) {
      H.dataSetAttachment(Number(item.id), JSON.stringify({
        linkMode: a.linkMode,
        contentType: a.contentType,
        path: a.path,
        filename: a.filename,
        hash: a.hash,
        mtime: a.mtime,
      }));
      a.changed = false;
      invalidate(item);
      notify("modify", "item", item.id);
    }
  }

  function attachmentLinkMode(item) {
    var name = attachmentState(item).linkMode;
    return linkModeNumber(name);
  }

  Object.defineProperty(ItemPrototype, "attachmentPath", {
    configurable: true,
    get: function () { return String(attachmentState(this).path || ""); },
    set: function (v) {
      var a = attachmentState(this);
      a.path = String(v === undefined || v === null ? "" : v);
      a.changed = true;
      pushAttachment(this);
    },
  });

  Object.defineProperty(ItemPrototype, "attachmentFilename", {
    configurable: true,
    get: function () {
      var a = attachmentState(this);
      if (a.filename) return String(a.filename);
      if (a.path && a.path.indexOf("storage:") === 0) return a.path.slice("storage:".length);
      return baseName(a.path);
    },
    set: function (v) {
      var a = attachmentState(this);
      a.filename = String(v === undefined || v === null ? "" : v);
      a.changed = true;
      pushAttachment(this);
    },
  });

  Object.defineProperty(ItemPrototype, "attachmentContentType", {
    configurable: true,
    get: function () { return String(attachmentState(this).contentType || ""); },
    set: function (v) {
      var a = attachmentState(this);
      a.contentType = String(v === undefined || v === null ? "" : v);
      a.changed = true;
      pushAttachment(this);
    },
  });

  Object.defineProperty(ItemPrototype, "attachmentLinkMode", {
    configurable: true,
    get: function () { return attachmentLinkMode(this); },
    set: function (v) {
      var a = attachmentState(this);
      a.linkMode = typeof v === "number" ? linkModeNameOf(v) : String(v || "");
      a.changed = true;
      pushAttachment(this);
    },
  });

  Object.defineProperty(ItemPrototype, "attachmentHash", {
    configurable: true,
    get: function () { return String(attachmentState(this).hash || ""); },
    set: function (v) {
      var a = attachmentState(this);
      a.hash = String(v === undefined || v === null ? "" : v);
      a.changed = true;
      pushAttachment(this);
    },
  });

  Object.defineProperty(ItemPrototype, "attachmentModificationTime", {
    configurable: true,
    get: function () { return Number(attachmentState(this).mtime || 0); },
    set: function (v) {
      var a = attachmentState(this);
      a.mtime = Number(v) || 0;
      a.changed = true;
      pushAttachment(this);
    },
  });

  ItemPrototype.isPDFAttachment = function () {
    return this.isAttachment() && this.attachmentContentType === "application/pdf";
  };
  ItemPrototype.isEPUBAttachment = function () {
    return this.isAttachment() && this.attachmentContentType === "application/epub+zip";
  };
  ItemPrototype.isWebAttachment = function () {
    return this.isAttachment() && this.attachmentLinkMode === LINK_MODES.LINK_MODE_LINKED_URL;
  };
  ItemPrototype.isImportedAttachment = function () {
    var mode = this.attachmentLinkMode;
    return this.isAttachment() && (mode === LINK_MODES.LINK_MODE_IMPORTED_FILE || mode === LINK_MODES.LINK_MODE_IMPORTED_URL);
  };
  ItemPrototype.isStoredFileAttachment = function () {
    return this.isImportedAttachment() && !this.isSnapshotAttachment();
  };
  ItemPrototype.isLinkedFileAttachment = function () {
    return this.isAttachment() && this.attachmentLinkMode === LINK_MODES.LINK_MODE_LINKED_FILE;
  };
  ItemPrototype.isFileAttachment = function () {
    var mode = this.attachmentLinkMode;
    return this.isAttachment() && (mode === LINK_MODES.LINK_MODE_IMPORTED_FILE ||
      mode === LINK_MODES.LINK_MODE_IMPORTED_URL || mode === LINK_MODES.LINK_MODE_LINKED_FILE ||
      mode === LINK_MODES.LINK_MODE_EMBEDDED_IMAGE);
  };
  ItemPrototype.isSnapshotAttachment = function () {
    return this.isAttachment() && this.attachmentLinkMode === LINK_MODES.LINK_MODE_IMPORTED_URL &&
      (this.attachmentContentType === "text/html" || this.attachmentContentType === "application/xhtml+xml");
  };

  ItemPrototype.getFilePath = function () {
    if (!this.id || !this.isAttachment()) return false;
    var path = H.dataFilePath(Number(this.id));
    return path || false;
  };

  ItemPrototype.getFilePathAsync = function () {
    return Promise.resolve(this.getFilePath());
  };

  ItemPrototype.fileExists = function () {
    if (!this.id || !this.isAttachment()) return false;
    return Boolean(H.dataFileInfo(Number(this.id)).Exists);
  };

  ItemPrototype.fileExistsCached = function () {
    return this.fileExists();
  };

  ItemPrototype.getNote = function () {
    if (this._xpiNote !== undefined) return String(this._xpiNote);
    return String(recValue(this, "Note", ""));
  };

  ItemPrototype.setNote = function (html) {
    var next = html === undefined || html === null ? "" : String(html);
    this._xpiNote = next;
    if (!this.id || !H.dataHas()) return;
    H.dataSetNote(Number(this.id), next);
    this._xpiNote = undefined;
    invalidate(this);
    notify("modify", "item", this.id);
  };

  ItemPrototype.getNoteTitle = function (html) {
    var text = plainText(html === undefined ? this.getNote() : html);
    return text.length > 120 ? text.slice(0, 120) : text;
  };

  ItemPrototype.getDisplayTitle = function () {
    var title = this.getField("title");
    if (this.isNote()) {
      if (title) return title;
      var note = this.getNote();
      if (note) return this.getNoteTitle(note);
    }
    if (title) return title;
    if (this.isAttachment()) {
      var name = this.attachmentFilename;
      if (name) return name;
      var path = this.getFilePath();
      if (path) return baseName(path);
      return "[" + (typeLocalized[this.itemType] || this.itemType) + "]";
    }
    return "[" + (typeLocalized[this.itemType] || this.itemType) + "]";
  };

  ItemPrototype.toJSON = function () {
    var out = {
      key: this.key,
      version: this.version,
      itemType: this.itemType,
      libraryID: Number(this.libraryID),
      dateAdded: this.dateAdded,
      dateModified: this.dateModified,
      deleted: Boolean(this.deleted),
      fields: {},
      creators: this.getCreators(),
      tags: this.getTags().map(function (t) { return t.tag; }),
      collections: this.getCollections(),
      relations: this.getRelations(),
      parentItem: this.parentKey,
    };
    var f = fieldsOf(this);
    for (var k in f) out.fields[k] = f[k];
    if (this.isNote()) out.note = this.getNote();
    if (this.isAttachment()) {
      out.attachmentPath = this.attachmentPath;
      out.attachmentFilename = this.attachmentFilename;
      out.attachmentContentType = this.attachmentContentType;
      out.attachmentLinkMode = this.attachmentLinkMode;
    }
    return out;
  };

  function newItemObject(type) {
    var item = Object.create(ItemPrototype);
    item.id = 0;
    item.key = "";
    item.libraryID = userLibraryID();
    item.itemType = type || "document";
    item._fields = {};
    item._tags = [];
    item._changed = {};
    item._tagAdds = {};
    item._tagRemoves = {};
    item._xpiCreators = [];
    item._xpiNew = true;
    item.deleted = false;
    return item;
  }

  ItemPrototype.clone = function (itemID, options) {
    var src = this;
    var copy = newItemObject(src.itemType);
    var f = fieldsOf(src);
    for (var k in f) copy._fields[k] = f[k];
    copy._tags = (src._tags || []).slice();
    copy._xpiCreators = src.getCreators();
    copy._xpiRelations = src.getRelations();
    if (options && options.includeCollections) copy._xpiCollections = src.getCollections();
    if (src.isNote()) copy._xpiNote = src.getNote();
    if (src.isAttachment()) {
      var a = attachmentState(src);
      copy._xpiAtt = {
        linkMode: a.linkMode,
        contentType: a.contentType,
        path: a.path,
        filename: a.filename,
        hash: a.hash,
        mtime: a.mtime,
      };
    }
    return copy;
  };

  function createItem(item) {
    var fields = {};
    var src = fieldsOf(item);
    Object.keys(src).forEach(function (k) { fields[k] = String(src[k]); });
    var payload = {
      ItemType: item.itemType,
      LibraryID: Number(item.libraryID) || 0,
      Fields: fields,
      Creators: item.getCreators(),
      Tags: (item._tags || []).slice(),
      Collections: item._xpiCollections || [],
      ParentID: Number(item.parentID) || 0,
      Note: item._xpiNote === undefined ? "" : String(item._xpiNote),
      DateAdded: item._xpiDateAdded || "",
    };
    if (item.itemType === "attachment") {
      var a = attachmentState(item);
      payload.Attachment = {
        linkMode: a.linkMode,
        contentType: a.contentType,
        path: a.path,
        filename: a.filename,
        hash: a.hash,
        mtime: a.mtime,
      };
    }
    var id = H.dataCreateItem(JSON.stringify(payload));
    if (!id) return 0;
    item.id = Number(id);
    item._xpiNew = false;
    item._xpiNote = undefined;
    item._changed = {};
    item._tagAdds = {};
    item._tagRemoves = {};
    invalidate(item);
    var saved = H.dataItem(Number(item.id));
    if (saved) {
      item.key = saved.Key;
      item.libraryID = saved.LibraryID;
    }
    notify("add", "item", item.id);
    return item.id;
  }

  function saveDeletedState(item) {
    if (!item.id || !H.dataHas()) {
      item._xpiDeleted = undefined;
      return;
    }
    var want = item._xpiDeleted;
    if (want === undefined) return;
    item._xpiDeleted = undefined;
    var current = Boolean(recValue(item, "Deleted", false));
    if (want === current) return;
    if (want) {
      H.dataTrash(JSON.stringify([Number(item.id)]));
      notify("trash", "item", item.id);
    } else {
      H.dataUntrash(JSON.stringify([Number(item.id)]));
      notify("modify", "item", item.id);
    }
    invalidate(item);
  }

  var origSaveTx = ItemPrototype.saveTx;

  ItemPrototype.saveTx = function (options) {
    var self = this;
    if (self._xpiNew) return Promise.resolve(createItem(self));
    saveAnnotationChanges(self);
    saveDeletedState(self);
    var r = record(self);
    var currentType = r ? String(r.ItemType || "") : "";
    if (currentType && self.itemType && self.itemType !== currentType) {
      H.dataSetType(Number(self.id), self.itemType);
      invalidate(self);
      notify("modify", "item", self.id);
    }
    if (self._xpiParentChanged) {
      H.dataSetParent(Number(self.id), Number(self.parentID) || 0);
      self._xpiParentChanged = false;
      invalidate(self);
      notify("modify", "item", self.id);
    }
    if (self._xpiDateAdded) {
      H.dataSetDateAdded(Number(self.id), String(self._xpiDateAdded));
      self._xpiDateAdded = "";
      invalidate(self);
    }
    pushAttachment(self);
    var saved;
    self._xpiForceNotDeleted = true;
    try {
      saved = origSaveTx.call(self);
    } finally {
      self._xpiForceNotDeleted = false;
    }
    return saved;
  };

  ItemPrototype.save = function (options) {
    return this.saveTx(options);
  };

  ItemPrototype._saveData = function (event) {
    return this.saveTx();
  };

  ItemPrototype.eraseTx = function () {
    var self = this;
    if (!self.id) return Promise.resolve();
    if (H.dataHas()) {
      H.dataErase(JSON.stringify([Number(self.id)]));
      self.deleted = true;
      notify("delete", "item", self.id);
    }
    return Promise.resolve();
  };

  ItemPrototype.erase = function () {
    return this.eraseTx();
  };

  function itemIdList(v) {
    if (!v) return [];
    var arr = Object.prototype.toString.call(v) === "[object Array]" ? v : [v];
    var out = [];
    for (var i = 0; i < arr.length; i++) {
      var x = arr[i];
      var id = typeof x === "number" ? x : Number(x && x.id);
      if (id > 0) out.push(id);
    }
    return out;
  }

  function ZoteroItem(arg) {
    if (typeof arg === "number" || (typeof arg === "string" && /^[0-9]+$/.test(arg))) {
      var existing = getItem(Number(arg));
      if (!existing) throw new Error("item not found: " + arg);
      return existing;
    }
    var type = "document";
    if (typeof arg === "string" && arg) type = arg;
    else if (typeof arg === "number") type = typeOf(arg) || "document";
    return newItemObject(type);
  }
  ZoteroItem.prototype = ItemPrototype;
  Zotero.Item = ZoteroItem;

  var origGetAll = Items.getAll;

  Items.getByLibraryAndKey = function (libraryID, key) {
    if (!H.dataHas()) return false;
    var id = H.dataItemIDByKey(Number(libraryID), String(key));
    return id ? getItem(Number(id)) : false;
  };

  Items.getByLibraryAndKeyAsync = function (libraryID, key) {
    return Promise.resolve(Items.getByLibraryAndKey(libraryID, key));
  };

  Items.getIDFromLibraryAndKey = function (libraryID, key) {
    if (!H.dataHas()) return false;
    var id = H.dataItemIDByKey(Number(libraryID), String(key));
    return id ? Number(id) : false;
  };

  Items.getAll = function (libraryID, onlyTopLevel, includeDeleted) {
    if (!H.dataHas()) return origGetAll.call(Items, libraryID);
    return Promise.resolve(Items.getAllIDs(libraryID, onlyTopLevel, includeDeleted).map(getItem).filter(Boolean));
  };

  Items.getAllIDs = function (libraryID, onlyTopLevel, includeDeleted) {
    if (!H.dataHas()) {
      var out = [];
      if (typeof libraryID === "number") {
        out = H.itemIDs().filter(function (id) {
          var it = getItem(id);
          return it && it.libraryID === libraryID;
        });
      } else {
        out = H.itemIDs();
      }
      return out;
    }
    return (H.dataItemIDs(JSON.stringify({
      LibraryID: Number(libraryID) || 0,
      OnlyTopLevel: Boolean(onlyTopLevel),
      IncludeDeleted: Boolean(includeDeleted),
    })) || []).map(Number);
  };

  Items.loadDataTypes = function () {
    return Promise.resolve(true);
  };
  Items.load = function () {
    return Promise.resolve(true);
  };
  Items.loadAllData = function () {
    return Promise.resolve(true);
  };

  Items.trashTx = function (ids) {
    var list = itemIdList(ids);
    if (!list.length || !H.dataHas()) return Promise.resolve();
    H.dataTrash(JSON.stringify(list));
    list.forEach(function (id) { notify("trash", "item", id); });
    return Promise.resolve();
  };

  Items.erase = function (items) {
    var list = itemIdList(items);
    if (!list.length || !H.dataHas()) return Promise.resolve();
    H.dataErase(JSON.stringify(list));
    list.forEach(function (id) { notify("delete", "item", id); });
    return Promise.resolve();
  };

  Items.eraseTx = function (items) {
    return Items.erase(items);
  };

  Items.merge = function (master, others, options) {
    var masterID = typeof master === "number" ? master : Number(master && master.id);
    var list = itemIdList(others);
    var fields = (options && options.fields) || {};
    if (H.dataHas() && masterID && list.length) {
      H.dataMerge(Number(masterID), JSON.stringify(list), JSON.stringify(fields));
      notify("modify", "item", masterID);
      list.forEach(function (id) { notify("trash", "item", id); });
    }
    return Promise.resolve(masterID);
  };

  Items.moveChildItems = function (from, to) {
    var fromID = typeof from === "number" ? from : Number(from && from.id);
    var toID = typeof to === "number" ? to : Number(to && to.id);
    if (!fromID || !toID || !H.dataHas()) return Promise.resolve();
    H.dataMoveChildren(Number(fromID), Number(toID));
    notify("modify", "item", fromID);
    notify("modify", "item", toID);
    return Promise.resolve();
  };

  var CollectionPrototype = {
    _query: function () {
      return { LibraryID: Number(this.libraryID) || 0, ParentID: Number(this.id) || 0, HasParent: true };
    },
    hasChildCollections: function () {
      if (!this.id || !H.dataHas()) return false;
      return (H.dataCollections(JSON.stringify(this._query())) || []).length > 0;
    },
    hasChildItems: function () {
      if (!this.id || !H.dataHas()) return false;
      return this.getChildItems().length > 0;
    },
    getChildCollections: function () {
      if (!this.id || !H.dataHas()) return [];
      return (H.dataCollections(JSON.stringify(this._query())) || []).map(collectionFromRecord).filter(Boolean);
    },
    getChildItems: function (asIDs, includeDeleted) {
      if (!this.id || !H.dataHas()) return [];
      var ids = H.dataCollectionItems(JSON.stringify({
        CollectionID: Number(this.id),
        Recursive: false,
        TopLevel: true,
        IncludeDeleted: Boolean(includeDeleted),
      })) || [];
      ids = ids.map(Number);
      return asIDs === false ? ids.map(getItem).filter(Boolean) : ids;
    },
    getDescendents: function (asIDs) {
      if (!this.id || !H.dataHas()) return [];
      var ids = H.dataCollectionItems(JSON.stringify({
        CollectionID: Number(this.id),
        Recursive: true,
        TopLevel: false,
        IncludeDeleted: false,
      })) || [];
      ids = ids.map(Number);
      return asIDs === false ? ids.map(getItem).filter(Boolean) : ids;
    },
    addItem: function (id) {
      return this.addItems([id]);
    },
    addItems: function (ids) {
      var list = itemIdList(ids);
      if (!this.id || !list.length || !H.dataHas()) return false;
      H.dataAddToCollection(Number(this.id), JSON.stringify(list));
      list.forEach(function (id) { notify("modify", "item", id); });
      return true;
    },
    removeItem: function (id) {
      return this.removeItems([id]);
    },
    removeItems: function (ids) {
      var list = itemIdList(ids);
      if (!this.id || !list.length || !H.dataHas()) return false;
      H.dataRemoveFromCollection(Number(this.id), JSON.stringify(list));
      list.forEach(function (id) { notify("modify", "item", id); });
      return true;
    },
    hasItem: function (id) {
      if (!this.id || !H.dataHas()) return false;
      var ids = H.dataCollectionItems(JSON.stringify({
        CollectionID: Number(this.id),
        Recursive: false,
        TopLevel: false,
        IncludeDeleted: false,
      })) || [];
      return ids.map(Number).indexOf(Number(id)) >= 0;
    },
    saveTx: function () {
      var self = this;
      if (self._xpiNew) {
        var rec = H.dataCreateCollection(JSON.stringify({
          Name: self.name,
          LibraryID: Number(self.libraryID) || 0,
          ParentID: Number(self.parentID) || 0,
        }));
        if (!rec) throw new Error("无法创建分类");
        self.id = Number(rec.ID);
        self.key = rec.Key;
        self.libraryID = Number(rec.LibraryID);
        self.parentID = Number(rec.ParentID) || 0;
        self.parentKey = rec.ParentKey || "";
        self._xpiNew = false;
        notify("add", "collection", self.id);
        return Promise.resolve(self.id);
      }
      H.dataUpdateCollection(Number(self.id), JSON.stringify({
        Name: self.name,
        ParentID: Number(self.parentID) || 0,
      }));
      notify("modify", "collection", self.id);
      return Promise.resolve(self.id);
    },
    save: function () {
      return this.saveTx();
    },
    eraseTx: function () {
      if (!this.id || !H.dataHas()) return Promise.resolve();
      H.dataEraseCollection(Number(this.id));
      notify("delete", "collection", this.id);
      return Promise.resolve();
    },
    erase: function () {
      return this.eraseTx();
    },
    toJSON: function () {
      return {
        key: this.key,
        version: Number(this.version) || 0,
        name: this.name,
        parentCollection: this.parentKey || false,
        libraryID: Number(this.libraryID),
      };
    },
  };
  function newCollectionObject() {
    var c = Object.create(CollectionPrototype);
    c.id = 0;
    c.key = "";
    c.name = "";
    c.libraryID = userLibraryID();
    c.parentID = 0;
    c.parentKey = "";
    c.version = 0;
    c.deleted = false;
    c._xpiNew = true;
    return c;
  }

  function ZoteroCollection(options) {
    if (options && options.id) {
      var existing = Collections.get(Number(options.id));
      if (existing) return existing;
    }
    var c = newCollectionObject();
    if (options) {
      if (options.name !== undefined) c.name = String(options.name);
      if (options.libraryID !== undefined) c.libraryID = Number(options.libraryID);
      if (options.parentID !== undefined) c.parentID = Number(options.parentID);
    }
    return c;
  }
  ZoteroCollection.prototype = CollectionPrototype;

  var Collections = track("Zotero.Collections", {
    get: function (ids) {
      if (Object.prototype.toString.call(ids) === "[object Array]")
        return ids.map(function (id) { return Collections.get(id); }).filter(Boolean);
      if (!H.dataHas()) return false;
      return collectionFromRecord(H.dataCollection(Number(ids)));
    },
    getAsync: function (ids) {
      return Promise.resolve(Collections.get(ids));
    },
    getByLibrary: function (libraryID) {
      if (!H.dataHas()) return [];
      return (H.dataCollections(JSON.stringify({ LibraryID: Number(libraryID) || 0, HasParent: false })) || [])
        .map(collectionFromRecord).filter(Boolean);
    },
    getByParent: function (parentID, libraryID) {
      if (!H.dataHas()) return [];
      return (H.dataCollections(JSON.stringify({
        LibraryID: Number(libraryID) || 0,
        ParentID: Number(parentID) || 0,
        HasParent: true,
      })) || []).map(collectionFromRecord).filter(Boolean);
    },
    getByLibraryAndKey: function (libraryID, key) {
      if (!H.dataHas()) return false;
      var list = H.dataCollections(JSON.stringify({
        LibraryID: Number(libraryID) || 0,
        Key: String(key),
        HasParent: false,
      })) || [];
      return list.length ? collectionFromRecord(list[0]) : false;
    },
    getByLibraryAndKeyAsync: function (libraryID, key) {
      return Promise.resolve(Collections.getByLibraryAndKey(libraryID, key));
    },
    getLoaded: function (libraryID) {
      return Collections.getByLibrary(libraryID === undefined ? 0 : libraryID);
    },
  });

  function collectionFromRecord(r) {
    if (!r) return false;
    var c = Object.create(CollectionPrototype);
    c.id = Number(r.ID);
    c.key = r.Key || "";
    c.name = r.Name || "";
    c.libraryID = Number(r.LibraryID);
    c.parentID = Number(r.ParentID) || 0;
    c.parentKey = r.ParentKey || "";
    c.version = Number(r.Version) || 0;
    c.deleted = false;
    return c;
  }

  Zotero.Collection = ZoteroCollection;
  Zotero.Collections = Collections;

  var libraryCache = null;
  function libraryRecords() {
    if (libraryCache === null) {
      libraryCache = H.dataHas() ? (H.dataLibraries() || []) : [];
    }
    return libraryCache;
  }

  function libraryFromRecord(r) {
    var rec = r;
    return {
      libraryID: Number(rec.ID),
      id: Number(rec.ID),
      name: rec.Name || "",
      type: rec.Type || "user",
      libraryType: rec.Type || "user",
      version: 0,
      editable: Boolean(rec.Editable),
      filesEditable: Boolean(rec.FilesEditable),
      deleted: false,
      isEditable: function () { return Boolean(rec.Editable); },
      isFilesEditable: function () { return Boolean(rec.FilesEditable); },
      hasTrash: function () { return (rec.Type || "user") === "user"; },
      getID: function () { return Number(rec.ID); },
      getName: function () { return rec.Name || ""; },
    };
  }

  function userLibraryID() {
    var list = libraryRecords();
    for (var i = 0; i < list.length; i++) {
      if ((list[i].Type || "user") === "user") return Number(list[i].ID);
    }
    return Number(Libraries.userLibraryID) || 1;
  }

  function libraryRecord(id) {
    var list = libraryRecords();
    for (var i = 0; i < list.length; i++) {
      if (Number(list[i].ID) === Number(id)) return list[i];
    }
    return null;
  }

  Libraries.userLibraryID = userLibraryID();

  Libraries.get = function (id) {
    if (!H.dataHas()) {
      if (Number(id) !== Number(Libraries.userLibraryID)) return false;
      return libraryFromRecord({ ID: Libraries.userLibraryID, Type: "user", Name: "My Library", Editable: true, FilesEditable: true });
    }
    var rec = libraryRecord(id);
    return rec ? libraryFromRecord(rec) : false;
  };

  Libraries.getAll = function () {
    if (!H.dataHas()) return [Libraries.get(Libraries.userLibraryID)];
    return libraryRecords().map(libraryFromRecord);
  };

  Libraries.exists = function (id) {
    if (!H.dataHas()) return Number(id) === Number(Libraries.userLibraryID);
    return Boolean(libraryRecord(id));
  };

  Libraries.getName = function (id) {
    if (!H.dataHas()) return "My Library";
    var rec = libraryRecord(id);
    return rec ? rec.Name || "" : false;
  };

  Libraries.getType = function (id) {
    if (!H.dataHas()) return "user";
    var rec = libraryRecord(id);
    return rec ? rec.Type || "user" : false;
  };

  Libraries.isEditable = function (id) {
    var rec = H.dataHas() ? libraryRecord(id) : null;
    return rec ? Boolean(rec.Editable) : Number(id) === Number(Libraries.userLibraryID);
  };

  Libraries.isFilesEditable = function (id) {
    var rec = H.dataHas() ? libraryRecord(id) : null;
    return rec ? Boolean(rec.FilesEditable) : Number(id) === Number(Libraries.userLibraryID);
  };

  Libraries.hasTrash = function (id) {
    return Libraries.getType(id) !== "group";
  };

  function fileObject(path) {
    var value = String(path || "");
    return {
      path: value,
      leafName: baseName(value),
      exists: function () { return false; },
      isDirectory: function () { return true; },
      isFile: function () { return false; },
      isReadable: function () { return true; },
      isWritable: function () { return true; },
      normalize: noop,
      clone: function () { return fileObject(value); },
    };
  }

  function optionPath(value) {
    if (!value) return "";
    if (typeof value === "string") return value;
    if (value.path) return String(value.path);
    return String(value);
  }

  function importAttachment(options, link, url) {
    var opts = options || {};
    var parentID = Number(opts.parentItemID) || 0;
    var payload = {
      Path: url ? "" : optionPath(opts.file),
      URL: url ? String(opts.url || opts.file || "") : "",
      ParentID: parentID,
      Collections: parentID ? [] : idsOf(opts.collections),
      LibraryID: Number(opts.libraryID) || 0,
      Title: opts.title ? String(opts.title) : "",
      ContentType: opts.contentType ? String(opts.contentType) : "",
      Link: Boolean(link),
    };
    var rec = null;
    if (url) rec = H.dataLinkURL(JSON.stringify(payload));
    else if (link) rec = H.dataLinkAttachment(JSON.stringify(payload));
    else rec = H.dataImportAttachment(JSON.stringify(payload));
    if (!rec) return false;
    notify("add", "item", rec.ID);
    return getItem(Number(rec.ID));
  }

  var Attachments = track("Zotero.Attachments", {
    LINK_MODE_IMPORTED_FILE: 0,
    LINK_MODE_IMPORTED_URL: 1,
    LINK_MODE_LINKED_FILE: 2,
    LINK_MODE_LINKED_URL: 3,
    LINK_MODE_EMBEDDED_IMAGE: 4,
    importFromFile: function (options) {
      if (!H.dataHas()) return Promise.resolve(false);
      return Promise.resolve(importAttachment(options, false, false));
    },
    linkFromFile: function (options) {
      if (!H.dataHas()) return Promise.resolve(false);
      return Promise.resolve(importAttachment(options, true, false));
    },
    linkFromURL: function (options) {
      if (!H.dataHas()) return Promise.resolve(false);
      return Promise.resolve(importAttachment(options, false, true));
    },
    getStorageDirectory: function (libraryID) {
      return fileObject(H.dataStorageDir(Number(libraryID) || 0));
    },
    getStorageDirectoryByLibraryAndKey: function (libraryID, key) {
      return fileObject(H.dataStorageDirByKey(Number(libraryID) || 0, String(key || "")));
    },
    getTotalFileSize: function () {
      return Number(H.dataTotalFileSize()) || 0;
    },
    getFileBaseNameFromItem: function (item, options) {
      var id = typeof item === "number" ? item : Number(item && item.id);
      if (!id || !H.dataHas()) return "";
      var preferred = options && options.attachmentTitle ? String(options.attachmentTitle) : "";
      return String(H.dataFileBaseName(Number(id), preferred) || "");
    },
    getRenamedFileBaseNameIfAllowedType: function (item, file, attachment) {
      var target = attachment || item;
      var title = target && target.getField ? target.getField("title") : "";
      return this.getFileBaseNameFromItem(item, { attachmentTitle: title });
    },
    contentTypeFromFile: function (path) {
      return String(H.dataContentType(optionPath(path)) || "");
    },
    shouldAutoRenameFile: function () {
      return Boolean(Zotero.Prefs.get("attachmentRenameFormatString"));
    },
    convertLinkedFileToStoredFile: function (item, options) {
      var id = typeof item === "number" ? item : Number(item && item.id);
      if (!id || !H.dataHas()) return Promise.resolve(false);
      H.dataConvertLinked(Number(id));
      notify("modify", "item", id);
      return Promise.resolve(true);
    },
  });

  Zotero.Attachments = Attachments;

  var Relations = track("Zotero.Relations", {
    linkedObjectPredicate: "owl:sameAs",
    replacedItemPredicate: "dc:replaces",
    relatedItemPredicate: "dc:relation",
    getByPredicateAndObject: function (objectType, predicate, object) {
      if (!H.dataHas()) return [];
      var ids = H.dataRelationSubjects(String(predicate), String(object)) || [];
      return ids.map(Number).map(getItem).filter(Boolean);
    },
    getByObject: function (objectType, object) {
      if (!H.dataHas()) return [];
      var refs = H.dataRelationRefs(String(object)) || [];
      var out = [];
      for (var i = 0; i < refs.length; i++) {
        var subject = getItem(Number(refs[i].Subject));
        if (!subject) continue;
        out.push({ subject: subject, predicate: refs[i].Predicate, object: String(object) });
      }
      return out;
    },
    getBySubject: function (objectType, subject) {
      var item = typeof subject === "number" ? getItem(subject) : subject;
      if (!item) return [];
      var rel = item.getRelations();
      var out = [];
      Object.keys(rel).forEach(function (predicate) {
        rel[predicate].forEach(function (object) {
          out.push({ subject: item, predicate: predicate, object: object });
        });
      });
      return out;
    },
    copyObjectSubjectRelations: function (fromObject, toObject) {
      if (!H.dataHas() || !fromObject || !toObject) return Promise.resolve();
      var toURI = String(H.dataItemURI(Number(toObject.id)) || "");
      var fromURI = String(H.dataItemURI(Number(fromObject.id)) || "");
      if (!toURI || !fromURI) return Promise.resolve();
      var refs = Relations.getByObject("item", fromURI);
      refs.forEach(function (ref) {
        if (ref.subject && ref.subject.isEditable && ref.subject.isEditable()) {
          ref.subject.addRelation(ref.predicate, toURI);
        }
      });
      return Promise.resolve();
    },
  });

  Zotero.Relations = Relations;

  Zotero.URI = track("Zotero.URI", {
    getItemURI: function (item) {
      var id = typeof item === "number" ? item : Number(item && item.id);
      if (!id || !H.dataHas()) return "";
      return String(H.dataItemURI(Number(id)) || "");
    },
  });

  var ItemTypes = track("Zotero.ItemTypes", {
    getID: function (name) {
      return typeID[String(name)] || false;
    },
    getName: function (id) {
      return typeName[Number(id)] || false;
    },
    getLocalizedString: function (id) {
      var name = typeName[Number(id)];
      return name ? typeLocalized[name] || name : "";
    },
    getTypes: function () {
      return (S.Types || []).map(function (t) { return t.id; });
    },
    getTypeFields: function (id) {
      return (typeFieldIDs[Number(id)] || []).slice();
    },
    getPrimaryTypeForItemType: function (id) {
      return Number(id) || false;
    },
    isValidForType: function (typeIDValue) {
      return typeName[Number(typeIDValue)] !== undefined;
    },
  });

  var ItemFields = track("Zotero.ItemFields", {
    getID: function (name) {
      return fieldID[String(name)] || false;
    },
    getName: function (id) {
      return fieldName[Number(id)] || false;
    },
    getLocalizedString: function (field) {
      var name = typeof field === "number" || /^[0-9]+$/.test(String(field)) ? fieldName[Number(field)] : String(field);
      if (!name) return "";
      return fieldLocalized[name] || name;
    },
    getTypes: function () {
      return (S.Fields || []).map(function (f) { return f.id; });
    },
    getAll: function () {
      return (S.Fields || []).map(function (f) { return { id: f.id, name: f.name }; });
    },
    isValidForType: function (fieldIDValue, typeIDValue) {
      var name = fieldName[Number(fieldIDValue)];
      if (!name) return false;
      return validFieldForType(name, Number(typeIDValue));
    },
    getBaseIDFromTypeAndField: function (typeIDValue, fieldIDValue) {
      var name = fieldName[Number(fieldIDValue)];
      if (!name) return false;
      var base = fieldBase[name];
      if (!base) return false;
      return fieldID[base] || false;
    },
    getFieldIDFromTypeAndBase: function (typeIDValue, base) {
      var mapped = fieldForBase(Number(typeIDValue), String(base));
      if (!mapped) return false;
      return fieldID[mapped] || false;
    },
    getTypeFieldsFromBase: function (base, includeBaseMapped) {
      var name = String(base);
      var out = [];
      if (includeBaseMapped && fieldID[name]) out.push(fieldID[name]);
      (baseGroups[name] || []).forEach(function (field) {
        if (fieldID[field]) out.push(fieldID[field]);
      });
      return out;
    },
    getPrimaryTypeForItemType: function (id) {
      return Number(id) || false;
    },
  });

  var CreatorTypes = track("Zotero.CreatorTypes", {
    getID: function (name) {
      return ctID[String(name)] || false;
    },
    getName: function (id) {
      return ctName[Number(id)] || false;
    },
    getLocalizedString: function (type) {
      var name = typeof type === "number" || /^[0-9]+$/.test(String(type)) ? ctName[Number(type)] : String(type);
      if (!name) return "";
      return ctLocalized[name] || name;
    },
    getTypes: function () {
      return (S.CreatorTypes || []).map(function (c) { return c.id; });
    },
    getTypesForItemType: function (typeIDValue) {
      var ids = typeCreatorTypeIDs[Number(typeIDValue)] || [];
      var out = [];
      ids.forEach(function (id) {
        if (ctName[id]) out.push({ id: id, name: ctName[id] });
      });
      return out;
    },
    getPrimaryIDForType: function (typeIDValue) {
      return typePrimaryCT[Number(typeIDValue)] || false;
    },
    isValidForItemType: function (creatorTypeID, typeIDValue) {
      var ids = typeCreatorTypeIDs[Number(typeIDValue)] || [];
      return ids.indexOf(Number(creatorTypeID)) >= 0;
    },
  });

  var Tags = track("Zotero.Tags", {
    getAll: function (libraryID) {
      if (!H.dataHas()) return [];
      var list = (H.dataTagNames(Number(libraryID) || 0) || []).map(String);
      list.sort(function (a, b) { return a.toLowerCase() < b.toLowerCase() ? -1 : a.toLowerCase() > b.toLowerCase() ? 1 : 0; });
      return list;
    },
    getAsync: function (libraryID) {
      return Promise.resolve(Tags.getAll(libraryID));
    },
    getID: function (name) {
      return String(name);
    },
    getName: function (id) {
      return String(id);
    },
    rename: function (oldName, newName, libraryID) {
      if (!H.dataHas()) return Promise.resolve(false);
      H.dataRenameTag(String(oldName), String(newName), Number(libraryID) || 0);
      notify("modify", "tag", oldName);
      return Promise.resolve(true);
    },
    removeFromLibrary: function (name, libraryID) {
      if (!H.dataHas()) return Promise.resolve(false);
      H.dataDeleteTags(JSON.stringify([String(name)]), Number(libraryID) || 0);
      notify("delete", "tag", name);
      return Promise.resolve(true);
    },
    getColor: function (name) {
      var list = H.dataTagColors() || [];
      for (var i = 0; i < list.length; i++) {
        if (list[i].name === String(name)) return list[i].color;
      }
      return false;
    },
    getTagColor: function (name) {
      return Tags.getColor(name);
    },
    getColors: function () {
      return (H.dataTagColors() || []).map(function (c) { return { name: c.name, color: c.color }; });
    },
  });

  function Search(options) {
    this.libraryID = options && options.libraryID ? Number(options.libraryID) : userLibraryID();
    this._conditions = [];
  }
  Search.prototype.addCondition = function (condition, operator, value) {
    this._conditions.push({
      Field: String(condition == null ? "" : condition),
      Operator: String(operator == null ? "" : operator),
      Value: value == null ? "" : String(value),
    });
    return true;
  };
  Search.prototype.search = function () {
    if (!H.dataHas()) return Promise.resolve([]);
    var ids = H.dataSearch(JSON.stringify({
      LibraryID: Number(this.libraryID) || 0,
      Conditions: this._conditions,
    })) || [];
    return Promise.resolve(ids.map(Number));
  };

  Zotero.ItemTypes = ItemTypes;
  Zotero.ItemFields = ItemFields;
  Zotero.CreatorTypes = CreatorTypes;
  Zotero.Tags = Tags;
  Zotero.Search = Search;
})();
