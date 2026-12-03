# ============================================================================
#  GuriMoon client patch: turret, drone gun, POS gun and explosion sounds
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#    - Sound/Turret/sp4.blue -- the small-projectile tier-4 gun, and the gun
#      sound of every combat drone (combatDrone.py) -- is wired to the
#      medium-projectile takes mp4-1a..e.  Its own takes sp4-50ms8a..e ship
#      unused.  Rewired on load.
#    - POS guns are silent: effects2/turrets.StandardWeapon gives up on any
#      ball without a `fitted` attribute (PlayerOwnedStructure has none, and
#      the StructureSentryGun class is never mapped).  The gun's outburst and
#      impact wrappers are now played from its gfxTurretID, as turret.py
#      builds them for ships, each cycle.
#    - Turrets now spin up with the unused smallservoup.wav when a ship opens
#      fire after 10 s idle.
#    - Unused alternate takes rotated in: the miningneonmix01a..e / end set
#      for half the mining lasers, impact/le3e with le3d, impact1-3.wav into
#      the small hybrid/projectile impacts, and missile01a/b/d/e plus
#      piranha01a with missile01c in the entity explosions.
# ============================================================================

def _gm_turretsfx():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    effects = Import('effects')
    if getattr(effects.StandardWeapon, '_gmFx', 0):
        return 0
    effects.StandardWeapon._gmFx = 1
    T = 'res:/Sound/Turret/'

    # -- drone / sp4 gun ---------------------------------------------------
    m = {}
    for c in 'abcde':
        m['mp4-1%s.ogg' % c] = T + 'sp4-50ms8%s.ogg' % c
    snd.AddRetrack(T + 'sp4.blue', m)

    # -- mining lasers: half use the neon mix ----------------------------
    neon = {}
    for c in 'abcde':
        neon['im1-1%s.ogg' % c] = T + 'miningneonmix01%s.ogg' % c
    neon['im1-1end.ogg'] = T + 'miningneonmix01end.ogg'

    def _TSNeon(obj, path, _snd=snd, _m=neon):
        if _snd.random.random() < 0.5:
            _snd.Retrack(obj, _m)

    for p in ('im1.blue', 'im2.blue', 'Impact/im1.blue'):
        snd.AddRule(T + p, _TSNeon)

    # -- impact variants ---------------------------------------------------
    snd.AddRetrack(T + 'Impact/le3.blue', {'le3d.ogg': [T + 'Impact/le3d.ogg', T + 'Impact/le3e.ogg']})
    for p in ('sh2', 'sh3', 'sh4', 'sh5', 'sp5'):
        snd.AddRetrack(T + 'Impact/' + p + '.blue', {
            p + 'd.ogg': [T + 'Impact/' + p + 'd.ogg', T + 'impact1.wav', T + 'impact2.wav', T + 'impact3.wav']})

    # -- explosion variants ------------------------------------------------
    boom = ['res:/Sound/Explosion/missile01a.wav', 'res:/Sound/Explosion/missile01b.wav',
            'res:/Sound/Explosion/missile01c.wav', 'res:/Sound/Explosion/missile01d.wav',
            'res:/Sound/Explosion/missile01e.wav', 'res:/Sound/Explosion/piranha01a.wav']
    for p in ('small', 'medium', 'large', 'extralarge'):
        snd.AddRetrack('res:/Model/Effect/Explosion/entityExplode_%s.blue' % p, {'missile01c.wav': boom})

    # -- POS guns and servo spin-up ---------------------------------------
    _tsOrigStart = effects.StandardWeapon.Start.im_func
    _tsOrigRepeat = effects.StandardWeapon.Repeat.im_func

    _tsGfx = {}  # typeID -> turret url3D ('' when none)

    def _TSPosGun(self, _snd=snd, T=T, _cache=_tsGfx):
        ball = eve.LocalSvc('michelle').GetBall(self.ballIDs[0])
        if ball is None or hasattr(ball, 'fitted'):
            return
        if getattr(ball, '__guid__', '') != 'spaceObject.PlayerOwnedStructure':
            return
        slim = eve.LocalSvc('michelle').GetBallpark().GetInvItem(ball.id)
        if slim is None:
            return
        gfx = _cache.get(slim.typeID)
        if gfx is None:
            gfx = ''
            try:
                gid = eve.LocalSvc('godma').GetType(slim.typeID).gfxTurretID
                if gid:
                    gfx = cfg.evegraphics.Get(gid).url3D or ''
            except:
                import sys
                sys.exc_clear()
            _cache[slim.typeID] = gfx
        if len(gfx) < 4 or gfx[0:3] == 'res':
            return
        sat = gfx[1:4]
        _snd.PlayBlue(ball, T + sat + '.blue', maxDist=60000.0)
        target = eve.LocalSvc('michelle').GetBall(self.ballIDs[1])
        if target is not None:
            _snd.PlayBlue(target, T + 'Impact/' + sat + '.blue', maxDist=60000.0)

    def _TSServo(self, _snd=snd, T=T):
        ball = eve.LocalSvc('michelle').GetBall(self.ballIDs[0])
        if ball is None or not hasattr(ball, 'fitted'):
            return
        gain = 0.25
        if ball.id == eve.session.shipid:
            gain = 0.4
        _snd.Play(ball, T + 'smallservoup.wav', gain, 1500.0, key=('servo', ball.id), cooldown=10.0, maxDist=8000.0)

    def _TSStart(self, duration, _orig=_tsOrigStart, _pos=_TSPosGun, _servo=_TSServo):
        try:
            _servo(self)
        except:
            import traceback
            traceback.print_exc()
        ret = _orig(self, duration)
        try:
            _pos(self)
        except:
            import traceback
            traceback.print_exc()
        return ret

    def _TSRepeat(self, duration, _orig=_tsOrigRepeat, _pos=_TSPosGun):
        ret = _orig(self, duration)
        try:
            _pos(self)
        except:
            import traceback
            traceback.print_exc()
        return ret

    effects.StandardWeapon.Start = _TSStart
    effects.StandardWeapon.Repeat = _TSRepeat
    return 1
