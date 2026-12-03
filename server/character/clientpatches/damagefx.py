# ============================================================================
#  GuriMoon client patch: hull-damage fire and crackle
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#  OnDamageStateChange drives Ship.SetDamageStateSingle (ship.py:350).  It
#  always fits res:/Emitter/Damage/fuel_low.blue once hull damage passes 20%
#  and never changes it: ship.py's emitterMap of low/med/high fuel, oxygen,
#  electric, radiation and plasma emitters -- each with its own fire or
#  crackle loop -- is dead code.  It also stops the emitter's audio on every
#  ship but your own.  Capsule.SetDamageStateSingle does use the map but stops
#  the audio on YOUR capsule only, and both maps name radiation_med/high.blue,
#  which do not exist (the files are radioactive_*).
#
#  Fixed: both pick low (20-60%), med (60-80%) or high (80%+) from the map by
#  the damage locator's type (fuel when the name carries none), swap the
#  emitter when the level changes, keep the audio for every hull -- at 40%
#  gain on other ships -- and use the radioactive_* files.  The unused takes
#  fire01.wav, firecrackle02.wav and firegas01.wav are rotated in with the
#  loops they match.
# ============================================================================

def _gm_damagefx():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    spaceObject = Import('spaceObject')
    Ship = spaceObject.Ship
    Capsule = spaceObject.Capsule
    if getattr(Ship, '_gmDmg', 0):
        return 0
    Ship._gmDmg = 1

    _dfMap = {}
    for (kind, fileKind) in (('fuel', 'fuel'), ('oxygen', 'oxygen'), ('electric', 'electric'),
                             ('radiation', 'radioactive'), ('plasma', 'plasma')):
        for lvl in ('low', 'med', 'high'):
            _dfMap[(lvl, kind)] = '%s_%s.blue' % (fileKind, lvl)
    _dfOrigShip = Ship.SetDamageStateSingle.im_func

    def _DFApply(self, health, _map=_dfMap, _snd=snd):
        targets = getattr(self, 'targets', None)
        if not targets:
            return
        damage = 1.0 - health
        loc = targets[0]
        if damage < 0.2:
            for locator in targets:
                for child in locator.children[:]:
                    if child.name == 'damageEmitter':
                        locator.children.remove(child)
            self.burning = False
            self._gmDmgLevel = None
            return
        lvl = 'high'
        if damage < 0.6:
            lvl = 'low'
        elif damage < 0.8:
            lvl = 'med'
        kind = loc.name.split('_')[-1].lower()
        if (lvl, kind) not in _map:
            kind = 'fuel'
        if getattr(self, '_gmDmgLevel', None) == (lvl, kind):
            return
        emitter = eve.rot.GetCopy('res:/Emitter/Damage/' + _map[(lvl, kind)])
        if emitter is None:
            return
        emitter.name = 'damageEmitter'
        if self.id != eve.session.shipid:
            for node in _snd.SoundNodes(emitter):
                node.gain = node.gain * 0.4
        for child in loc.children[:]:
            if child.name == 'damageEmitter':
                loc.children.remove(child)
        loc.children.append(emitter)
        self.burning = True
        self._gmDmgLevel = (lvl, kind)

    def _DFShip(self, health, _apply=_DFApply):
        try:
            _apply(self, health)
        except:
            import traceback
            traceback.print_exc()

    Ship.SetDamageStateSingle = _DFShip
    Capsule.SetDamageStateSingle = _DFShip

    F = 'res:/Sound/Fire/'
    for lvl in ('med', 'high'):
        snd.AddRetrack('res:/Emitter/Damage/fuel_%s.blue' % lvl, {'fire01b.wav': [F + 'fire01b.wav', F + 'fire01.wav']})
    for lvl in ('low', 'med', 'high'):
        snd.AddRetrack('res:/Emitter/Damage/oxygen_%s.blue' % lvl, {'firegas01+crackle06.wav': [F + 'firegas01+crackle06.wav', F + 'firegas01.wav']})
        snd.AddRetrack('res:/Emitter/Damage/electric_%s.blue' % lvl, {
            'firecrackle05.wav': [F + 'firecrackle05.wav', F + 'firecrackle02.wav'],
            'firecrackle06.wav': [F + 'firecrackle06.wav', F + 'firecrackle02.wav']})
    return 1
