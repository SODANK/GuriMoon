# ============================================================================
#  GuriMoon client patch: UI sound bursts no longer kill the music
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set().  Returns 1 when applied, 0 when already in place.
#
#  Opening the Fitting window ran form.Fitting._Anim, which calls
#  eve.Message('fittingSlotHi/Med/Lo') once per slot -- 24 one-shot sounds
#  about a frame apart.  svc.audio.AudioMessage starts each on its own
#  channel (al.PlaySound), and svc.audio.Activate gives the mixer 20 hardware
#  or 24 software channels.  The burst used them all, the mixer took the
#  music stream's channel, the stream ended early, and its end callback
#  (AmpCallback) started the next playlist track.
#
#  Fixed: AudioMessage skips a cue whose file was started less than
#  _usGap ago.  The fitting cues are about 77 ms long, so each file now has
#  at most one copy playing and the burst holds three channels, not 24.
#  Distinct cues are untouched, as is any cue repeated slower than the gap.
# ============================================================================

def _gm_uisound():
    svc = Import('svc')

    if svc.audio.AudioMessage.im_func.func_name == '_USAudioMessage':
        return 0  # an earlier push in this client process

    _usOrig = svc.audio.AudioMessage.im_func
    blue = _usOrig.func_globals['blue']
    _usLast = {}  # lowercased cue file (no ?args) -> blue.os.GetTime(1) it started
    _usGap = 1000000  # 100 ms in 100 ns ticks; longer than the fitting cues

    def _USAudioMessage(self, msg, dict, prioritize=0, _orig=_usOrig, _last=_usLast, _gap=_usGap, _blue=blue):
        try:
            audiofile = getattr(msg, 'audio', None)
            if audiofile:
                key = str(audiofile).split('?')[0].lower()
                now = _blue.os.GetTime(1)
                prev = _last.get(key)
                if prev is not None and 0 <= now - prev < _gap:
                    return None
                _last[key] = now
        except:
            import traceback
            traceback.print_exc()
        return _orig(self, msg, dict, prioritize)

    svc.audio.AudioMessage = _USAudioMessage
    return 1
