(function () {
  var X = __xpiInternals;
  var H = X.H;

  var SEP = H.pathSep();

  function mapErr(e) {
    if (!e) return e;
    var msg = e.message === undefined ? String(e) : String(e.message);
    var i = msg.indexOf("|");
    if (i > 0) {
      var name = msg.slice(0, i);
      if (/^[A-Za-z0-9_]*(Error|Exception)$/.test(name) || name.indexOf("NS_ERROR_") === 0) {
        var err = new Error(msg.slice(i + 1));
        err.name = name;
        return err;
      }
    }
    return e;
  }

  function sync(fn) {
    return function () {
      try {
        return fn.apply(null, arguments);
      } catch (e) {
        throw mapErr(e);
      }
    };
  }

  function spoof(pr) {
    return new Promise(function (resolve, reject) {
      Promise.resolve(pr).then(resolve, function (e) {
        reject(mapErr(e));
      });
    });
  }

  function pathOf(file) {
    if (file === null || file === undefined) return "";
    if (typeof file === "string") return file;
    if (file.path !== undefined && file.path !== null) return String(file.path);
    return String(file);
  }

  function utf8Encode(text) {
    var s = String(text);
    var bytes = [];
    for (var i = 0; i < s.length; i++) {
      var c = s.charCodeAt(i);
      if (c >= 0xd800 && c <= 0xdbff && i + 1 < s.length) {
        var d = s.charCodeAt(i + 1);
        if (d >= 0xdc00 && d <= 0xdfff) {
          c = 0x10000 + ((c - 0xd800) << 10) + (d - 0xdc00);
          i++;
        }
      }
      if (c < 0x80) {
        bytes.push(c);
      } else if (c < 0x800) {
        bytes.push(0xc0 | (c >> 6), 0x80 | (c & 63));
      } else if (c < 0x10000) {
        bytes.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
      } else {
        bytes.push(0xf0 | (c >> 18), 0x80 | ((c >> 12) & 63), 0x80 | ((c >> 6) & 63), 0x80 | (c & 63));
      }
    }
    return new Uint8Array(bytes);
  }

  function binaryStringFromBytes(bytes) {
    var out = "";
    var chunk = 8192;
    for (var i = 0; i < bytes.length; i += chunk) {
      var slice = Array.prototype.slice.call(bytes.subarray(i, i + chunk));
      out += String.fromCharCode.apply(null, slice);
    }
    return out;
  }

  function bytesFromBinaryString(s) {
    var text = String(s);
    var out = new Uint8Array(text.length);
    for (var i = 0; i < text.length; i++) out[i] = text.charCodeAt(i) & 0xff;
    return out;
  }

  function toUint8(data) {
    if (data === null || data === undefined) return new Uint8Array(0);
    if (data instanceof Uint8Array) return data;
    if (data instanceof ArrayBuffer) return new Uint8Array(data);
    if (ArrayBuffer.isView && ArrayBuffer.isView(data)) {
      return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
    }
    if (typeof data === "string") return utf8Encode(data);
    if (typeof data.length === "number") {
      var out = new Uint8Array(data.length);
      for (var i = 0; i < data.length; i++) out[i] = Number(data[i]) & 0xff;
      return out;
    }
    return new Uint8Array(0);
  }

  function toBuffer(bytes) {
    if (bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength) return bytes.buffer;
    return new Uint8Array(bytes).buffer;
  }

  function contentsToBytes(contents) {
    if (typeof contents === "string") return utf8Encode(contents);
    return toUint8(contents);
  }

  function statOf(path) {
    try {
      return H.fsStat(String(path));
    } catch (e) {
      return null;
    }
  }

  function readSync(path) {
    try {
      return new Uint8Array(H.fsRead(String(path)));
    } catch (e) {
      throw mapErr(e);
    }
  }

  function writeSync(path, bytes, append) {
    var mode = append ? "appendOrCreate" : "overwrite";
    try {
      H.ioWriteSync(String(path), toBuffer(toUint8(bytes)), mode, false, "");
    } catch (e) {
      throw mapErr(e);
    }
  }

  function makeEntries(dir) {
    var list = null;
    var index = 0;
    function load() {
      if (list === null) {
        try {
          list = H.fsList(String(dir));
        } catch (e) {
          throw mapErr(e);
        }
      }
      return list;
    }
    var it = {
      hasMoreElements: function () {
        return index < load().length;
      },
      getNext: function () {
        var l = load();
        if (index >= l.length) throw new Error("NS_ERROR_FAILURE: 目录已遍历完");
        return makeFile(l[index++]);
      },
      next: function () {
        var l = load();
        if (index >= l.length) return null;
        var entry = l[index++];
        return { name: H.pathFilename(entry), path: entry };
      },
      close: function () {
        list = [];
        index = 0;
      },
    };
    it[Symbol.iterator] = function () {
      var l = load();
      var i = 0;
      return {
        next: function () {
          if (i >= l.length) return { value: undefined, done: true };
          return { value: makeFile(l[i++]), done: false };
        },
      };
    };
    return it;
  }

  function makeFile(path) {
    var self = {};
    var current = path === undefined || path === null ? "" : String(path);

    Object.defineProperty(self, "path", {
      enumerable: true,
      get: function () {
        return current;
      },
    });

    Object.defineProperty(self, "leafName", {
      enumerable: true,
      get: function () {
        return H.pathFilename(current);
      },
      set: function (v) {
        current = H.pathJoin([H.pathParent(current, 1), String(v)]);
      },
    });

    Object.defineProperty(self, "parent", {
      enumerable: true,
      get: function () {
        return makeFile(H.pathParent(current, 1));
      },
    });

    Object.defineProperty(self, "fileSize", {
      enumerable: true,
      get: function () {
        var s = statOf(current);
        return s ? Number(s.size) : 0;
      },
    });

    Object.defineProperty(self, "lastModifiedTime", {
      enumerable: true,
      get: function () {
        var s = statOf(current);
        return s ? Number(s.lastModified) : 0;
      },
    });

    Object.defineProperty(self, "permissions", {
      enumerable: true,
      get: function () {
        var s = statOf(current);
        return s ? Number(s.permissions) : 0;
      },
    });

    Object.defineProperty(self, "target", {
      enumerable: true,
      get: function () {
        try {
          return H.fsTarget(current);
        } catch (e) {
          return null;
        }
      },
    });

    Object.defineProperty(self, "directoryEntries", {
      enumerable: true,
      get: function () {
        return makeEntries(current);
      },
    });

    self.initWithPath = function (v) {
      current = String(v);
      return self;
    };
    self.initWithFile = function (other) {
      current = pathOf(other);
      return self;
    };
    self.clone = function () {
      return makeFile(current);
    };
    self.append = function (rel) {
      current = H.pathJoin([current, String(rel)]);
      return self;
    };
    self.appendRelativePath = self.append;
    self.exists = function () {
      return !!statOf(current);
    };
    self.isDirectory = function () {
      var s = statOf(current);
      return !!s && s.type === "directory";
    };
    self.isFile = function () {
      var s = statOf(current);
      return !!s && s.type === "regular";
    };
    self.isHidden = function () {
      var s = statOf(current);
      return !!s && !!s.hidden;
    };
    self.isSymlink = function () {
      var s = statOf(current);
      return !!s && !!s.symlink;
    };
    self.isSpecial = function () {
      var s = statOf(current);
      return !!s && !!s.special;
    };
    self.isWritable = function () {
      var s = statOf(current);
      return !!s && !!s.writable;
    };
    self.isReadable = function () {
      return !!statOf(current);
    };
    self.isExecutable = function () {
      return !!statOf(current);
    };
    self.normalize = function () {
      current = H.pathNormalize(current);
      return self;
    };
    self.create = sync(function (type, mode) {
      H.fsCreate(current, Number(type) || 0, Number(mode) || 0);
    });
    self.createUnique = sync(function (type, permissions) {
      var dir = H.pathParent(current, 1);
      var name = H.pathFilename(current);
      var ext = "";
      var i = name.lastIndexOf(".");
      if (i > 0) ext = name.slice(i);
      var base = ext ? name.slice(0, name.length - ext.length) : name;
      for (var n = 0; n < 10000; n++) {
        var target = n === 0 ? current : H.pathJoin([dir, base + "-" + n + ext]);
        try {
          H.fsCreate(target, Number(type) || 0, Number(permissions) || 0);
        } catch (e) {
          var err = mapErr(e);
          var errName = String(err.name || "");
          var taken =
            errName === "NS_ERROR_FILE_ALREADY_EXISTS" ||
            errName === "NoModificationAllowedError" ||
            /exist/i.test(String(err.message || ""));
          if (taken) continue;
          throw err;
        }
        current = target;
        return;
      }
      throw new Error("createUnique 尝试 10000 次仍失败：" + current);
    });
    self.remove = sync(function (recursive) {
      H.fsRemove(current, !!recursive);
    });
    self.moveTo = sync(function (dir, newName) {
      var target = H.pathJoin([pathOf(dir), newName === undefined ? H.pathFilename(current) : String(newName)]);
      H.fsMove(current, target, true);
      current = target;
    });
    self.moveToFollowingLinks = self.moveTo;
    self.copyTo = sync(function (dir, newName) {
      var target = H.pathJoin([pathOf(dir), newName === undefined ? H.pathFilename(current) : String(newName)]);
      H.fsCopy(current, target, false, true);
    });
    self.copyToFollowingLinks = self.copyTo;
    self.reveal = function () {
      H.reveal(current);
    };
    self.launch = sync(function () {
      H.fsLaunch(current);
    });
    self.QueryInterface = function () {
      return self;
    };
    self.toString = function () {
      return current;
    };

    return self;
  }

  var PathUtils = {
    join: function () {
      var parts = [];
      for (var i = 0; i < arguments.length; i++) parts.push(String(arguments[i]));
      return H.pathJoin(parts);
    },
    joinRelative: sync(H.pathJoinRelative),
    parent: function (p, depth) {
      return H.pathParent(String(p), depth === undefined ? 1 : Number(depth));
    },
    filename: function (p) {
      return H.pathFilename(String(p));
    },
    normalize: function (p) {
      return H.pathNormalize(String(p));
    },
    isAbsolute: function (p) {
      return H.pathIsAbsolute(String(p));
    },
    split: function (p) {
      return H.pathSplit(String(p));
    },
    splitRelative: sync(H.pathSplitRelative),
    toRelativePath: sync(H.pathToRelative),
    toFileURI: function (p) {
      return H.pathToFileURI(String(p));
    },
    fromFileURI: sync(H.pathFromFileURI),
    getProfileDir: function () {
      return Promise.resolve(H.dirPath("profile"));
    },
    getLocalProfileDir: function () {
      return Promise.resolve(H.dirPath("localProfile"));
    },
    getTempDir: function () {
      return Promise.resolve(H.dirPath("temp"));
    },
  };

  Object.defineProperty(PathUtils, "profileDir", {
    enumerable: true,
    get: function () {
      return H.dirPath("profile");
    },
  });
  Object.defineProperty(PathUtils, "localProfileDir", {
    enumerable: true,
    get: function () {
      return H.dirPath("localProfile");
    },
  });
  Object.defineProperty(PathUtils, "tempDir", {
    enumerable: true,
    get: function () {
      return H.dirPath("temp");
    },
  });
  Object.defineProperty(PathUtils, "homeDir", {
    enumerable: true,
    get: function () {
      return H.dirPath("home");
    },
  });
  Object.defineProperty(PathUtils, "xulLibraryPath", {
    enumerable: true,
    get: function () {
      return H.dirPath("lib");
    },
  });

  function writeMode(options) {
    var mode = options.mode;
    if (mode === undefined || mode === null || mode === "") return "overwrite";
    return String(mode);
  }

  function writeOptions(options) {
    options = options || {};
    return {
      mode: writeMode(options),
      noOverwrite: !!options.noOverwrite || options.overwrite === false,
      tmpPath: options.tmpPath ? String(options.tmpPath) : "",
    };
  }

  var IOUtils = {
    read: function (path, options) {
      options = options || {};
      var maxBytes = options.maxBytes === undefined ? -1 : Number(options.maxBytes);
      var offset = options.offset === undefined ? 0 : Number(options.offset);
      return spoof(H.ioRead(String(pathOf(path)), maxBytes, offset)).then(function (buf) {
        return new Uint8Array(buf);
      });
    },
    readUTF8: function (path, options) {
      options = options || {};
      var maxBytes = options.maxBytes === undefined ? -1 : Number(options.maxBytes);
      var offset = options.offset === undefined ? 0 : Number(options.offset);
      return spoof(H.ioReadUTF8(String(pathOf(path)), maxBytes, offset));
    },
    readJSON: function (path) {
      return IOUtils.readUTF8(path).then(function (text) {
        return JSON.parse(text);
      });
    },
    write: function (path, data, options) {
      var o = writeOptions(options);
      return spoof(H.ioWrite(String(pathOf(path)), toBuffer(toUint8(data)), o.mode, o.noOverwrite, o.tmpPath)).then(
        function () {}
      );
    },
    writeUTF8: function (path, text, options) {
      var o = writeOptions(options);
      return spoof(H.ioWriteUTF8(String(pathOf(path)), String(text), o.mode, o.noOverwrite, o.tmpPath)).then(
        function () {}
      );
    },
    writeJSON: function (path, value, options) {
      options = options || {};
      var indent = options.indent === undefined ? 2 : options.indent;
      var text = indent === null || indent === undefined ? JSON.stringify(value) : JSON.stringify(value, null, indent);
      return IOUtils.writeUTF8(path, text, options);
    },
    exists: function (path) {
      return spoof(H.ioExists(String(pathOf(path))));
    },
    stat: function (path) {
      return spoof(H.ioStat(String(pathOf(path)))).then(function (s) {
        var out = {
          path: String(s.path),
          size: Number(s.size),
          type: String(s.type),
          lastModified: Number(s.lastModified),
          creationTime: Number(s.creationTime),
          permissions: Number(s.permissions),
          isDir: String(s.type) === "directory",
        };
        return out;
      });
    },
    remove: function (path, options) {
      options = options || {};
      return spoof(
        H.ioRemove(String(pathOf(path)), options.ignoreAbsent !== false, !!options.recursive)
      ).then(function () {});
    },
    makeDirectory: function (path, options) {
      options = options || {};
      return spoof(
        H.ioMakeDir(String(pathOf(path)), options.ignoreExisting !== false, options.createAncestors !== false)
      ).then(function () {});
    },
    move: function (from, to, options) {
      options = options || {};
      return spoof(H.ioMove(String(pathOf(from)), String(pathOf(to)), !!options.noOverwrite)).then(
        function () {}
      );
    },
    copy: function (from, to, options) {
      options = options || {};
      return spoof(
        H.ioCopy(String(pathOf(from)), String(pathOf(to)), !!options.recursive, !!options.noOverwrite)
      ).then(function () {});
    },
    getChildren: function (path) {
      return spoof(H.ioChildren(String(pathOf(path))));
    },
    setPermissions: function (path, permissions) {
      return spoof(H.ioSetPermissions(String(pathOf(path)), Number(permissions))).then(function () {});
    },
    setModificationTime: function (path, ms) {
      return spoof(H.ioSetModificationTime(String(pathOf(path)), Math.round(Number(ms)))).then(
        function () {}
      );
    },
    getFile: function (path) {
      var p = String(pathOf(path));
      return spoof(H.ioExists(p)).then(function (ok) {
        if (!ok) {
          var err = new Error(p);
          err.name = "NotFoundError";
          throw err;
        }
        return makeFile(p);
      });
    },
    createUniqueFile: function (parent, prefix, suffix, permissions) {
      return spoof(
        H.ioCreateUniqueFile(
          String(pathOf(parent)),
          prefix === undefined ? "" : String(prefix),
          suffix === undefined ? "" : String(suffix),
          permissions === undefined ? 420 : Number(permissions)
        )
      ).then(makeFile);
    },
    createUniqueDirectory: function (parent, prefix, permissions) {
      return spoof(
        H.ioCreateUniqueDir(
          String(pathOf(parent)),
          prefix === undefined ? "" : String(prefix),
          permissions === undefined ? 493 : Number(permissions)
        )
      ).then(makeFile);
    },
  };

  var OSPath = {
    sep: SEP,
    join: PathUtils.join,
    normalize: PathUtils.normalize,
    dirname: function (p) {
      return H.pathParent(String(p), 1);
    },
    basename: function (p, ext) {
      var base = H.pathFilename(String(p));
      if (ext && base.length > ext.length && base.slice(base.length - ext.length) === String(ext)) {
        base = base.slice(0, base.length - String(ext).length);
      }
      return base;
    },
    toFileURI: PathUtils.toFileURI,
    fromFileURI: PathUtils.fromFileURI,
    split: function (p) {
      return H.pathSplit(String(p));
    },
  };

  function DirectoryIterator(path) {
    var dir = String(pathOf(path));
    var list = null;
    var index = 0;
    var self = this;

    function load() {
      if (list === null) list = H.fsList(dir);
      return list;
    }

    self.next = function () {
      var l = load();
      if (index >= l.length) return null;
      var entry = l[index++];
      return { name: H.pathFilename(entry), path: entry };
    };
    self.forEach = function (cb) {
      return new Promise(function (resolve, reject) {
        function step() {
          try {
            var entry = self.next();
            if (!entry) return resolve();
            var out = cb(entry);
            if (out && typeof out.then === "function") out.then(step, reject);
            else step();
          } catch (e) {
            reject(e);
          }
        }
        step();
      });
    };
    self.close = function () {
      list = [];
      index = 0;
    };
    self[Symbol.iterator] = function () {
      var l = load();
      var i = 0;
      return {
        next: function () {
          if (i >= l.length) return { value: undefined, done: true };
          var entry = l[i++];
          return { value: { name: H.pathFilename(entry), path: entry }, done: false };
        },
      };
    };
  }

  var OSFile = {
    exists: function (path) {
      return IOUtils.exists(path);
    },
    read: function (path, options) {
      if (options && options.encoding) return IOUtils.readUTF8(path, options);
      return IOUtils.read(path, options);
    },
    writeAtomic: function (path, data, options) {
      return IOUtils.write(path, data, options || {});
    },
    makeDir: function (path, options) {
      options = options || {};
      return IOUtils.makeDirectory(path, {
        ignoreExisting: options.ignoreExisting !== false,
        createAncestors: true,
      });
    },
    remove: function (path, options) {
      options = options || {};
      return IOUtils.remove(path, {
        ignoreAbsent: options.ignoreAbsent !== false,
        recursive: false,
      });
    },
    removeDir: function (path, options) {
      options = options || {};
      return IOUtils.remove(path, {
        ignoreAbsent: options.ignoreAbsent !== false,
        recursive: true,
      });
    },
    move: function (from, to, options) {
      options = options || {};
      return IOUtils.move(from, to, { noOverwrite: !!options.noOverwrite });
    },
    copy: function (from, to, options) {
      options = options || {};
      return IOUtils.copy(from, to, { noOverwrite: !!options.noOverwrite, recursive: true });
    },
    stat: function (path) {
      return IOUtils.stat(path).then(function (s) {
        return {
          path: s.path,
          size: s.size,
          lastModified: new Date(s.lastModified),
          creationTime: new Date(s.creationTime),
          isDir: s.type === "directory",
          isSymlink: !!s.symlink,
          permissions: s.permissions,
        };
      });
    },
    DirectoryIterator: DirectoryIterator,
  };

  var OSConstantsPath = {
    tmpDir: H.dirPath("temp"),
    profileDir: H.dirPath("profile"),
    homeDir: H.dirPath("home"),
    desktopDir: H.dirPath("desktop"),
    userApplicationDataDir: H.dirPath("appData"),
    libDir: H.dirPath("lib"),
  };

  function getValidFileName(fileName) {
    var s = String(fileName);
    s = s.replace(/[/\\?*:|"<>]/g, "");
    s = s.replace(/^[\s.]+/, "").replace(/[\s.]+$/, "");
    if (/^(con|prn|aux|nul|com[0-9]|lpt[0-9])$/i.test(s)) s = s + "_";
    return s;
  }

  function getExtension(path) {
    var name = H.pathFilename(String(path));
    var i = name.lastIndexOf(".");
    if (i <= 0 || i === name.length - 1) return "";
    return name.slice(i + 1);
  }

  function truncateFileName(fileName, maxLength) {
    var limit = maxLength === undefined ? 100 : Number(maxLength);
    var s = String(fileName);
    if (s.length <= limit) return s;
    var ext = "";
    var i = s.lastIndexOf(".");
    if (i > 0 && s.length - i <= 21) ext = s.slice(i);
    var base = s.slice(0, s.length - ext.length);
    var keep = limit - ext.length;
    if (keep < 1) keep = 1;
    return base.slice(0, keep).replace(/[\s.]+$/, "") + ext;
  }

  function entryFor(p) {
    var s = statOf(p);
    return {
      name: H.pathFilename(p),
      path: p,
      isDir: !!s && s.type === "directory",
      isSymlink: !!s && !!s.symlink,
      lastModified: s ? Number(s.lastModified) : 0,
    };
  }

  function iterateDirectory(dirPath, callback) {
    var dir = String(pathOf(dirPath));
    var cache = null;

    function load() {
      if (cache === null) cache = H.ioChildren(dir);
      return cache;
    }

    function entries() {
      return spoof(load()).then(function (list) {
        var out = [];
        for (var i = 0; i < list.length; i++) out.push(entryFor(list[i]));
        return out;
      });
    }

    function drain() {
      return entries().then(function (list) {
        var chain = Promise.resolve();
        for (var i = 0; i < list.length; i++) {
          (function (entry) {
            chain = chain.then(function () {
              return callback ? callback(entry) : undefined;
            });
          })(list[i]);
        }
        return chain.then(function () {
          return undefined;
        });
      });
    }

    var it = {
      then: function (onFulfilled, onRejected) {
        return drain().then(onFulfilled, onRejected);
      },
      catch: function (onRejected) {
        return drain().catch(onRejected);
      },
    };

    it[Symbol.asyncIterator] = function () {
      var list = null;
      var index = 0;
      return {
        next: function () {
          if (list === null) {
            return entries().then(function (all) {
              list = all;
              if (index >= list.length) return { value: undefined, done: true };
              return { value: list[index++], done: false };
            });
          }
          if (index >= list.length) return Promise.resolve({ value: undefined, done: true });
          return Promise.resolve({ value: list[index++], done: false });
        },
      };
    };

    return it;
  }

  var ZFile = {
    pathToFile: function (path) {
      return makeFile(String(pathOf(path)));
    },
    pathToFileURI: function (path) {
      return H.pathToFileURI(String(pathOf(path)));
    },
    fileURIToPath: function (uri) {
      return H.pathFromFileURI(String(uri));
    },
    getContentsAsync: function (file) {
      return IOUtils.readUTF8(pathOf(file));
    },
    getContents: function (file) {
      return binaryStringFromBytes(readSync(pathOf(file)));
    },
    getBinaryContentsAsync: function (file) {
      return IOUtils.read(pathOf(file)).then(binaryStringFromBytes);
    },
    getContentsFromURLAsync: function (url) {
      var target = String(url);
      if (/^https?:\/\//i.test(target)) return spoof(H.httpGetText(target));
      return IOUtils.readUTF8(target);
    },
    getResourceAsync: function (path) {
      return IOUtils.readUTF8(pathOf(path));
    },
    putContentsAsync: function (file, contents, charset, options) {
      return IOUtils.write(pathOf(file), contentsToBytes(contents), options || {});
    },
    putContents: function (file, contents) {
      writeSync(pathOf(file), contentsToBytes(contents), false);
    },
    createDirectoryIfMissing: sync(function (dir) {
      H.fsMkdir(String(pathOf(dir)));
    }),
    createDirectoryIfMissingAsync: function (dir) {
      return IOUtils.makeDirectory(pathOf(dir), { ignoreExisting: true, createAncestors: true });
    },
    iterateDirectory: iterateDirectory,
    removeIfExists: function (path) {
      return IOUtils.remove(pathOf(path), { ignoreAbsent: true });
    },
    moveToUnique: function (file, newFile) {
      var source = makeFile(pathOf(file));
      var target = makeFile(pathOf(newFile));
      return new Promise(function (resolve, reject) {
        try {
          target.createUnique(0, 438);
        } catch (e) {
          return reject(e);
        }
        spoof(H.ioMove(source.path, target.path, false)).then(function () {
          resolve(target);
        }, reject);
      });
    },
    moveDirectory: function (from, to) {
      return IOUtils.makeDirectory(to, { ignoreExisting: true })
        .then(function () {
          return IOUtils.getChildren(from);
        })
        .then(function (children) {
          var chain = Promise.resolve();
          for (var i = 0; i < children.length; i++) {
            (function (child) {
              chain = chain.then(function () {
                return IOUtils.move(child, H.pathJoin([to, H.pathFilename(child)]), {});
              });
            })(children[i]);
          }
          return chain;
        })
        .then(function () {
          return IOUtils.remove(from, { ignoreAbsent: true, recursive: true });
        });
    },
    copyDirectory: function (from, to) {
      return IOUtils.makeDirectory(to, { ignoreExisting: true })
        .then(function () {
          return IOUtils.getChildren(from);
        })
        .then(function (children) {
          var chain = Promise.resolve();
          for (var i = 0; i < children.length; i++) {
            (function (child) {
              chain = chain.then(function () {
                return IOUtils.copy(child, H.pathJoin([to, H.pathFilename(child)]), { recursive: true });
              });
            })(children[i]);
          }
          return chain;
        });
    },
    getValidFileName: getValidFileName,
    truncateFileName: truncateFileName,
    getExtension: getExtension,
    getClosestDirectory: function (path) {
      var dir = String(pathOf(path));
      return new Promise(function (resolve, reject) {
        function step(p) {
          H.ioExists(p).then(function (ok) {
            if (ok) return resolve(p);
            var parent = H.pathParent(p, 1);
            if (!parent || parent === p) return resolve("");
            step(parent);
          }, reject);
        }
        step(H.pathNormalize(dir));
      });
    },
    normalizeToUnix: function (path) {
      return String(path).replace(/\\/g, "/");
    },
    reveal: function (path) {
      H.reveal(String(pathOf(path)));
      return Promise.resolve();
    },
    createShortened: function (file, type, mode, maxBytes) {
      var target = makeFile(pathOf(file));
      var limit = Number(maxBytes) || 255;
      var padding = 3;
      var name = target.leafName;
      var ext = "";
      var i = name.lastIndexOf(".");
      if (i > 0 && s.length - i <= 21) ext = s.slice(i);
      var base = ext ? name.slice(0, name.length - ext.length) : name;
      var parent = H.pathParent(target.path, 1);
      var attempt = 0;
      return new Promise(function (resolve, reject) {
        function loop() {
          try {
            H.fsCreate(target.path, Number(type) || 0, Number(mode) || 0);
            return resolve(target);
          } catch (e) {
            var err = mapErr(e);
            var msg = String(err.message || "");
            var tooLong =
              err.name === "NS_ERROR_FILE_NAME_TOO_LONG" ||
              err.name === "NS_ERROR_FAILURE" ||
              /too long|name.*long|ENAMETOOLONG/i.test(msg);
            if (!tooLong || attempt >= 100) return reject(err);
            var tail = attempt === 0 ? "" : " " + (attempt + 1);
            var keep = limit - padding - ext.length - tail.length;
            if (keep < 1) keep = 1;
            target = makeFile(H.pathJoin([parent, base.slice(0, keep) + tail + ext]));
            attempt++;
            loop();
          }
        }
        loop();
      });
    },
  };

  X.Zotero.File = X.track("Zotero.File", ZFile);
  globalThis.IOUtils = IOUtils;
  globalThis.PathUtils = PathUtils;
  globalThis.OS = {
    Path: OSPath,
    File: OSFile,
    Constants: { Path: OSConstantsPath },
  };

  X.Zotero.getTempDirectory = function () {
    return makeFile(H.dirPath("temp"));
  };
  X.Zotero.getZoteroDirectory = function () {
    return makeFile(H.dirPath("data"));
  };
  X.Zotero.getStorageDirectory = function () {
    return makeFile(H.dirPath("storage"));
  };
  X.Zotero.getProfileDirectory = function () {
    return makeFile(H.dirPath("profile"));
  };

  X.Zotero.DataDirectory = X.track("Zotero.DataDirectory", {
    dir: H.dirPath("data"),
    getSubdirectory: function (name) {
      var target = H.pathJoin([H.dirPath("data"), String(name)]);
      try {
        H.fsMkdir(target);
      } catch (e) {}
      return makeFile(target);
    },
  });

  X.Zotero.Profile = X.track("Zotero.Profile", {
    dir: H.dirPath("profile"),
  });

  var dirsvc = X.track("Services.dirsvc", {
    get: function (key) {
      var map = {
        ProfD: "profile",
        ProfLD: "localProfile",
        TmpD: "temp",
        Home: "home",
        Desk: "desktop",
        DfltDwnld: "downloads",
        UAppData: "appData",
        SysD: "system",
        CurProcD: "lib",
        GreD: "lib",
        XCurProcD: "lib",
      };
      var name = map[String(key)];
      if (!name) return makeFile("");
      return makeFile(H.dirPath(name));
    },
    set: function () {},
  });

  X.Services.dirsvc = dirsvc;

  var localFileClass = X.classes["@mozilla.org/file/local;1"];
  localFileClass.createInstance = function () {
    return makeFile("");
  };

  var dirServiceClass = X.classes["@mozilla.org/file/directory_service;1"];
  dirServiceClass.getService = function () {
    return dirsvc;
  };

  globalThis.FileUtils = {
    File: function (path) {
      return makeFile(path === undefined || path === null ? "" : String(path));
    },
    getFile: function (key, dir) {
      return dirsvc.get(key);
    },
  };

  var nsIFileConstants = X.interfaces.nsIFile;
  nsIFileConstants.NORMAL_FILE_TYPE = 0;
  nsIFileConstants.DIRECTORY_TYPE = 1;

  var origImportESModule = X.ChromeUtils.importESModule;
  X.ChromeUtils.importESModule = function (url, options) {
    var name = String(url);
    if (name.indexOf("FileUtils") >= 0) return { FileUtils: globalThis.FileUtils };
    if (name.indexOf("PathUtils") >= 0) return { PathUtils: PathUtils };
    return origImportESModule.apply(X.ChromeUtils, arguments);
  };

  function makeFileOutputStream() {
    var stream = {
      _handle: 0,
      _path: "",
      init: function (file, flags, perm, behavior) {
        stream._path = pathOf(file);
        stream._handle = H.fsStreamOpen(stream._path, Number(flags) || 0, Number(perm) || 0);
        return undefined;
      },
      write: function (str, count) {
        var text = String(str);
        var n = Number(count);
        if (count !== undefined && count !== null && !isNaN(n) && n >= 0 && n < text.length) {
          text = text.slice(0, n);
        }
        return H.fsStreamWrite(stream._handle, text);
      },
      flush: function () {
        H.fsStreamFlush(stream._handle);
      },
      close: function () {
        H.fsStreamClose(stream._handle);
        stream._handle = 0;
      },
      QueryInterface: function () {
        return stream;
      },
      isNonBlocking: false,
    };
    return stream;
  }

  function makeConverterOutputStream() {
    var conv = {
      _stream: null,
      _charset: "UTF-8",
      init: function (stream, charset, bufferSize, replacementChar) {
        conv._stream = stream || null;
        conv._charset = String(charset || "UTF-8");
        return undefined;
      },
      writeString: function (str) {
        if (!conv._stream) return undefined;
        conv._stream.write(String(str));
        return undefined;
      },
      flush: function () {
        if (conv._stream && typeof conv._stream.flush === "function") conv._stream.flush();
      },
      close: function () {
        if (conv._stream && typeof conv._stream.close === "function") conv._stream.close();
        conv._stream = null;
      },
      QueryInterface: function () {
        return conv;
      },
    };
    return conv;
  }

  X.classes["@mozilla.org/network/file-output-stream;1"] = {
    createInstance: function () {
      return makeFileOutputStream();
    },
    getService: function () {
      return makeFileOutputStream();
    },
  };

  X.classes["@mozilla.org/intl/converter-output-stream;1"] = {
    createInstance: function () {
      return makeConverterOutputStream();
    },
    getService: function () {
      return makeConverterOutputStream();
    },
  };

  var fileOutputStreamIface = X.interfaces.nsIFileOutputStream;
  fileOutputStreamIface.PR_RDONLY = 0x01;
  fileOutputStreamIface.PR_WRONLY = 0x02;
  fileOutputStreamIface.PR_RDWR = 0x04;
  fileOutputStreamIface.PR_CREATE_FILE = 0x08;
  fileOutputStreamIface.PR_APPEND = 0x10;
  fileOutputStreamIface.PR_TRUNCATE = 0x20;
  fileOutputStreamIface.PR_SYNC = 0x40;
  fileOutputStreamIface.PR_EXCL = 0x80;

})();
