# ============================================================================
#  GuriMoon client patch: Ctrl+click lock in space
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set().  Returns 1 when applied, 0 when already in place.
#
#  targetMgr.TryLockTarget calls LockTarget, which blocks on dogmaLM.AddTarget
#  until it answers.  The server holds that answer for the whole lock time
#  (cmd/gurimoon/bound_targets.go: the client keeps its "targeting" bracket
#  until AddTarget returns or raises).  Two of the three Ctrl+click callers
#  already run on their own tasklet: the overview row (UI_CLICK is in
#  uthreadedEvents) and a bracket (BracketChild.OnMouseUp -> uthread.new).
#  The third, Ctrl+click on a model in space (navigation.InflightNav._OnMouseUp),
#  runs inside the UI's MouseUp dispatch, which is not uthreaded.  The UI
#  stalls there for the lock time, so the bracket spinner and countdown never
#  draw, and the lock is already done when the call returns.
#
#  Fixed: TryLockTarget runs the original on a tasklet of its own, as the
#  bracket path does.  A second Ctrl+click on the same item still returns at
#  once: the first tasklet puts the item in the targeting list before it
#  blocks on the server.
# ============================================================================

def _gm_ctrllock():
    svc = Import('svc')

    _clOrig = svc.target.TryLockTarget.im_func
    if _clOrig.func_name == '_CLTryLockTarget':
        return 0  # an earlier push in this client process
    _clUthread = _clOrig.func_globals['uthread']

    def _CLTryLockTarget(self, itemID, _orig=_clOrig, _uthread=_clUthread):
        _uthread.new(_orig, self, itemID).context = 'targetMgr::TryLockTarget'

    svc.target.TryLockTarget = _CLTryLockTarget
    return 1
