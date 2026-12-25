package harmony

import "slices"

// An await retains registers only when execution actually suspends. Jobs
// run after the current call stack, sharing its instruction budget.
type arkContinuation struct {
	method                   *PandaMethod
	pc, moduleDepth          int
	regs                     []pandaVal
	env                      *lexicalEnv
	args                     []pandaVal
	receiver, awaited        pandaVal
	target, success, failure pandaVal
}

func (ctx *pandaExecCtx) drainJobs() {
	for len(ctx.jobs) > 0 && ctx.unsupported == "" {
		runnable := -1
		for i, job := range ctx.jobs {
			if job.awaited.kind != pvPromise || job.awaited.props["status"].i != 0 {
				runnable = i
				break
			}
		}
		if runnable < 0 {
			ctx.unsupported = "pending external promise"
			break
		}
		job := ctx.jobs[runnable]
		ctx.jobs = slices.Delete(ctx.jobs, runnable, runnable+1)
		prev, depth := ctx.thisProps, ctx.moduleDepth
		ctx.thisProps, ctx.moduleDepth = job.receiver.props, job.moduleDepth
		if job.target.kind == pvPromise {
			ctx.runReaction(job)
		} else if job.receiver.kind == pvFunc {
			ctx.invoke(job.receiver, 0, job.args...)
		} else {
			ctx.runPandaMethod(job.method, 0, job, job.args...)
		}
		ctx.thisProps, ctx.moduleDepth = prev, depth
	}
}

func newPromise() pandaVal { return pandaVal{kind: pvPromise, props: map[string]pandaVal{}} }

// Lock in the first resolution even when adopting another pending promise.
func (ctx *pandaExecCtx) settlePromise(p, result pandaVal, rejected bool) {
	if p.props == nil || p.props["status"].i != 0 || p.props["following"].kind != pvUndef {
		return
	}
	if !rejected && result.kind == pvPromise {
		if p.identity() == result.identity() {
			rejected = true
			result = pandaVal{kind: pvStr, s: "promise resolved with itself"}
		} else {
			if len(ctx.jobs) >= 256 {
				ctx.unsupported = "promise job limit"
				return
			}
			p.props["following"] = result
			ctx.jobs = append(ctx.jobs, &arkContinuation{target: p, awaited: result})
			return
		}
	}
	status := int64(1)
	if rejected {
		status = 2
	}
	p.props["result"] = result
	p.props["status"] = pandaVal{kind: pvInt, i: status}
}

func (ctx *pandaExecCtx) promiseChain(p pandaVal, method string, args []pandaVal) pandaVal {
	if len(ctx.jobs) >= 256 {
		ctx.unsupported = "promise job limit"
		return pandaVal{}
	}
	job := &arkContinuation{awaited: p, target: newPromise(), moduleDepth: ctx.moduleDepth}
	switch method {
	case "then":
		if len(args) > 0 {
			job.success = args[0]
		}
		if len(args) > 1 {
			job.failure = args[1]
		}
	case "catch":
		if len(args) > 0 {
			job.failure = args[0]
		}
	default:
		ctx.unsupported = "unsupported Promise." + method
		return pandaVal{}
	}
	ctx.jobs = append(ctx.jobs, job)
	return job.target
}

func (ctx *pandaExecCtx) runReaction(job *arkContinuation) {
	delete(job.target.props, "following")
	result := job.awaited.props["result"]
	rejected := job.awaited.props["status"].i == 2
	fn := job.success
	if rejected {
		fn = job.failure
	}
	if fn.kind == pvFunc || fn.kind == pvBuiltin {
		result = ctx.dispatchArkCall(fn, pandaVal{}, []pandaVal{result}, 0)
		rejected = false
	}
	ctx.settlePromise(job.target, result, rejected)
}

func arkCallback(args []pandaVal, sync bool) ([]pandaVal, pandaVal) {
	if n := len(args); !sync && n > 0 && args[n-1].kind == pvFunc && args[n-1].fn != nil {
		return args[:n-1], args[n-1]
	}
	return args, pandaVal{}
}

func (ctx *pandaExecCtx) hostResult(method string, sync bool, callback, result pandaVal, code int64, message string) pandaVal {
	if sync {
		if code != 0 {
			ctx.unsupported = method + ": " + message
		}
		return result
	}
	var err pandaVal
	if code != 0 {
		err = pandaVal{kind: pvObj, s: "error", props: map[string]pandaVal{
			"name": {kind: pvStr, s: "BusinessError"}, "code": {kind: pvInt, i: code}, "message": {kind: pvStr, s: message},
		}}
	}
	if callback.kind == pvFunc {
		if len(ctx.jobs) >= 256 {
			ctx.unsupported = method + " callback job limit"
			return pandaVal{}
		}
		ctx.jobs = append(ctx.jobs, &arkContinuation{receiver: callback, args: []pandaVal{err, result}, moduleDepth: ctx.moduleDepth})
		return pandaVal{}
	}
	promise := newPromise()
	if code != 0 {
		result = err
	}
	ctx.settlePromise(promise, result, code != 0)
	return promise
}
