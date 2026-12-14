# ============================================================================
#  GuriMoon client patch: UI cues the client ships but never fires
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#  eveMessages carries audio rows that no client code names, and
#  res/sound/ui holds cues that no row names.  Each is hooked where it fits:
#
#    click            xtriui buttons send eve.Message('click'), which has no
#                     row (a not-found stack trace per click).  Now plays one
#                     of the unused click004-007 / sel001-004 takes.
#    SpeedUp/SlowDown form.ShipUI.SetSpeed, when the wanted speed changes.
#    SpeedZero        form.ShipUI.StopShip, when the ship was under way.
#    ThreatAdd        svc.target.OnTargetByOther, a new ship locking you, with
#                     the unused ontargetwarning02.wav.
#    OnGotMessage     svc.inbox.OnMessage, new mail for you.
#    ChatTxt.wav      svc.LSC.OnLSC, a line from someone else in a private chat.
#    RadarZoomIn/Out  svc.tactical.ZoomIn / ZoomOut.
#    ProgressStart/Stop  svc.loading, when its (stubbed) progress sound starts
#                     and stops.
#    OnTabClick       xtriui.Tab, clicking a tab that is not selected.
#    OnWndDock        xtriui.DockWindow, a dragged window snapping to an edge
#                     or stacking onto another.
#    ModuleFit/Unfit  svc.invCache.OnItemChange, a module entering or leaving
#                     a fitting slot; turrets add fittrtsml/med/lrg by size.
#    ammosml/med/lrg  the same, a charge loaded into a slot.
#    miningsuccess    the same, ore arriving in your cargo in space.
#    mineraldrop      the same, minerals arriving in your hangar.
#    <svc>Header      svc.station._LoadSvc, the service title cue after a
#                     station service opens (LoadSvc_* and *BtnEnter already
#                     fire; the headers never did).
#    missilebeep0-10  a missile locked on your ship, faster and higher as it
#                     closes.
#    heavywarning02   your hull dropping below 25%.
#    voc/warpingtostargate  svc.space.WarpDestination, a warp ordered to a
#                     stargate.
# ============================================================================

def _gm_uisfx():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    svc = Import('svc')
    form = Import('form')
    xtriui = Import('xtriui')
    if getattr(svc.target, '_gmUiSfx', 0):
        return 0
    svc.target._gmUiSfx = 1
    U = 'res:/Sound/UI/'

    def _UIGuard(fn, *args):
        try:
            fn(*args)
        except:
            import traceback
            traceback.print_exc()

    # -- click: the row that never existed -------------------------------
    clicks = []
    for n in ('004d', '004e', '004f', '005a', '005c', '005f', '005g',
              '006a', '006c', '006g', '007a', '007f', '007g'):
        clicks.append(U + 'click%s.wav' % n)
    for n in range(1, 5):
        clicks.append(U + 'sel00%d.wav' % n)
    clicks.append(U + 'listentryclick05.wav')

    class _UIMessage:
        def __init__(self, orig, snd, clicks):
            self.orig = orig
            self.snd = snd
            self.clicks = clicks

        def __call__(self, *args, **kw):
            if args and args[0] == 'click' and len(args) == 1 and not kw:
                self.snd.Play2D(self.clicks, -1.0, key='click', cooldown=0.05)
                return None
            return self.orig(*args, **kw)

    if not isinstance(getattr(eve, 'Message', None), _UIMessage) and not getattr(eve.Message, '_gmUi', 0):
        m = _UIMessage(eve.Message, snd, clicks)
        m._gmUi = 1
        eve.Message = m

    # -- speed -----------------------------------------------------------
    _uiOrigSetSpeed = form.ShipUI.SetSpeed.im_func
    _uiOrigStop = form.ShipUI.StopShip.im_func

    def _UISpeedCue(prev, new, _snd=snd):
        if prev is None or new is None or new <= 0.0:
            return
        if new > prev + 0.001:
            _snd.Say('SpeedUp', key='speedcue', cooldown=0.3)
        elif new < prev - 0.001:
            _snd.Say('SlowDown', key='speedcue', cooldown=0.3)

    def _UISetSpeed(self, speed, initing=0, _orig=_uiOrigSetSpeed, _cue=_UISpeedCue, _guard=_UIGuard):
        prev = getattr(self, 'wantedspeed', None)
        ret = _orig(self, speed, initing)
        if not initing:
            _guard(_cue, prev, getattr(self, 'wantedspeed', None))
        return ret

    def _UIStopShip(self, *args):
        prev = getattr(self, 'wantedspeed', None)
        ret = _uiOrigStop(self, *args)
        try:
            if prev and prev > 0.0:
                snd.Say('SpeedZero', cooldown=1.0)
        except:
            import traceback
            traceback.print_exc()
        return ret

    form.ShipUI.SetSpeed = _UISetSpeed
    form.ShipUI.StopShip = _UIStopShip

    # -- being locked ------------------------------------------------------
    _uiOrigTBO = svc.target.OnTargetByOther.im_func

    def _UITargetByOther(self, otherID, _orig=_uiOrigTBO, _snd=snd, U=U):
        fresh = otherID not in getattr(self, 'targetedBy', [])
        ret = _orig(self, otherID)
        try:
            if fresh and otherID != eve.session.shipid:
                _snd.Say('ThreatAdd', key=('threat', otherID), cooldown=2.0)
                _snd.Play2D(U + 'ontargetwarning02.wav', 0.6, key='threatwarn', cooldown=1.5)
        except:
            import traceback
            traceback.print_exc()
        return ret

    svc.target.OnTargetByOther = _UITargetByOther

    # -- mail and private chat --------------------------------------------
    _uiOrigMail = svc.inbox.OnMessage.im_func

    def _UIMail(self, recipients, messageID, senderID, subject, created, _orig=_uiOrigMail, _snd=snd):
        ret = _orig(self, recipients, messageID, senderID, subject, created)
        try:
            if eve.session.charid in recipients and senderID != eve.session.charid and messageID not in getattr(self, 'deleted', []):
                _snd.Say('OnGotMessage', cooldown=2.0)
        except:
            import traceback
            traceback.print_exc()
        return ret

    svc.inbox.OnMessage = _UIMail

    _uiOrigLSC = svc.LSC.OnLSC.im_func

    def _UIChat(self, channelID, estimatedMemberCount, method, who, args, _orig=_uiOrigLSC, _snd=snd, U=U):
        try:
            if method == 'SendMessage':
                whoCharID = who[2]
                if type(whoCharID) not in (type(0), type(0L)):
                    whoCharID = whoCharID[0]
                ch = self.channels.get(channelID, None)
                if whoCharID != eve.session.charid and ch is not None and getattr(ch.info, 'temporary', 0) and not self.IsBlocked(whoCharID):
                    _snd.Play2D(U + 'ChatTxt.wav', -1.0, key='chattxt', cooldown=1.5)
        except:
            import traceback
            traceback.print_exc()
        return _orig(self, channelID, estimatedMemberCount, method, who, args)

    svc.LSC.OnLSC = _UIChat

    # -- tactical zoom -----------------------------------------------------
    def _UIZoom(name, key, _snd=snd):
        orig = getattr(svc.tactical, name).im_func

        def wrapped(self, *args):
            ret = orig(self, *args)
            if eve.session.solarsystemid and eve.session.shipid:
                _snd.Say(key, key='radarzoom', cooldown=0.15)
            return ret
        setattr(svc.tactical, name, wrapped)

    _UIZoom('ZoomIn', 'RadarZoomIn')
    _UIZoom('ZoomOut', 'RadarZoomOut')

    # -- progress window ---------------------------------------------------
    _uiOrigProg = svc.loading.ProgressWnd.im_func
    _uiOrigStopSnd = svc.loading.StopSound.im_func

    def _UIProgress(self, title='Loading', strng='', portion=1, total=1, explicitSound=0, abortFunc=None, useMorph=1, _orig=_uiOrigProg, _snd=snd):
        was = getattr(self, 'soundStarted', 0)
        ret = _orig(self, title, strng, portion, total, explicitSound, abortFunc, useMorph)
        if not was and getattr(self, 'soundStarted', 0):
            _snd.Say('ProgressStart', key='progress', cooldown=0.5)
        return ret

    def _UIStopSound(self, _orig=_uiOrigStopSnd, _snd=snd):
        was = getattr(self, 'soundStarted', 0)
        ret = _orig(self)
        if was:
            _snd.Say('ProgressStop', key='progressstop', cooldown=0.5)
        return ret

    svc.loading.ProgressWnd = _UIProgress
    svc.loading.StopSound = _UIStopSound

    # -- tabs and window docking ------------------------------------------
    _uiOrigTab = xtriui.Tab._OnClick.im_func

    def _UITab(self, *args):
        try:
            if not getattr(self, 'selecting', 0) and not self.IsSelected():
                snd.Say('OnTabClick', key='tabclick', cooldown=0.1)
        except:
            import traceback
            traceback.print_exc()
        return _uiOrigTab(self, *args)

    xtriui.Tab._OnClick = _UITab

    _uiOrigUp = xtriui.DockWindow._OnMouseUp.im_func

    def _UIWndUp(self, *args):
        dragging = getattr(self, 'dragging', 0) or getattr(self, 'dragInited', 0)
        hadStack = getattr(self.sr, 'stack', None) is not None
        pos = (self.left, self.top)
        ret = _uiOrigUp(self, *args)
        try:
            if dragging and not getattr(self, 'destroyed', 0):
                stacked = not hadStack and getattr(self.sr, 'stack', None) is not None
                if stacked or (self.left, self.top) != pos:
                    snd.Say('OnWndDock', key='wnddock', cooldown=0.3)
        except:
            import traceback
            traceback.print_exc()
        return ret

    xtriui.DockWindow._OnMouseUp = _UIWndUp

    # -- fitting, charges, ore, minerals ----------------------------------
    C = {}
    for (name, dflt) in (('flagLoSlot0', 11), ('flagMedSlot0', 19), ('flagHiSlot0', 27),
                         ('flagRigSlot0', 92), ('flagCargo', 5), ('flagHangar', 4),
                         ('categoryModule', 7), ('categoryCharge', 8), ('categoryAsteroid', 25),
                         ('groupMineral', 18), ('ixQuantity', None), ('ixLocationID', None), ('ixFlag', None)):
        C[name] = getattr(const, name, dflt)
    _uiSizes = {1: 'sml', 2: 'med', 3: 'lrg', 4: 'lrg'}

    def _UISlot(flag, C=C):
        for (base, label) in ((C['flagLoSlot0'], 'Low'), (C['flagMedSlot0'], 'Medium'),
                              (C['flagHiSlot0'], 'High'), (C['flagRigSlot0'], 'Rig')):
            if base <= flag < base + 8:
                return '%s Slot %d' % (label, flag - base + 1)
        return None

    def _UIItemCue(item, change, _snd=snd, C=C, U=U, _slot=_UISlot, _sizes=_uiSizes):
        ixQ = C['ixQuantity']
        ixL = C['ixLocationID']
        ixF = C['ixFlag']
        shipID = eve.session.shipid
        oldLoc = change.get(ixL, item.locationID)
        oldFlag = change.get(ixF, item.flag)
        oldQty = change.get(ixQ, item.quantity)
        nowSlot = None
        if shipID and item.locationID == shipID:
            nowSlot = _slot(item.flag)
        wasSlot = None
        if shipID and oldLoc == shipID:
            wasSlot = _slot(oldFlag)
        t = cfg.invtypes.Get(item.typeID)
        cat = cfg.invgroups.Get(t.groupID).categoryID
        if nowSlot and not wasSlot:
            if cat == C['categoryCharge']:
                size = _sizes.get(getattr(eve.LocalSvc('godma').GetType(item.typeID), 'chargeSize', 2), 'med')
                _snd.Play2D(U + 'ammo%s.wav' % size, -1.0, key='ammo', cooldown=0.3)
            elif cat == C['categoryModule']:
                eve.Message('ModuleFit', {'item': t.typeName, 'slot': nowSlot})
                size = _sizes.get(getattr(eve.LocalSvc('godma').GetType(item.typeID), 'chargeSize', 0))
                if size:
                    _snd.Play2D(U + 'fittrt%s.wav' % size, -1.0, key='fittrt', cooldown=0.3)
            return
        if wasSlot and not nowSlot and cat == C['categoryModule']:
            eve.Message('ModuleUnfit', {'item': t.typeName, 'slot': wasSlot})
            return
        grew = (ixQ in change and item.quantity > oldQty)
        arrived = (ixL in change and oldLoc != item.locationID)
        if cat == C['categoryAsteroid'] and shipID and item.locationID == shipID and item.flag == C['flagCargo'] \
                and eve.session.solarsystemid and not eve.session.stationid:
            fromBall = arrived and eve.LocalSvc('michelle').GetBall(oldLoc) is not None
            if grew or (arrived and not fromBall):
                _snd.Play2D(U + 'miningsuccess.wav', 0.6, key='miningsuccess', cooldown=1.0)
            return
        if t.groupID == C['groupMineral'] and eve.session.stationid and item.locationID == eve.session.stationid \
                and (grew or arrived):
            _snd.Play2D(U + 'mineraldrop.wav', -1.0, key='mineraldrop', cooldown=1.0)

    _uiOrigItem = svc.invCache.OnItemChange.im_func

    def _UIItemChange(self, item, change, _orig=_uiOrigItem, _cue=_UIItemCue, _guard=_UIGuard):
        ret = _orig(self, item, change)
        _guard(_cue, item, change)
        return ret

    svc.invCache.OnItemChange = _UIItemChange

    # -- station service headers ------------------------------------------
    _uiOrigLoadSvc = svc.station._LoadSvc.im_func

    def _UILoadSvc(self, inout, service=None, _orig=_uiOrigLoadSvc):
        ret = _orig(self, inout, service)
        if inout == 1 and service:
            try:
                eve.Message('%sHeader' % service, ignoreNotFound=1)
            except:
                import traceback
                traceback.print_exc()
        return ret

    svc.station._LoadSvc = _UILoadSvc

    # -- hull warning ------------------------------------------------------
    _uiHull = {}
    _uiOrigDmg = svc.space.OnDamageStateChange.im_func

    def _UIDamage(self, shipID, damageState, _orig=_uiOrigDmg, _hull=_uiHull, _snd=snd, U=U):
        ret = _orig(self, shipID, damageState)
        try:
            if shipID == eve.session.shipid and damageState and len(damageState) > 2:
                hull = damageState[2]
                if type(hull) in (type(0.0), type(0), type(0L)):
                    prev = _hull.get(shipID)
                    if hull < 0.25 and (prev is None or prev >= 0.25):
                        _snd.Play2D(U + 'heavywarning02.ogg', -1.0, key='hullwarn', cooldown=15.0)
                    _hull.clear()
                    _hull[shipID] = hull
        except:
            import traceback
            traceback.print_exc()
        return ret

    svc.space.OnDamageStateChange = _UIDamage

    # -- warping to a stargate --------------------------------------------
    _uiOrigWarpDest = svc.space.WarpDestination.im_func

    def _UIWarpDest(self, celestialID, bookmarkID, gangMemberID, _orig=_uiOrigWarpDest, _snd=snd, U=U):
        ret = _orig(self, celestialID, bookmarkID, gangMemberID)
        try:
            if celestialID:
                bp = eve.LocalSvc('michelle').GetBallpark()
                slim = None
                if bp is not None:
                    slim = bp.GetInvItem(celestialID)
                if slim is not None and slim.groupID == const.groupStargate:
                    _snd.Play2D(U + 'voc/warpingtostargate.ogg', -1.0, key='warpgatevoc', cooldown=5.0)
        except:
            import traceback
            traceback.print_exc()
        return ret

    svc.space.WarpDestination = _UIWarpDest

    # -- inbound missile beeper -------------------------------------------
    def _UIMissileLoop(_snd=snd, U=U):
        blue = _snd.blue
        cands = []
        nextScan = 0
        nextBeep = 0
        while 1:
            try:
                blue.pyos.synchro.Sleep(100)
                shipID = eve.session.shipid
                if not shipID or not eve.session.solarsystemid or not _snd.Enabled():
                    cands = []
                    blue.pyos.synchro.Sleep(900)
                    continue
                michelle = eve.LocalSvc('michelle')
                bp = michelle.GetBallpark()
                ego = michelle.GetBall(shipID)
                if bp is None or ego is None:
                    cands = []
                    continue
                now = blue.os.GetTime()
                if now >= nextScan:
                    nextScan = now + 5000000L
                    cands = []
                    for ballID in bp.balls.keys():
                        ball = michelle.GetBall(ballID)
                        if ball is None or getattr(ball, '__guid__', '') != 'spaceObject.Missile':
                            continue
                        if getattr(ball, 'targetId', None) == shipID or getattr(ball, 'followId', None) == shipID:
                            cands.append(ballID)
                if not cands or now < nextBeep:
                    continue
                epos = ego.GetVectorAt(now)
                best = None
                for ballID in cands:
                    ball = michelle.GetBall(ballID)
                    if ball is None:
                        continue
                    d = (ball.GetVectorAt(now) - epos).Length() - ego.radius
                    if best is None or d < best:
                        best = d
                if best is None:
                    continue
                if best < 0.0:
                    best = 0.0
                if best > 30000.0:
                    best = 30000.0
                idx = int(10.0 * (1.0 - best / 30000.0))
                _snd.Play2D(U + 'missilebeep/missilebeep%d.wav' % idx, 0.5)
                nextBeep = now + long((150.0 + best / 30000.0 * 850.0) * 10000.0)
            except:
                import traceback
                traceback.print_exc()
                cands = []
                blue.pyos.synchro.Sleep(5000)

    snd.uthread.new(_UIMissileLoop).context = 'gm::missileBeep'
    return 1
