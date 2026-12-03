# ============================================================================
#  GuriMoon client patch: fly-by whooshes
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#  resSND.stuff ships 31 pass-by takes, res:/Sound/Effect/passby01*.ogg, and
#  nothing in the client, its .blue files or the server names any of them:
#  the build has no fly-by, doppler or proximity code at all.
#
#  Fixed: a 10 Hz tasklet watches ships, NPCs, capsules, drones and missiles
#  near the camera (the audio listener).  When one passes its closest point
#  to the camera -- distance stopped falling -- inside about 1.5 km plus its
#  radius, at more than 120 m/s relative to your own ship, a random take is
#  played on it: the short takes for missiles, drones and frigate-sized
#  hulls, the long ones for anything bigger.  Gain follows relative speed;
#  each ball gets one whoosh per 4 s.
# ============================================================================

def _gm_flyby():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    if getattr(snd, 'flyby', 0):
        return 0
    snd.flyby = 1

    _fbShort = []
    for c in ['b', 'c', 'e', 'g', 'h', 'i', 'l', 'p', 'r', 's']:
        _fbShort.append('res:/Sound/Effect/passby01%s.ogg' % c)
    _fbLong = []
    for c in ['d', 'f', 'j', 'k', 'm', 'n', 't', 'u', 'v', 'w', 'x', 'y', 'z',
              'ab', 'ac', 'ae', 'af', 'ag', 'ah', 'ai', 'aj']:
        _fbLong.append('res:/Sound/Effect/passby01%s.ogg' % c)
    _fbKinds = {'spaceObject.Ship': 1, 'spaceObject.EntityShip': 1, 'spaceObject.Capsule': 1,
                'spaceObject.CombatDrone': 2, 'spaceObject.CombatDroneLight': 2,
                'spaceObject.MiningDrone': 2, 'spaceObject.Missile': 3}

    def _FBLoop(_snd=snd, _short=_fbShort, _long=_fbLong, _kinds=_fbKinds):
        import math
        blue = _snd.blue
        prev = {}      # ballID -> (dist, dist before that)
        cands = []
        nextScan = 0
        while 1:
            try:
                blue.pyos.synchro.Sleep(100)
                if not _snd.Enabled():
                    prev = {}
                    continue
                michelle = eve.LocalSvc('michelle')
                bp = michelle.GetBallpark()
                if bp is None:
                    prev = {}
                    cands = []
                    continue
                cam = eve.triapp.tridev.scene.camera.pos
                now = blue.os.GetTime()
                if now >= nextScan:
                    nextScan = now + 10000000L
                    cands = []
                    for ballID in bp.balls.keys():
                        if ballID == eve.session.shipid or ballID < 0:
                            continue
                        ball = michelle.GetBall(ballID)
                        if ball is None or getattr(ball, 'model', None) is None:
                            continue
                        kind = _kinds.get(getattr(ball, '__guid__', ''), 0)
                        if not kind:
                            continue
                        if (ball.GetVectorAt(now) - cam).Length() < 8000.0:
                            cands.append((ballID, kind))
                ego = michelle.GetBall(eve.session.shipid)
                evx = 0.0
                evy = 0.0
                evz = 0.0
                if ego is not None:
                    evx = ego.vx
                    evy = ego.vy
                    evz = ego.vz
                seen = {}
                for (ballID, kind) in cands:
                    ball = michelle.GetBall(ballID)
                    if ball is None or getattr(ball, 'model', None) is None:
                        continue
                    seen[ballID] = 1
                    d = (ball.GetVectorAt(now) - cam).Length() - ball.radius
                    last = prev.get(ballID)
                    prev[ballID] = (d, last)
                    if last is None or last[1] is None:
                        continue
                    (d1, d2) = last
                    # d1 was the minimum: falling into it, rising out of it
                    if not (d2 > d1 and d >= d1):
                        continue
                    limit = 1500.0
                    if kind == 3:
                        limit = 600.0
                    if d1 > limit:
                        continue
                    rvx = ball.vx - evx
                    rvy = ball.vy - evy
                    rvz = ball.vz - evz
                    rel = math.sqrt(rvx * rvx + rvy * rvy + rvz * rvz)
                    if rel < 120.0:
                        continue
                    gain = rel / 900.0
                    if gain > 0.6:
                        gain = 0.6
                    if gain < 0.15:
                        gain = 0.15
                    gain = gain * (1.0 - d1 / (limit * 1.5))
                    takes = _short
                    if kind == 1 and ball.radius >= 60.0:
                        takes = _long
                    if kind == 3:
                        gain = gain * 0.6
                    _snd.Play(ball, takes, gain, 2500.0 + ball.radius * 4.0, key=('flyby', ballID), cooldown=4.0, life=12000)
                for ballID in prev.keys():
                    if ballID not in seen:
                        del prev[ballID]
            except:
                import traceback
                traceback.print_exc()
                prev = {}
                blue.pyos.synchro.Sleep(5000)

    snd.uthread.new(_FBLoop).context = 'gm::flyby'
    return 1
