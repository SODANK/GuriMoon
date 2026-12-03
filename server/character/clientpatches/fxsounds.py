# ============================================================================
#  GuriMoon client patch: module and warp effect sounds
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#  Effects whose sound the client ships but never plays:
#    - Shield booster: Effect2/ShieldBoosting.blue has no sound node; the
#      booster cue Sound/Module/ShieldBoost.wav is named only by an orphan
#      wrapper.  Now played on the ship each cycle.
#    - Energy neutralizer: effects.EnergyDestabilization points __gfx__ at
#      EnergyVampire.blue, which is silent, while Effect2/EnergyDestabiliser.blue
#      (beam plus EnergyDest.ogg) sits unused.  Now loads that one, falling
#      back to the old graphic if it will not build.
#    - Nosferatu: EnergyVampire.blue is silent.  Now EnergyDest.ogg on the
#      source and the unused energydestthud.ogg on the target.
#    - Missile launch: effects.MissileDeployment plays the launch flash and
#      sound only for the ball the camera is looking at.  Now for any ship
#      within 40 km.
#    - Other ships' warps: effects.Warping plays warpStart / warpCrack for
#      your own ship only.  Now positional on any ship warping within 40 km.
#    - Ship scanner: effects.ShipScan's Effect2/ShipScan.blue is in no archive,
#      so the effect never builds.  Now stands in CargoScan.blue with the
#      unused scanner_02c / 02d / 03c takes.
#    - Modules whose effect class is silent or absent: capacitor booster
#      (powerbooster1.ogg), ECM burst (ecm02.ogg), armor hardener
#      (KineticDampening.ogg), cynosural field (jumpgatemixb05.wav).
#    - Wrong extensions: warpStart / warpWind / warpCrack name .mp3 / .wav
#      media that ship as warp02ast.ogg, airflight06ast.ogg, warpfx01.ogg
#      (cmd/audiorestore substituted generic warp WAVs; the originals are
#      back), powerBooster, minorImpact and warpSparks likewise.
#    - Photon smartbomb reused the graviton sound; smartbombphoton01b.ogg
#      was never wired.
# ============================================================================

def _gm_fxsounds():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    effects = Import('effects')
    svc = Import('svc')
    if getattr(effects.ShieldBoosting, '_gmFx', 0):
        return 0
    effects.ShieldBoosting._gmFx = 1
    _fxDestiny = effects.Warping.Start.im_func.func_globals['destiny']
    _fxState = effects.MissileDeployment.Start.im_func.func_globals['state']

    def _FXAfter(klass, meth, after):
        orig = getattr(klass, meth).im_func

        def wrapped(self, duration=-1, _orig=orig, _after=after):
            ret = _orig(self, duration)
            try:
                _after(self)
            except:
                import traceback
                traceback.print_exc()
            return ret
        setattr(klass, meth, wrapped)

    def _FXBall(ballID):
        return eve.LocalSvc('michelle').GetBall(ballID)

    # -- shield booster ----------------------------------------------------
    def _FXShield(self, _snd=snd, _ball=_FXBall):
        ball = _ball(self.ballIDs[0])
        if ball is None:
            return
        gain = 0.35
        if ball.id == eve.session.shipid:
            gain = 0.5
        _snd.Play(ball, 'res:/Sound/Module/ShieldBoost.wav', gain, 2500.0, maxDist=30000.0)

    _FXAfter(effects.ShieldBoosting, 'Start', _FXShield)
    _FXAfter(effects.ShieldBoosting, 'Repeat', _FXShield)

    # -- neutralizer -------------------------------------------------------
    _fxNeutOrigPrepare = effects.EnergyDestabilization.Prepare.im_func

    def _FXNeutPrepare(self, _orig=_fxNeutOrigPrepare):
        self.__gfx__ = 'res:/Model/Effect2/EnergyDestabiliser.blue'
        try:
            return _orig(self)
        except:
            import sys
            sys.exc_clear()
            self.__gfx__ = 'res:/Model/Effect2/EnergyVampire.blue'
            return _orig(self)

    def _FXNeutSound(self, _snd=snd):
        if self.gfx is None:
            return
        for node in _snd.SoundNodes(self.gfx):
            node.Stop()
            node.Play()

    effects.EnergyDestabilization.Prepare = _FXNeutPrepare
    _FXAfter(effects.EnergyDestabilization, 'Start', _FXNeutSound)
    _FXAfter(effects.EnergyDestabilization, 'Repeat', _FXNeutSound)

    # -- nosferatu ---------------------------------------------------------
    def _FXNos(self, _snd=snd, _ball=_FXBall):
        src = _ball(self.ballIDs[0])
        dst = _ball(self.ballIDs[1])
        if src is not None:
            _snd.Play(src, 'res:/Sound/Effect/EnergyDest.ogg', 0.4, 3000.0, maxDist=40000.0)
        if dst is not None:
            _snd.Play(dst, 'res:/Sound/Effect/energydestthud.ogg', 0.5, 3000.0, maxDist=40000.0)

    _FXAfter(effects.EnergyVampire, 'Start', _FXNos)
    _FXAfter(effects.EnergyVampire, 'Repeat', _FXNos)

    # -- missile launch for any nearby ship ------------------------------
    def _FXMissile(self, _snd=snd, _ball=_FXBall, S=_fxState):
        shipID = self.ballIDs[0]
        if shipID == eve.LocalSvc('state').GetExclState(S.lookingAt):
            return  # the original already played it
        ball = _ball(shipID)
        if ball is None or self.gfxModel is None:
            return
        d = _snd.Dist(ball)
        if d is None or d > 40000.0:
            return
        self.PlayOldAnimations(self.gfxModel)

    _FXAfter(effects.MissileDeployment, 'Start', _FXMissile)
    _FXAfter(effects.MissileDeployment, 'Repeat', _FXMissile)

    # -- other ships' warps ------------------------------------------------
    def _FXWarpCrack(ball, _snd=snd, _destiny=_fxDestiny):
        _snd.blue.pyos.synchro.Sleep(2500)
        try:
            if getattr(ball, 'mode', None) == _destiny.DSTBALL_WARP:
                _snd.Play(ball, 'res:/Sound/Effect/warpfx01.ogg', 0.45, 6000.0, maxDist=60000.0)
        except:
            import traceback
            traceback.print_exc()

    def _FXWarp(self, _snd=snd, _crack=_FXWarpCrack):
        if getattr(self, 'warpType', '') != 'other':
            return
        ball = getattr(self, 'ball', None)
        if ball is None:
            return
        if _snd.Play(ball, 'res:/Sound/Effect/warp02ast.ogg', 0.35, 4000.0, key=('warp', ball.id), cooldown=5.0, maxDist=40000.0, life=20000) is not None:
            _snd.uthread.new(_crack, ball)

    _FXAfter(effects.Warping, 'Start', _FXWarp)

    # -- modules with no sound of their own -------------------------------
    _fxGroups = {
        76: ('res:/Sound/Effect/powerbooster1.ogg', 0.5, 2500.0),        # Capacitor Booster
        80: ('res:/Sound/Effect/ecm02.ogg', 0.6, 6000.0),                # ECM Burst
        328: ('res:/Sound/Effect/KineticDampening.ogg', 0.3, 2000.0),    # Armor Hardener
        658: ('res:/Sound/Jumpgate/jumpgatemixb05.wav', 0.7, 15000.0),   # Cynosural Field
    }
    _fxOrigFX = svc.FxSequencer.OnSpecialFX.im_func

    def _FXOnSpecialFX(self, shipID, moduleID, moduleTypeID, targetID, otherTypeID, area, guid, isOffensive, start, active, duration=-1, repeat=None, startTime=None, _orig=_fxOrigFX, _groups=_fxGroups, _snd=snd):
        _orig(self, shipID, moduleID, moduleTypeID, targetID, otherTypeID, area, guid, isOffensive, start, active, duration, repeat, startTime)
        try:
            if start == 1 and moduleTypeID and guid not in self.disabledGuids:
                ent = _groups.get(cfg.invtypes.Get(moduleTypeID).groupID)
                if ent is not None:
                    ball = eve.LocalSvc('michelle').GetBall(shipID)
                    if ball is not None:
                        _snd.Play(ball, ent[0], ent[1], ent[2], key=('mod', moduleID), cooldown=1.0, maxDist=ent[2] * 3.0)
        except:
            import traceback
            traceback.print_exc()

    svc.FxSequencer.OnSpecialFX = _FXOnSpecialFX

    # -- media fixes on load ----------------------------------------------
    snd.AddRetrack('res:/Sound/Effect/warpStart.blue', {
        'warp02ast.mp3': 'res:/Sound/Effect/warp02ast.ogg',
        'warpstrt1.wav': 'res:/Sound/Effect/warp02ast.ogg'})
    snd.AddRetrack('res:/Sound/Effect/warpWind.blue', {
        'airflight06ast.mp3': 'res:/Sound/Effect/airflight06ast.ogg',
        'warpwindloop01.wav': 'res:/Sound/Effect/airflight06ast.ogg'})
    snd.AddRetrack('res:/Sound/Effect/warpCrack.blue', {
        'warpfx01.wav': 'res:/Sound/Effect/warpfx01.ogg'})
    snd.AddRetrack('res:/Model/Effect/powerBooster.blue', {
        'powerbooster1.wav': 'res:/Sound/Effect/powerbooster1.ogg'})
    snd.AddRetrack('res:/Model/Effect/minorImpact.blue', {
        'minorimpact.wav': 'res:/Sound/Effect/minorImpact.ogg'})
    snd.AddRetrack('res:/Model/Global/warpSparks.blue', {
        'warpsparks.wav': 'res:/Sound/Effect/warpSparks.ogg'})
    snd.AddRetrack('res:/Model/Effect2/Smartbomb/Smartbomb_Photon.blue', {
        'smartbombgraviton01b.ogg': 'res:/Sound/Explosion/smartbombphoton01b.ogg'})
    _fxScan = ['res:/Sound/Module/scanner_02c.ogg', 'res:/Sound/Module/scanner_02d.ogg', 'res:/Sound/Module/scanner_03c.ogg']
    snd.aliases['res:/model/effect2/shipscan.blue'] = 'res:/Model/Effect2/CargoScan.blue'
    snd.AddRetrack('res:/Model/Effect2/ShipScan.blue', {'scanner_01b.ogg': _fxScan})
    snd.AddRetrack('res:/Model/Effect/ShipScan.blue', {'scanner_02d.ogg': _fxScan})
    return 1
