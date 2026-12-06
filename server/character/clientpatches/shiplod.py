# ============================================================================
#  GuriMoon client patch: small ships stay drawn when the camera zooms out
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when already
#  in place.
#
#  Ship models are TriLODGroups switched by projected size
#  (lodBy = TRITB_CAMERA_DISTANCE_FOV_HEIGHT).  SpaceObject.SetDefaultLOD
#  (spaceObject.py:71-94) sets the switch points as a fraction of screen
#  height: 0.025 / 0.025 / 0.013 for four levels, 0.08 / 0.009 for three,
#  0.025 otherwise.  Past the last switch point the group drops to a level
#  with nothing in it, so a frigate (radius ~40 m) vanishes at a modest zoom
#  while its bracket stays.
#
#  Fixed: for player ships, NPC ships and capsules, the last switch point is
#  lowered to _SL_FLOOR, so the hull keeps its lowest-detail model until it is
#  a pixel or two tall.  The earlier switch points are left alone, so close-up
#  detail and its cost are unchanged.  Nothing changes when the player has
#  "Use LOD" off (lodBy = TRILB_NONE: always full detail already), and other
#  objects (stations, asteroids, drones, structures) keep the stock values.
# ============================================================================

def _gm_shiplod():
    spaceObject = Import('spaceObject')

    _slOrig = spaceObject.SpaceObject.SetDefaultLOD.im_func
    if spaceObject.Ship.SetDefaultLOD.im_func.func_name == '_SLSetDefaultLOD':
        return 0  # an earlier push in this client process
    _slG = _slOrig.func_globals
    _slTrinity = _slG['trinity']
    _slLog = _slG['log']

    # Fraction of screen height below which a ship is no longer drawn. 0.002 is
    # about 1.5 px at 768 lines; the stock last cut is 0.009-0.025.
    _SL_FLOOR = 0.002

    def _SLSetDefaultLOD(self, _orig=_slOrig):
        _orig(self)
        try:
            m = self.model
            if m is None or m.__typename__ != 'TriLODGroup':
                return
            if m.lodBy == _slTrinity.TRILB_NONE:
                return
            last = -1
            i = 0
            while i < 8:
                if getattr(m, 'treshold' + str(i)) > 0.0:
                    last = i
                i = i + 1
            if last >= 0:
                name = 'treshold' + str(last)
                if getattr(m, name) > _SL_FLOOR:
                    setattr(m, name, _SL_FLOOR)
        except:
            _slLog.LogException(extraText='GuriMoon shiplod: SetDefaultLOD', toAlertSvc=0, toMsgWindow=0)

    # Set on each class, not on SpaceObject, so only ships are affected.
    # Capsule and EntityShip derive from SpaceObject directly, not from Ship.
    spaceObject.Ship.SetDefaultLOD = _SLSetDefaultLOD
    spaceObject.EntityShip.SetDefaultLOD = _SLSetDefaultLOD
    spaceObject.Capsule.SetDefaultLOD = _SLSetDefaultLOD
    return 1
