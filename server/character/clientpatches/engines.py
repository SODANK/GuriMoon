# ============================================================================
#  GuriMoon client patch: other ships' engines are audible
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#  Ship.FitBoosters (ship.py:259-273) loads the hull's engine loop
#  res:/Sound/Thruster/<booster>_l|_lc|_lb.blue for every ship, then sets its
#  gain to 0.2 for your own ship and 0.0 for everyone else -- so no other
#  pilot's engines are ever heard.  Its volume follows ship.gainCurve, which
#  starts flat at zero and is only raised by effects.BoosterShort, and the
#  client raises that locally (spaceMgr.OnBallparkCall) only for the ball the
#  camera is looking at.  EntityShip.FitBoosters (NPCs) fits the glow and no
#  sound at all.
#
#  Fixed:
#    - other pilots' engines get gain 0.08-0.2 by hull radius and a range of
#      about 2-4 km, so they fall off with distance and a gang does not drown
#      your own engine out;
#    - Orbit / GotoDirection / GotoPoint / FollowBall burst the engines of any
#      ship within 15 km, not just the one being looked at;
#    - a 4 Hz tasklet holds a hum floor proportional to speed / maxVelocity on
#      the nearest 8 other ships, so a cruising ship keeps an engine note
#      after the 8 s BoosterShort ramp has decayed;
#    - NPC hulls get the same engine loop as players; frigate-sized NPCs use
#      the unused thruster02loop a-j takes (one per hull) instead;
#    - booster_green_c02a, an unused alternate cruiser take, is rotated in
#      with booster_green_c01a.
# ============================================================================

def _gm_engines():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    svc = Import('svc')
    spaceObject = Import('spaceObject')
    Ship = spaceObject.Ship
    EntityShip = spaceObject.EntityShip

    _enOrigFit = Ship.FitBoosters.im_func
    if _enOrigFit.func_name == '_ENFitBoosters':
        return 0
    _enG = _enOrigFit.func_globals
    _enDestiny = _enG['destiny']
    _enBlue = _enG['blue']
    _enUthread = snd.uthread
    _enState = svc.space.OnBallparkCall.im_func.func_globals['state']

    def _ENGain(radius):
        g = 0.08 + radius / 2500.0
        if g > 0.2:
            g = 0.2
        return g

    def _ENRange(radius):
        return 1800.0 + radius * 7.0

    def _ENQuiet(node, ball, _gain=_ENGain, _range=_ENRange):
        r = getattr(ball, 'radius', 50.0)
        node.gain = _gain(r)
        try:
            node.range = _range(r)
        except:
            pass

    # -- player ships ------------------------------------------------------
    def _ENFitBoosters(self, _orig=_enOrigFit, _quiet=_ENQuiet):
        ret = _orig(self)
        try:
            if self.id != eve.session.shipid and getattr(self, 'boosterSound', None) is not None:
                _quiet(self.boosterSound.children[0], self)
        except:
            import traceback
            traceback.print_exc()
        return ret

    Ship.FitBoosters = _ENFitBoosters

    # -- NPC hulls ---------------------------------------------------------
    _enOrigEntFit = EntityShip.FitBoosters.im_func
    _enLoops = []
    for c in 'abcdefghij':
        _enLoops.append('res:/Sound/Thruster/thruster02loop%s.wav' % c)

    def _ENEntFitBoosters(self, graphicID, _orig=_enOrigEntFit, _quiet=_ENQuiet, _loops=_enLoops, _snd=snd, _blue=_enBlue):
        ret = _orig(self, graphicID)
        try:
            if getattr(self, 'boosterSound', None) is not None or self.model is None:
                return ret
            r = getattr(self, 'radius', 50.0)
            suffix = '_l'
            if r >= 250.0:
                suffix = '_lb'
            elif r >= 60.0:
                suffix = '_lc'
            path = 'res:/Sound/Thruster/' + self.boosterType + suffix + '.blue'
            f = _blue.ResFile()
            if not f.Open(path):
                path = 'res:/Sound/Thruster/booster_blue' + suffix + '.blue'
            del f
            soundFile = eve.rot.GetCopy(path)
            if r < 60.0:
                loop = _snd.Pick(_loops)
                for node in _snd.SoundNodes(soundFile):
                    for track in _snd.Tracks(node):
                        track.audiofile = loop
            soundFile.translation.SetXYZ(0.0, 0.0, r / 4.0)
            self.boosterSound = soundFile
            self.boosterAniMats = getattr(self, 'boosterAniMats', [])
            node = soundFile.children[0]
            node.autoplay = 1
            _quiet(node, self)
            for lodgroup in self.model.children:
                lodgroup.children.append(soundFile)
            self.BoosterUpdate([[0.0, 0.0], [1.0, 0.0]])
        except:
            import traceback
            traceback.print_exc()
        return ret

    if not hasattr(EntityShip, 'BoosterUpdate'):
        EntityShip.BoosterUpdate = Ship.BoosterUpdate.im_func
        EntityShip.SetBoosterPitch = Ship.SetBoosterPitch.im_func
        EntityShip.KillBooster = Ship.KillBooster.im_func
    EntityShip.FitBoosters = _ENEntFitBoosters

    snd.AddRetrack('res:/Sound/Thruster/booster_green_lc.blue', {
        'booster_green_c01a.ogg': ['res:/Sound/Thruster/booster_green_c01a.ogg', 'res:/Sound/Thruster/booster_green_c02a.ogg']})

    # -- nav bursts for any nearby ship -----------------------------------
    _enOrigCall = svc.space.OnBallparkCall.im_func
    _enNav = {'Orbit': 1, 'GotoDirection': 1, 'GotoPoint': 1, 'FollowBall': 1}

    def _ENOnBallparkCall(self, functionName, args, _orig=_enOrigCall, _nav=_enNav, _snd=snd, S=_enState):
        _orig(self, functionName, args)
        try:
            if functionName in _nav and args:
                ballID = args[0]
                if ballID != eve.LocalSvc('state').GetExclState(S.lookingAt):
                    ball = eve.LocalSvc('michelle').GetBall(ballID)
                    if ball is not None and getattr(ball, 'gainCurve', None) is not None:
                        d = _snd.EgoDist(ball)
                        if d is not None and d < 15000.0:
                            eve.LocalSvc('FxSequencer').OnSpecialFX(ballID, None, None, None, None, None, 'effects.BoosterShort', 0, 1, 0)
        except:
            import traceback
            traceback.print_exc()

    svc.space.OnBallparkCall = _ENOnBallparkCall

    # -- idle hum floor ----------------------------------------------------
    def _ENHum(_snd=snd, _blue=_enBlue, _destiny=_enDestiny):
        import math
        while 1:
            try:
                _blue.pyos.synchro.Sleep(250)
                bp = eve.LocalSvc('michelle').GetBallpark()
                if bp is None or not _snd.Enabled():
                    continue
                now = _blue.os.GetTime()
                near = []
                for ballID in bp.balls.keys():
                    if ballID == eve.session.shipid:
                        continue
                    ball = eve.LocalSvc('michelle').GetBall(ballID)
                    if ball is None or getattr(ball, 'boosterSound', None) is None:
                        continue
                    if getattr(ball, 'isCloaked', 0) > 0 or ball.mode == _destiny.DSTBALL_WARP:
                        continue
                    d = _snd.EgoDist(ball)
                    if d is None or d > 20000.0:
                        continue
                    near.append((d, ball))
                near.sort()
                for (d, ball) in near[:8]:
                    curve = ball.gainCurve
                    cur = curve.GetScalarAt(now)
                    maxV = getattr(ball, 'maxVelocity', 0.0)
                    frac = 0.0
                    if maxV > 0.0:
                        frac = math.sqrt(ball.vx * ball.vx + ball.vy * ball.vy + ball.vz * ball.vz) / maxV
                        if frac > 1.0:
                            frac = 1.0
                    target = 0.35 * frac
                    if cur < target - 0.05:
                        ball.BoosterUpdate([[0.0, cur], [1.0, target]])
                    elif cur > target + 0.1 and now - curve.start > 100000000L:
                        ball.BoosterUpdate([[0.0, cur], [2.0, target]])
            except:
                import traceback
                traceback.print_exc()
                _blue.pyos.synchro.Sleep(5000)

    _enUthread.new(_ENHum).context = 'gm::engineHum'
    return 1
