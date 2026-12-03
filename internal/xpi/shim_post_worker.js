(function () {
  var X = __xpiInternals;
  var H = X.H;

  function errorEvent(e) {
    return {
      type: "error",
      message: e && e.message !== undefined ? String(e.message) : String(e),
      error: e,
      preventDefault: function () {},
      stopPropagation: function () {},
    };
  }

  function makeTarget() {
    var map = {};
    return {
      add: function (type, fn) {
        (map[type] = map[type] || []).push(fn);
      },
      remove: function (type, fn) {
        var list = map[type] || [];
        var i = list.indexOf(fn);
        if (i >= 0) list.splice(i, 1);
      },
      fire: function (owner, type, ev) {
        var results = [];
        var direct = owner["on" + type];
        if (typeof direct === "function") results.push(direct.call(owner, ev));
        (map[type] || []).slice().forEach(function (fn) {
          results.push(fn.call(owner, ev));
        });
        return results;
      },
    };
  }

  function Worker(url) {
    var outer = this;
    var outerEvents = makeTarget();
    var innerEvents = makeTarget();
    var closed = false;
    var loaded = false;
    var failed = false;
    var pending = [];
    var href = String(url);

    function raise(e) {
      if (closed) return;
      failed = true;
      outerEvents.fire(outer, "error", errorEvent(e));
    }

    function deliver(data) {
      if (closed || failed) return;
      var out;
      try {
        out = innerEvents.fire(scope, "message", { type: "message", data: data, target: scope });
      } catch (e) {
        raise(e);
        return;
      }
      out.forEach(function (r) {
        if (r && typeof r.then === "function") r.then(null, raise);
      });
    }

    function evaluate(ref) {
      var src = H.readFile(String(ref));
      var run = new Function("self", "postMessage", "importScripts", "close", "addEventListener", "removeEventListener", "location", src);
      run.call(scope, scope, scope.postMessage, scope.importScripts, scope.close, scope.addEventListener, scope.removeEventListener, scope.location);
    }

    var scope = {
      name: "",
      location: { href: href },
      postMessage: function (data) {
        if (closed) return;
        setTimeout(function () {
          if (!closed) outerEvents.fire(outer, "message", { type: "message", data: data, target: outer });
        }, 0);
      },
      importScripts: function () {
        for (var i = 0; i < arguments.length; i++) evaluate(arguments[i]);
      },
      close: function () {
        closed = true;
      },
      addEventListener: function (type, fn) {
        innerEvents.add(type, fn);
      },
      removeEventListener: function (type, fn) {
        innerEvents.remove(type, fn);
      },
    };

    this.onmessage = null;
    this.onerror = null;
    this.onmessageerror = null;
    this.addEventListener = function (type, fn) {
      outerEvents.add(type, fn);
    };
    this.removeEventListener = function (type, fn) {
      outerEvents.remove(type, fn);
    };
    this.postMessage = function (data) {
      if (closed) return;
      if (!loaded) {
        pending.push(data);
        return;
      }
      setTimeout(function () {
        deliver(data);
      }, 0);
    };
    this.terminate = function () {
      closed = true;
      pending = [];
    };

    setTimeout(function () {
      if (closed) return;
      try {
        evaluate(href);
      } catch (e) {
        raise(e);
        return;
      }
      loaded = true;
      var queue = pending;
      pending = [];
      queue.forEach(function (data) {
        setTimeout(function () {
          deliver(data);
        }, 0);
      });
    }, 0);
  }

  globalThis.Worker = Worker;
  globalThis.ChromeWorker = Worker;
})();
