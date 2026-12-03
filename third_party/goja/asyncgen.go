package goja

import "github.com/dop251/goja/unistring"

type asyncGeneratorFuncObject struct {
	baseJsFuncObject
}

type asyncGeneratorMethodFuncObject struct {
	methodFuncObject
}

type asyncGenState uint8

const (
	agStateUndefined asyncGenState = iota
	agStateSuspendedStart
	agStateSuspendedYield
	agStateExecuting
	agStateAwaitingReturn
	agStateCompleted
)

type asyncGenRequestKind uint8

const (
	agNext asyncGenRequestKind = iota
	agThrow
	agReturn
)

type asyncGenRequest struct {
	kind  asyncGenRequestKind
	value Value
	cap   *promiseCapability
}

type asyncGeneratorObject struct {
	baseObject
	gen          generator
	state        asyncGenState
	queue        []asyncGenRequest
	delegated    *iteratorRecord
	expectsValue bool
}

func (g *asyncGeneratorObject) init(vmCall func(*vm, int), nArgs int) {
	g.baseObject.init()
	vm := g.val.runtime.vm
	g.gen.vm = vm

	ctx := g.gen.enter()
	defer g.gen.leaveNext(ctx)
	vmCall(vm, nArgs)

	_, _, ex := g.gen.step()
	if ex != nil {
		panic(ex)
	}

	g.state = agStateSuspendedStart
}

func (g *asyncGeneratorObject) await(v Value, onFulfilled, onRejected func(Value)) {
	r := g.val.runtime
	var promise *Object
	if ex := r.vm.try(func() {
		promise = r.promiseResolve(r.getPromise(), v)
	}); ex != nil {
		onRejected(ex.val)
		return
	}
	promise.self.(*Promise).addReactions(&promiseReaction{
		typ: promiseReactionFulfill,
		handler: &jobCallback{callback: func(call FunctionCall) Value {
			onFulfilled(call.Argument(0))
			return _undefined
		}},
	}, &promiseReaction{
		typ: promiseReactionReject,
		handler: &jobCallback{callback: func(call FunctionCall) Value {
			onRejected(call.Argument(0))
			return _undefined
		}},
	})
}

func (g *asyncGeneratorObject) completeStep(value Value, throw, done bool) {
	req := g.queue[0]
	g.queue[0] = asyncGenRequest{}
	g.queue = g.queue[1:]
	if throw {
		req.cap.reject(value)
	} else {
		req.cap.resolve(g.val.runtime.createIterResultObject(value, done))
	}
}

func (g *asyncGeneratorObject) finish(res Value, ex *Exception) {
	g.delegated = nil
	g.state = agStateCompleted
	if ex != nil {
		g.completeStep(ex.val, true, true)
	} else {
		g.completeStep(res, false, true)
	}
	g.drainQueue()
}

func (g *asyncGeneratorObject) drainQueue() {
	for len(g.queue) > 0 {
		req := g.queue[0]
		switch req.kind {
		case agReturn:
			g.state = agStateAwaitingReturn
			g.awaitReturn()
			return
		case agThrow:
			g.completeStep(req.value, true, true)
		default:
			g.completeStep(_undefined, false, true)
		}
	}
}

func (g *asyncGeneratorObject) awaitReturn() {
	g.await(g.queue[0].value, func(v Value) {
		g.state = agStateCompleted
		g.completeStep(v, false, true)
		g.drainQueue()
	}, func(reason Value) {
		g.state = agStateCompleted
		g.completeStep(reason, true, true)
		g.drainQueue()
	})
}

func (g *asyncGeneratorObject) request(kind asyncGenRequestKind, v Value, pcap *promiseCapability) {
	r := g.val.runtime
	switch kind {
	case agNext:
		if g.state == agStateCompleted {
			pcap.resolve(r.createIterResultObject(_undefined, true))
			return
		}
	case agThrow:
		if g.state == agStateSuspendedStart {
			g.state = agStateCompleted
		}
		if g.state == agStateCompleted {
			pcap.reject(v)
			return
		}
	}
	g.queue = append(g.queue, asyncGenRequest{kind: kind, value: v, cap: pcap})
	switch kind {
	case agReturn:
		switch g.state {
		case agStateSuspendedStart, agStateCompleted:
			g.state = agStateAwaitingReturn
			g.awaitReturn()
		case agStateSuspendedYield:
			g.resume()
		}
	default:
		if g.state == agStateSuspendedStart || g.state == agStateSuspendedYield {
			g.resume()
		}
	}
}

func (g *asyncGeneratorObject) resume() {
	req := g.queue[0]
	g.state = agStateExecuting
	if res, rt, ex, sync := g.resumeStep(req.kind, req.value); sync {
		g.drive(res, rt, ex)
	}
}

func (g *asyncGeneratorObject) resumeStep(kind asyncGenRequestKind, value Value) (res Value, rt resultType, ex *Exception, sync bool) {
	if kind == agReturn {
		g.await(value, func(v Value) {
			g.continueResume(agReturn, v)
		}, func(reason Value) {
			g.continueResume(agThrow, reason)
		})
		return nil, resultNormal, nil, false
	}
	return g.unwrapped(kind, value)
}

func (g *asyncGeneratorObject) continueResume(kind asyncGenRequestKind, value Value) {
	if res, rt, ex, sync := g.unwrapped(kind, value); sync {
		g.drive(res, rt, ex)
	}
}

func (g *asyncGeneratorObject) unwrapped(kind asyncGenRequestKind, value Value) (res Value, rt resultType, ex *Exception, sync bool) {
	if g.delegated != nil {
		g.delegateStep(kind, value)
		return nil, resultNormal, nil, false
	}
	switch kind {
	case agNext:
		res, rt, ex = g.resumeNext(value)
	case agThrow:
		res, rt, ex = g.gen.nextThrow(value)
	default:
		res, rt, ex = g.performReturn(value)
	}
	return res, rt, ex, true
}

func (g *asyncGeneratorObject) resumeNext(v Value) (Value, resultType, *Exception) {
	if !g.expectsValue {
		v = nil
	}
	return g.gen.next(v)
}

func (g *asyncGeneratorObject) performReturn(v Value) (res Value, rt resultType, ex *Exception) {
	g.gen.returning = v
	ctx := g.gen.enterNext()
	defer g.gen.leaveNext(ctx)
	var canContinue bool
	if ex = recoverException(func() {
		canContinue = g.gen.enterNextFinallyFrame()
	}); ex != nil {
		return nil, resultNormal, ex
	}
	if !canContinue {
		vm := g.gen.vm
		if ex = vm.restoreStacks(g.gen.iterStackLen, g.gen.refStackLen); ex != nil {
			return nil, resultNormal, ex
		}
		vm.sp = vm.sb - 1
		return v, resultNormal, nil
	}
	return g.gen.step()
}

func recoverException(f func()) (ex *Exception) {
	defer func() {
		if x := recover(); x != nil {
			if e, ok := x.(*Exception); ok {
				ex = e
				return
			}
			panic(x)
		}
	}()
	f()
	return
}

func (g *asyncGeneratorObject) yieldValue(v Value) (asyncGenRequest, bool) {
	g.completeStep(v, false, false)
	if len(g.queue) > 0 {
		return g.queue[0], true
	}
	g.state = agStateSuspendedYield
	return asyncGenRequest{}, false
}

func (g *asyncGeneratorObject) drive(res Value, rt resultType, ex *Exception) {
	r := g.val.runtime
	for {
		if ex != nil {
			g.finish(nil, ex)
			return
		}
		switch rt {
		case resultNormal:
			g.finish(res, nil)
			return
		case resultAwait:
			g.await(res, func(v Value) {
				g.drive(g.gen.next(v))
			}, func(reason Value) {
				g.drive(g.gen.nextThrow(reason))
			})
			return
		case resultYield, resultYieldRes:
			g.expectsValue = rt == resultYieldRes
			req, ok := g.yieldValue(res)
			if !ok {
				return
			}
			var sync bool
			res, rt, ex, sync = g.resumeStep(req.kind, req.value)
			if !sync {
				return
			}
		case resultYieldDelegate, resultYieldDelegateRes:
			g.expectsValue = rt == resultYieldDelegateRes
			var iter *iteratorRecord
			if e := r.vm.try(func() {
				iter = r.getAsyncIterator(res)
			}); e != nil {
				res, rt, ex = g.gen.nextThrow(e.val)
				continue
			}
			g.delegated = iter
			g.delegateStep(agNext, _undefined)
			return
		default:
			panic(r.NewTypeError("Runtime bug: unexpected result type: %v", rt))
		}
	}
}

func (g *asyncGeneratorObject) throwIntoGenerator(v Value) {
	g.drive(g.gen.nextThrow(v))
}

func (g *asyncGeneratorObject) delegateStep(kind asyncGenRequestKind, value Value) {
	r := g.val.runtime
	d := g.delegated
	var inner Value
	var method func(FunctionCall) Value
	ex := r.vm.try(func() {
		switch kind {
		case agNext:
			if d.next == nil {
				panic(r.NewTypeError("iterator.next is not a function"))
			}
			method = d.next
		case agThrow:
			method = toMethod(d.iterator.self.getStr("throw", nil))
		default:
			method = toMethod(d.iterator.self.getStr("return", nil))
		}
		if method != nil {
			inner = method(FunctionCall{This: d.iterator, Arguments: []Value{value}})
		}
	})
	if ex != nil {
		g.delegated = nil
		g.throwIntoGenerator(ex.val)
		return
	}
	if method == nil {
		g.delegateMissing(kind, value)
		return
	}
	g.await(inner, func(result Value) {
		g.delegateResult(kind, result)
	}, func(reason Value) {
		g.delegated = nil
		g.throwIntoGenerator(reason)
	})
}

func (g *asyncGeneratorObject) delegateMissing(kind asyncGenRequestKind, value Value) {
	r := g.val.runtime
	d := g.delegated
	g.delegated = nil
	if kind == agReturn {
		g.await(value, func(v Value) {
			g.drive(g.performReturn(v))
		}, func(reason Value) {
			g.throwIntoGenerator(reason)
		})
		return
	}
	typeErr := r.NewTypeError("The iterator does not provide a 'throw' method")
	var closeResult Value
	var hasReturn bool
	if ex := r.vm.try(func() {
		if m := toMethod(d.iterator.self.getStr("return", nil)); m != nil {
			hasReturn = true
			closeResult = m(FunctionCall{This: d.iterator})
		}
	}); ex != nil {
		g.throwIntoGenerator(ex.val)
		return
	}
	if !hasReturn {
		g.throwIntoGenerator(typeErr)
		return
	}
	g.await(closeResult, func(v Value) {
		if _, ok := v.(*Object); !ok {
			g.throwIntoGenerator(r.NewTypeError("iterator.return() did not return an object"))
			return
		}
		g.throwIntoGenerator(typeErr)
	}, func(reason Value) {
		g.throwIntoGenerator(reason)
	})
}

func (g *asyncGeneratorObject) delegateResult(kind asyncGenRequestKind, result Value) {
	r := g.val.runtime
	var done bool
	var value Value
	if ex := r.vm.try(func() {
		obj, ok := result.(*Object)
		if !ok {
			panic(r.NewTypeError("iterator result is not an object"))
		}
		done = iteratorComplete(obj)
		value = iteratorValue(obj)
	}); ex != nil {
		g.delegated = nil
		g.throwIntoGenerator(ex.val)
		return
	}
	if done {
		g.delegated = nil
		if kind == agReturn {
			g.drive(g.performReturn(value))
		} else {
			g.drive(g.resumeNext(value))
		}
		return
	}
	req, ok := g.yieldValue(value)
	if !ok {
		return
	}
	if res, rt, ex, sync := g.resumeStep(req.kind, req.value); sync {
		g.drive(res, rt, ex)
	}
}

func (f *baseJsFuncObject) asyncGeneratorCall(vmCall func(*vm, int), nArgs int) Value {
	r := f.val.runtime
	o := &Object{runtime: r}
	genObj := &asyncGeneratorObject{
		baseObject: baseObject{
			class:      classObject,
			val:        o,
			extensible: true,
		},
	}
	o.self = genObj
	genObj.init(vmCall, nArgs)
	genObj.prototype = r.getPrototypeFromCtor(f.val, nil, r.getAsyncGeneratorPrototype())
	return o
}

func (f *baseJsFuncObject) asyncGeneratorVmCall(vmCall func(*vm, int), nArgs int) {
	vm := f.val.runtime.vm
	vm.push(f.asyncGeneratorCall(vmCall, nArgs))
	vm.pc++
}

func (f *asyncGeneratorFuncObject) vmCall(_ *vm, nArgs int) {
	f.asyncGeneratorVmCall(f.baseJsFuncObject.vmCall, nArgs)
}

func (f *asyncGeneratorFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.baseJsFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncGeneratorFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return nil
}

func (f *asyncGeneratorMethodFuncObject) vmCall(_ *vm, nArgs int) {
	f.asyncGeneratorVmCall(f.methodFuncObject.vmCall, nArgs)
}

func (f *asyncGeneratorMethodFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.methodFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorMethodFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (r *Runtime) newAsyncGeneratorFunc(name unistring.String, length int, strict bool) (f *asyncGeneratorFuncObject) {
	f = &asyncGeneratorFuncObject{}
	r.initBaseJsFunction(&f.baseJsFuncObject, strict)
	f.class = classFunction
	f.prototype = r.getAsyncGeneratorFunctionPrototype()
	f.val.self = f
	f.init(name, intToValue(int64(length)))
	f._putProp("prototype", r.newBaseObject(r.getAsyncGeneratorPrototype(), classObject).val, true, false, false)
	return
}

func (r *Runtime) newAsyncGeneratorMethod(name unistring.String, length int, strict bool) (f *asyncGeneratorMethodFuncObject) {
	f = &asyncGeneratorMethodFuncObject{}
	r.initBaseJsFunction(&f.baseJsFuncObject, strict)
	f.prototype = r.getAsyncGeneratorFunctionPrototype()
	f.val.self = f
	f.init(name, intToValue(int64(length)))
	f._putProp("prototype", r.newBaseObject(r.getAsyncGeneratorPrototype(), classObject).val, true, false, false)
	return
}

type newAsyncGeneratorFunc struct {
	newFunc
}

func (n *newAsyncGeneratorFunc) exec(vm *vm) {
	obj := vm.r.newAsyncGeneratorFunc(n.name, n.length, n.strict)
	obj.prg = n.prg
	obj.stash = vm.stash
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(obj.val)
	vm.pc++
}

type newAsyncGeneratorMethod struct {
	newMethod
}

func (n *newAsyncGeneratorMethod) exec(vm *vm) {
	obj := vm.r.newAsyncGeneratorMethod(n.name, n.length, n.strict)
	n._exec(vm, &obj.methodFuncObject)
}

func (r *Runtime) builtin_asyncGeneratorFunction(args []Value, proto *Object) *Object {
	return r.functionCtor(args, proto, true, true)
}

func (r *Runtime) asyncGenProtoRequest(call FunctionCall, kind asyncGenRequestKind, name string) Value {
	pcap := r.newPromiseCapability(r.getPromise())
	if o, ok := call.This.(*Object); ok {
		if g, ok := o.self.(*asyncGeneratorObject); ok {
			g.request(kind, call.Argument(0), pcap)
			return pcap.promise
		}
	}
	pcap.reject(r.NewTypeError("Method [AsyncGenerator].prototype.%s called on incompatible receiver", name))
	return pcap.promise
}

func (r *Runtime) createAsyncIteratorProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.global.ObjectPrototype, classObject)
	o._putSym(SymAsyncIterator, valueProp(r.newNativeFunc(r.returnThis, "[Symbol.asyncIterator]", 0), true, false, true))
	return o
}

func (r *Runtime) getAsyncIteratorPrototype() *Object {
	var o *Object
	if o = r.global.AsyncIteratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncIteratorPrototype = o
		o.self = r.createAsyncIteratorProto(o)
	}
	return o
}

func (r *Runtime) createAsyncGeneratorFunctionProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getFunctionPrototype(), classObject)

	o._putProp("constructor", r.getAsyncGeneratorFunction(), false, false, true)
	o._putProp("prototype", r.getAsyncGeneratorPrototype(), false, false, true)
	o._putSym(SymToStringTag, valueProp(asciiString(classAsyncGeneratorFunction), false, false, true))

	return o
}

func (r *Runtime) getAsyncGeneratorFunctionPrototype() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorFunctionPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorFunctionPrototype = o
		o.self = r.createAsyncGeneratorFunctionProto(o)
	}
	return o
}

func (r *Runtime) createAsyncGeneratorFunction(val *Object) objectImpl {
	o := r.newNativeFuncConstructObj(val, r.builtin_asyncGeneratorFunction, "AsyncGeneratorFunction", r.getAsyncGeneratorFunctionPrototype(), 1)
	o.prototype = r.getFunction()
	return o
}

func (r *Runtime) getAsyncGeneratorFunction() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorFunction; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorFunction = o
		o.self = r.createAsyncGeneratorFunction(o)
	}
	return o
}

func (r *Runtime) createAsyncGeneratorProto(val *Object) objectImpl {
	o := newBaseObjectObj(val, r.getAsyncIteratorPrototype(), classObject)

	o._putProp("constructor", r.getAsyncGeneratorFunctionPrototype(), false, false, true)
	o._putProp("next", r.newNativeFunc(func(call FunctionCall) Value {
		return r.asyncGenProtoRequest(call, agNext, "next")
	}, "next", 1), true, false, true)
	o._putProp("return", r.newNativeFunc(func(call FunctionCall) Value {
		return r.asyncGenProtoRequest(call, agReturn, "return")
	}, "return", 1), true, false, true)
	o._putProp("throw", r.newNativeFunc(func(call FunctionCall) Value {
		return r.asyncGenProtoRequest(call, agThrow, "throw")
	}, "throw", 1), true, false, true)

	o._putSym(SymToStringTag, valueProp(asciiString(classAsyncGenerator), false, false, true))

	return o
}

func (r *Runtime) getAsyncGeneratorPrototype() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorPrototype = o
		o.self = r.createAsyncGeneratorProto(o)
	}
	return o
}
