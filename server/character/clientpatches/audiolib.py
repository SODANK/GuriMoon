# ============================================================================
#  GuriMoon client patch: shared audio helper (_gmSnd)
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.
#
#  The other audio patches (damagefx, engines, flyby, fxsounds, structuresfx,
#  turretsfx, uisfx) restore cues the client ships but never plays.  They
#  share this helper, installed as __builtin__._gmSnd.  Patches are pushed in
#  file-name order, so this one is in place before any of them registers a
#  rule; each of them skips itself when it is switched off.
#
#    Play(ball, paths, gain, rng, ...)  one-shot positional sound that follows
#        a ball -- the PlayerOwnedStructure.PlaySound recipe (TriTransform with
#        translationCurve = ball, an audio.SoundNode with one track, Play(0,1),
#        removed again after `life` ms).  `paths` may be a list: one is picked
#        at random, which is how unused alternate takes are rotated in.
#        A voice cap (6) keeps a combat burst from taking the music stream's
#        mixer channel -- the failure uisound.py documents.
#    Play2D(path, vol)  non-positional cue through svc.audio.AudioMessage, so
#        it honours al.active, the voice volume and the uisound throttle.
#    Say(msgKey)  eve.Message for an `audio`-type eveMessages row.
#
#  eve.rot is wrapped in a proxy whose GetCopy runs per-path rules after the
#  real load.  A rule rewrites track audiofiles (Retrack): wrong extensions,
#  the misrouted drone gun, and variant rotation all happen there, on the
#  fresh copy, so no archive or loose file is touched.  GetCopy('gm:loop:<res
#  path>') returns a looping TriTransform+SoundNode built from the
#  infestedWreck.blue template with its track pointed at <res path>, for
#  ambience that has a raw .ogg and no wrapper.  A path in _gmSnd.aliases
#  that fails to load (the wrapper is in no archive) loads its stand-in
#  instead, and the original path's rules still run on it.
# ============================================================================

def _gm_audiolib():
    import __builtin__
    if getattr(__builtin__, '_gmSnd', None) is not None:
        return 0  # an earlier push in this client process

    svc = Import('svc')
    spaceObject = Import('spaceObject')
    _g = svc.audio.AudioMessage.im_func.func_globals
    _g2 = spaceObject.PlayerOwnedStructure.PlaySound.im_func.func_globals
    import random

    class _GMMsg:
        def __init__(self, audio):
            self.audio = audio

    class _GMSnd:
        def __init__(self, blue, trinity, audio, al, uthread, random):
            self.blue = blue
            self.trinity = trinity
            self.audio = audio
            self.al = al
            self.uthread = uthread
            self.random = random
            self.live = 0
            self.cap = 6
            self.last = {}
            self.rules = {}
            self.aliases = {}  # wrapper the archives lack -> stand-in, used only when the load fails
            self.template = 'res:/Sound/Effect/infestedWreck.blue'

        # -- gates -----------------------------------------------------------
        def Enabled(self):
            try:
                if not getattr(self.al, 'active', 0):
                    return 0
            except:
                pass
            try:
                if self.blue.os.GetConfigValue('audio', '1') == '0':
                    return 0
            except:
                pass
            try:
                if eve.triapp is None or eve.triapp.tridev is None or eve.triapp.tridev.scene is None:
                    return 0
            except:
                return 0
            return 1

        def Cooldown(self, key, seconds):
            if key is None or not seconds:
                return 1
            now = self.blue.os.GetTime()
            prev = self.last.get(key)
            if prev is not None and 0 <= now - prev < long(seconds * 10000000.0):
                return 0
            self.last[key] = now
            return 1

        def Pick(self, paths):
            if type(paths) in (type([]), type(())):
                return paths[self.random.randint(0, len(paths) - 1)]
            return paths

        def Pos(self, ball):
            return ball.GetVectorAt(self.blue.os.GetTime())

        def Dist(self, ball):
            """distance from the camera (the listener) to the ball's surface"""
            try:
                cam = eve.triapp.tridev.scene.camera
                d = (self.Pos(ball) - cam.pos).Length() - getattr(ball, 'radius', 0.0)
                if d < 0.0:
                    d = 0.0
                return d
            except:
                return None

        def EgoDist(self, ball):
            try:
                ego = eve.LocalSvc('michelle').GetBall(eve.session.shipid)
                if ego is None:
                    return self.Dist(ball)
                now = self.blue.os.GetTime()
                return (ball.GetVectorAt(now) - ego.GetVectorAt(now)).Length()
            except:
                return None

        # -- playback --------------------------------------------------------
        def Play(self, ball, paths, gain=1.0, rng=1000.0, key=None, cooldown=0.0, maxDist=None, life=15000):
            try:
                if not self.Enabled():
                    return None
                if self.live >= self.cap:
                    return None
                if maxDist is not None and ball is not None:
                    d = self.Dist(ball)
                    if d is None or d > maxDist:
                        return None
                if not self.Cooldown(key, cooldown):
                    return None
                path = self.Pick(paths)
                parent = self.trinity.TriTransform()
                if ball is not None:
                    parent.useCurves = 1
                    parent.translationCurve = ball
                node = self.audio.SoundNode()
                track = node.tracksequencer.tracks.append()
                node.effect = 2
                node.range = float(rng)
                node.gain = float(gain)
                track.audiofile = path
                track.streamed = 0
                parent.children.append(node)
                eve.triapp.tridev.scene.models.append(parent)
                node.Play(0, 1)
                self.live = self.live + 1
                self.uthread.new(self._Remove, parent, life)
                return node
            except:
                import traceback
                traceback.print_exc()
            return None

        def PlayBlue(self, ball, path, gain=None, key=None, cooldown=0.0, maxDist=None, life=8000):
            """one-shot of a sound wrapper (.blue) on a ball, e.g. a turret cue"""
            try:
                if not self.Enabled() or self.live >= self.cap:
                    return None
                if maxDist is not None and ball is not None:
                    d = self.Dist(ball)
                    if d is None or d > maxDist:
                        return None
                if not self.Cooldown(key, cooldown):
                    return None
                obj = eve.rot.GetCopy(path)
                if obj is None:
                    return None
                nodes = self.SoundNodes(obj)
                if not nodes:
                    return None
                parent = self.trinity.TriTransform()
                if ball is not None:
                    parent.useCurves = 1
                    parent.translationCurve = ball
                parent.children.append(obj)
                eve.triapp.tridev.scene.models.append(parent)
                for node in nodes:
                    if gain is not None:
                        node.gain = float(gain)
                    node.Play(0, 1)
                self.live = self.live + 1
                self.uthread.new(self._Remove, parent, life)
                return obj
            except:
                import traceback
                traceback.print_exc()
            return None

        def _Remove(self, parent, life):
            try:
                self.blue.pyos.synchro.Sleep(life)
            finally:
                self.live = max(0, self.live - 1)
                try:
                    parent.translationCurve = None
                    eve.triapp.tridev.scene.models.fremove(parent)
                except:
                    pass

        def Play2D(self, path, vol=-1.0, key=None, cooldown=0.0):
            try:
                if not self.Cooldown(key, cooldown):
                    return
                audio = self.Pick(path)
                if vol >= 0.0:
                    audio = '%s?vol=%.2f' % (audio, vol)
                eve.LocalSvc('audio').AudioMessage(_GMMsg(audio), None)
            except:
                import traceback
                traceback.print_exc()

        def Say(self, msgKey, key=None, cooldown=0.0):
            try:
                if not self.Cooldown(key or msgKey, cooldown):
                    return
                eve.Message(msgKey)
            except:
                import traceback
                traceback.print_exc()

        # -- track rewriting -------------------------------------------------
        def SoundNodes(self, obj):
            out = []
            seen = {}
            if getattr(obj, '__typename__', '') in ('SoundNode', 'Node'):
                out.append(obj)
                seen[id(obj)] = 1
            try:
                for n in obj.Find(['audio.SoundNode', 'audio.Node']):
                    if id(n) not in seen:
                        seen[id(n)] = 1
                        out.append(n)
            except:
                pass
            return out

        def Tracks(self, node):
            seq = getattr(node, 'tracksequencer', None)
            if seq is not None:
                return seq.tracks
            return getattr(node, 'tracks', [])

        def Retrack(self, obj, mapping):
            """mapping: lowercased audiofile (full res: path or bare name) ->
            new path, list of paths (one picked per track) or callable(old)."""
            n = 0
            for node in self.SoundNodes(obj):
                for track in self.Tracks(node):
                    old = getattr(track, 'audiofile', '') or ''
                    k = old.lower()
                    new = mapping.get(k)
                    if new is None:
                        new = mapping.get(k.split('/')[-1])
                    if new is None:
                        continue
                    if callable(new):
                        new = new(old)
                    else:
                        new = self.Pick(new)
                    if new:
                        track.audiofile = new
                        n = n + 1
            return n

        def AddRule(self, path, fn):
            k = path.lower().replace('\\', '/')
            lst = self.rules.get(k)
            if lst is None:
                lst = []
                self.rules[k] = lst
            lst.append(fn)

        def AddRetrack(self, path, mapping):
            def rule(obj, path, _self=self, _m=mapping):
                _self.Retrack(obj, _m)
            self.AddRule(path, rule)

        def Apply(self, path, obj):
            lst = self.rules.get(path.lower().replace('\\', '/'))
            if not lst or obj is None:
                return
            for fn in lst:
                try:
                    fn(obj, path)
                except:
                    import traceback
                    traceback.print_exc()

        def Synth(self, real, path):
            # gm:loop:<res path>
            target = path[len('gm:loop:'):]
            obj = real.GetCopy(self.template)
            for node in self.SoundNodes(obj):
                for track in self.Tracks(node):
                    track.audiofile = target
            return obj

    class _GMRot:
        _gmProxy = 1

        def __init__(self, real, lib):
            self.__dict__['_real'] = real
            self.__dict__['_lib'] = lib

        def __getattr__(self, name):
            return getattr(self.__dict__['_real'], name)

        def __setattr__(self, name, value):
            setattr(self.__dict__['_real'], name, value)

        def GetCopy(self, path, *args):
            real = self.__dict__['_real']
            lib = self.__dict__['_lib']
            if type(path) == type('') and path[:8] == 'gm:loop:':
                return lib.Synth(real, path)
            try:
                obj = real.GetCopy(path, *args)
            except:
                alias = None
                if type(path) == type(''):
                    alias = lib.aliases.get(path.lower().replace('\\', '/'))
                if alias is None:
                    raise
                import sys
                sys.exc_clear()
                obj = real.GetCopy(alias, *args)
            if obj is None and lib.aliases and type(path) == type(''):
                alias = lib.aliases.get(path.lower().replace('\\', '/'))
                if alias is not None:
                    obj = real.GetCopy(alias, *args)
            if lib.rules and type(path) == type(''):
                lib.Apply(path, obj)
            return obj

    lib = _GMSnd(_g['blue'], _g2['trinity'], _g['audio'], _g['al'], _g['uthread'], random)
    __builtin__._gmSnd = lib
    try:
        proxied = getattr(eve.rot, '_gmProxy', 0)
    except:
        proxied = 0
    if not proxied:
        eve.rot = _GMRot(eve.rot, lib)
    return 1
