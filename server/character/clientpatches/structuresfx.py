# ============================================================================
#  GuriMoon client patch: structure and world-object sounds
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.  Needs audiolib (_gmSnd).
#
#    - PlayerOwnedStructure plays its assembly / online / offline /
#      disassembly cues from res:/sound/deployables/, but Explode never plays
#      "CT explodingb.ogg" / "POS explodingb.ogg", which ship next to them.
#      Now it does (CT for control towers).
#    - The world-object loops in res/sound/worldobject -- dungeonstation04,
#      miningpost05, hollowasteroid03, cometa02, mine02, blackholefxm01-06 --
#      are named by nothing.  svc.envAudio only knows stations, gates, belts
#      and drones.  New envAudio buckets play them, chosen by the object's
#      model folder: mining posts, hollow asteroids, comets, world mines,
#      deadspace habitats / research stations / drone superstructures, and
#      the eerie set (environment clouds, monolith, Omnya, relic, ruined
#      gate) with one of the six black-hole takes.
#    - A space mine (spaceObject.Mine) arms with the unused turret/mine.wav.
#    - The flame-station hum (StationAmbFL, from cmd/audiorestore) rotates in
#      the unused stationflame02-07 takes.
#    - Amarr hangars (Amarr.blue / DAmarr.blue) play only the hangd03a bed;
#      the ama_trans01c..h transmission takes are named by nothing.  Now one
#      plays every 15-50 s while docked there.
# ============================================================================

def _gm_structuresfx():
    import __builtin__
    snd = getattr(__builtin__, '_gmSnd', None)
    if snd is None:
        raise RuntimeError('audiolib is not in place')
    spaceObject = Import('spaceObject')
    svc = Import('svc')
    POS = spaceObject.PlayerOwnedStructure
    if getattr(POS, '_gmSfx', 0):
        return 0
    POS._gmSfx = 1

    # -- POS / control tower destruction ---------------------------------
    _ssOrigExplode = POS.Explode.im_func

    def _SSExplode(self, _orig=_ssOrigExplode):
        try:
            if not self.exploded and self.model is not None:
                if self.IsControlTower():
                    self.PlaySound('res:/sound/deployables/CT explodingb.ogg')
                else:
                    self.PlaySound('res:/sound/deployables/POS explodingb.ogg')
        except:
            import traceback
            traceback.print_exc()
        return _orig(self)

    POS.Explode = _SSExplode

    # -- space mines arm ---------------------------------------------------
    Mine = spaceObject.Mine
    _ssOrigMine = Mine.Assemble.im_func

    def _SSMineAssemble(self, _orig=_ssOrigMine, _snd=snd):
        ret = _orig(self)
        try:
            _snd.Play(self, 'res:/Sound/Turret/mine.wav', 0.5, 3000.0, maxDist=20000.0)
        except:
            import traceback
            traceback.print_exc()
        return ret

    Mine.Assemble = _SSMineAssemble

    # -- world-object ambience buckets ------------------------------------
    W = 'res:/Sound/WorldObject/'
    eerie = []
    for i in range(1, 7):
        eerie.append(W + 'blackholefxm0%d.ogg' % i)
    # (model-folder keyword, bucket, sound, (gain, threshold m, mono))
    _ssKinds = [
        ('/miningpost/', 'GMMiningPost', W + 'miningpost05 .ogg', (0.3, 20000, 0)),
        ('/hollowasteroid/', 'GMHollowAsteroid', W + 'hollowasteroid03.ogg', (0.3, 25000, 0)),
        ('/comet/', 'GMComet', W + 'cometa02.ogg', (0.3, 40000, 0)),
        ('/mine/', 'GMMine', W + 'mine02.ogg', (0.25, 15000, 0)),
        ('/rdstation/', 'GMDeadspace', W + 'dungeonstation04.ogg', (0.3, 25000, 0)),
        ('/habitatmodule/', 'GMDeadspace', None, None),
        ('/drone_superstructure', 'GMDeadspace', None, None),
        ('/particleresearchring/', 'GMDeadspace', None, None),
        ('/drill/', 'GMDeadspace', None, None),
        ('/enviroments/', 'GMEerie', eerie, (0.25, 40000, 0)),
        ('/monolith/', 'GMEerie', None, None),
        ('/omnya/', 'GMEerie', None, None),
        ('/relic/', 'GMEerie', None, None),
        ('/ruinedstargate/', 'GMEerie', None, None),
    ]
    _ssSounds = {}
    _ssAmps = {}
    for (kw, bucket, sound, amp) in _ssKinds:
        if sound is not None:
            _ssSounds[bucket] = sound
            _ssAmps[bucket] = amp
    _ssCache = {}  # typeID -> bucket or ''
    _ssGroups = {}  # groupID -> bucket, for groups whose graphic folder varies
    for (name, bucket) in (('groupMine', 'GMMine'), ('groupComet', 'GMComet')):
        gid = getattr(const, name, None)
        if gid is not None:
            _ssGroups[gid] = bucket

    def _SSBucket(typeID, _kinds=_ssKinds, _cache=_ssCache, _groups=_ssGroups):
        b = _cache.get(typeID)
        if b is not None:
            return b
        b = ''
        try:
            t = cfg.invtypes.Get(typeID)
            url = (cfg.evegraphics.Get(t.graphicID).url3D or '').lower()
            for (kw, bucket, sound, amp) in _kinds:
                if kw in url:
                    b = bucket
                    break
            if not b:
                b = _groups.get(t.groupID, '')
        except:
            import sys
            sys.exc_clear()
        _cache[typeID] = b
        return b

    def _SSInstall(env, _sounds=_ssSounds, _amps=_ssAmps, _snd=snd):
        for bucket in _sounds.keys():
            if bucket not in env.soundPaths:
                env.soundPaths[bucket] = 'gm:loop:' + _snd.Pick(_sounds[bucket])
                env.amplitudes_and_treshold[bucket] = _amps[bucket]

    _ssOrigGetType = svc.envAudio.GetType.im_func

    def _SSGetType(self, ballID, _orig=_ssOrigGetType, _bucket=_SSBucket, _install=_SSInstall):
        t = _orig(self, ballID)
        if t is not None:
            return t
        try:
            bp = eve.LocalSvc('michelle').GetBallpark()
            if bp is None:
                return None
            slim = bp.GetInvItem(ballID)
            if slim is None:
                return None
            b = _bucket(slim.typeID)
            if b:
                _install(self)
                return b
        except:
            import traceback
            traceback.print_exc()
        return None

    svc.envAudio.GetType = _SSGetType

    # -- flame-station hum takes -------------------------------------------
    flames = []
    for i in range(1, 8):
        flames.append('res:/Sound/Station/Hangar/stationflame0%d.ogg' % i)
    snd.AddRetrack('res:/Sound/Station/StationAmbFL.blue', {'station_ambience_fl_hum.ogg': flames})

    # -- Amarr hangar chatter ----------------------------------------------
    H = 'res:/Sound/Station/Hangar/'
    chatter = []
    for c in ('c', 'd', 'e', 'eb', 'f', 'g', 'h'):
        chatter.append(H + 'ama_trans01%s.ogg' % c)
    _ssGen = [0]

    def _SSChatter(gen, stationID, _snd=snd, _gen=_ssGen, _takes=chatter):
        while 1:
            _snd.blue.pyos.synchro.Sleep(_snd.random.randint(15000, 50000))
            if _gen[0] != gen or eve.session.stationid != stationID or not eve.session.stationid:
                return
            _snd.Play2D(_takes, 0.3)

    def _SSAmarrHangar(obj, path, _snd=snd, _gen=_ssGen, _loop=_SSChatter):
        _gen[0] = _gen[0] + 1
        if eve.session.stationid:
            _snd.uthread.new(_loop, _gen[0], eve.session.stationid)

    snd.AddRule('res:/Scene/Hangar/Amarr.blue', _SSAmarrHangar)
    snd.AddRule('res:/Scene/Hangar/DAmarr.blue', _SSAmarrHangar)
    return 1
