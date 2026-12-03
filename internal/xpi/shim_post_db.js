(function () {
  var X = __xpiInternals;
  var H = X.H;

  function decode(v) {
    if (v !== null && typeof v === "object" && !Array.isArray(v) && v.blob !== undefined) {
      return new Uint8Array(v.blob);
    }
    return v;
  }

  function makeRow(columns, values) {
    var row = {};
    for (var i = 0; i < columns.length; i++) {
      if (!(columns[i] in row)) row[columns[i]] = values[i];
    }
    Object.defineProperty(row, "getResultByName", {
      enumerable: false,
      value: function (name) {
        if (!(name in row)) throw new Error("DB column '" + name + "' not found");
        return row[name];
      },
    });
    Object.defineProperty(row, "getResultByIndex", {
      enumerable: false,
      value: function (i) {
        if (i < 0 || i >= values.length) throw new Error("DB column " + i + " not found");
        return values[i];
      },
    });
    return row;
  }

  function rowsOf(res) {
    if (!res || res.kind !== "rows") return [];
    var columns = res.columns || [];
    var raw = res.rows || [];
    var out = new Array(raw.length);
    for (var i = 0; i < raw.length; i++) {
      var values = new Array(raw[i].length);
      for (var j = 0; j < values.length; j++) values[j] = decode(raw[i][j]);
      out[i] = makeRow(columns, values);
    }
    return out;
  }

  function valueOf(res) {
    if (!res) return undefined;
    switch (res.kind) {
      case "rows":
        return rowsOf(res);
      case "insert":
      case "changes":
        return res.n;
      case "ok":
        return true;
    }
    return undefined;
  }

  function sqlDateTime(d) {
    function pad(n) {
      return (n < 10 ? "0" : "") + n;
    }
    return (
      d.getUTCFullYear() +
      "-" +
      pad(d.getUTCMonth() + 1) +
      "-" +
      pad(d.getUTCDate()) +
      " " +
      pad(d.getUTCHours()) +
      ":" +
      pad(d.getUTCMinutes()) +
      ":" +
      pad(d.getUTCSeconds())
    );
  }

  function DBConnection(name) {
    if (!(this instanceof DBConnection)) return new DBConnection(name);
    this._name = name === undefined || name === null || name === "" ? "zotero" : String(name);
    this._callbacks = {
      begin: [],
      commit: [],
      rollback: [],
      current: { commit: [], rollback: [] },
    };
  }

  var proto = DBConnection.prototype;

  function runCallbacks(conn, type, id) {
    var list = (conn._callbacks[type] || []).slice();
    var chain = Promise.resolve();
    list.forEach(function (cb) {
      if (typeof cb !== "function") return;
      chain = chain
        .then(function () {
          return cb(id);
        })
        .catch(function (e) {
          H.log("error", "Zotero.DB 回调失败：" + (e && e.message ? e.message : e));
        });
    });
    return chain;
  }

  proto.queryAsync = function (sql, params, options) {
    options = options || {};
    var name = this._name;
    if (typeof options.onRow === "function") {
      var onRow = options.onRow;
      return H.dbQuery(name, String(sql), params).then(function (res) {
        var rows = rowsOf(res);
        var cancelled = false;
        for (var i = 0; i < rows.length; i++) {
          if (cancelled) break;
          try {
            onRow(rows[i], function () {
              cancelled = true;
            });
          } catch (e) {
            cancelled = true;
            throw e;
          }
        }
        return undefined;
      });
    }
    return H.dbQuery(name, String(sql), params).then(valueOf);
  };

  proto.queryTx = function (sql, params, options) {
    var self = this;
    return self.executeTransaction(function () {
      return self.queryAsync(sql, params, options);
    });
  };

  proto.valueQueryAsync = function (sql, params, options) {
    return this.queryAsync(sql, params, options).then(function (rows) {
      if (!rows || !rows.length) return false;
      return rows[0].getResultByIndex(0);
    });
  };

  proto.rowQueryAsync = function (sql, params, options) {
    return this.queryAsync(sql, params, options).then(function (rows) {
      return rows && rows.length ? rows[0] : false;
    });
  };

  proto.columnQueryAsync = function (sql, params, options) {
    return this.queryAsync(sql, params, options).then(function (rows) {
      var out = [];
      for (var i = 0; rows && i < rows.length; i++) out.push(rows[i].getResultByIndex(0));
      return out;
    });
  };

  proto.executeTransaction = function (fn, options) {
    options = options || {};
    var self = this;
    var name = self._name;
    return H.dbBeginTx(name, options.waitTimeout, !!options.exclusive).then(function () {
      var id = H.dbTxID(name);
      var out;
      try {
        out = fn(self);
      } catch (e) {
        return H.dbEndTx(name, false).then(function () {
          return runCallbacks(self, "rollback", id);
        }).then(function () {
          throw e;
        });
      }
      return Promise.resolve(out).then(
        function (value) {
          return H.dbEndTx(name, true)
            .then(function () {
              return runCallbacks(self, "commit", id);
            })
            .then(function () {
              return value;
            });
        },
        function (e) {
          return H.dbEndTx(name, false)
            .then(function () {
              return runCallbacks(self, "rollback", id);
            })
            .then(function () {
              throw e;
            });
        }
      );
    });
  };

  proto.tableExists = function (name) {
    return H.dbTableExists(this._name, String(name));
  };

  proto.columnExists = function (table, column) {
    return H.dbColumnExists(this._name, String(table), String(column));
  };

  proto.inTransaction = function () {
    return H.dbInTx(this._name);
  };

  proto.waitForTransaction = function () {
    return H.dbWaitTx(this._name);
  };

  proto.requireTransaction = function () {
    var id = H.dbTxID(this._name);
    if (!id) throw new Error("Not in transaction");
    return id;
  };

  proto.closeDatabase = function (permanent) {
    return H.dbClose(this._name, !!permanent);
  };

  proto.addCallback = function (type, cb) {
    if (type !== "begin" && type !== "commit" && type !== "rollback") {
      throw new Error("Invalid callback type '" + type + "' in DB.addCallback()");
    }
    var id = this._callbacks[type].length;
    this._callbacks[type][id] = cb;
    return id;
  };

  proto.removeCallback = function (type, id) {
    if (type !== "begin" && type !== "commit" && type !== "rollback") {
      throw new Error("Invalid callback type '" + type + "' in DB.removeCallback()");
    }
    if (typeof id === "function") {
      var list = this._callbacks[type];
      for (var i = 0; i < list.length; i++) {
        if (list[i] === id) delete list[i];
      }
      return;
    }
    delete this._callbacks[type][id];
  };

  Object.defineProperty(proto, "transactionDate", {
    get: function () {
      var ms = H.dbTxStart(this._name);
      if (ms === null || ms === undefined) throw new Error("Transaction not in progress");
      return new Date(Math.floor(ms / 1000) * 1000);
    },
  });

  Object.defineProperty(proto, "transactionDateTime", {
    get: function () {
      return sqlDateTime(this.transactionDate);
    },
  });

  Object.defineProperty(proto, "transactionTimestamp", {
    get: function () {
      return Math.floor(this.transactionDate.getTime() / 1000);
    },
  });

  X.Zotero.DBConnection = X.track("Zotero.DBConnection", DBConnection);
  X.Zotero.DB = X.track("Zotero.DB", new DBConnection("zotero"));
})();
