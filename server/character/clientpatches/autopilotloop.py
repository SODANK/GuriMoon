# ============================================================================
#  GuriMoon client patch: autopilot loop (next-gate highlight, station dock)
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set(), no sorted().  Returns 1 when applied, 0 when
#  already in place.
#
#  The stock autopilot (parklife/autopilot.py) only does gates: every 2 s it
#  warps to / approaches / jumps the gate leading to destinationPath[0], and
#  switches itself off when the path runs out (map.UpdateRoute calls
#  SetOff('  - waypoint reached') on arrival).  A station can't even be a
#  destination: menusvc._CelestialMenu's "Set destination" on a station sets
#  only its solar system, and offers nothing for a station in the current
#  system.  The overview / brackets tint EVERY gate whose jump is anywhere on
#  the route, never tint stations, and the overview does not refresh when the
#  destination changes.
#
#  Fixed:
#    - "Set destination" on a station (other system or this one) remembers
#      the station in settings.char.ui['gm_apStation'] and routes to its
#      system.  The station stays the destination only while its system is
#      the last waypoint (or the current system once the waypoints run out),
#      so setting a destination anywhere else drops it by itself.
#    - Autopilot on: once in the station's system it does not switch off;
#      it warps to the station (again, if a warp stops short), then requests
#      docking -- the server's traffic control approaches and docks the ship.
#      Docking there clears the destination and switches autopilot off.
#    - Only the NEXT gate (the one jumping to destinationPath[0]) is yellow
#      in the overview and in space, plus the destination station once in
#      its system.  The overview refreshes when the destination changes.
#    - After an undock, a jump or a destination change in space, that next
#      gate / destination station is selected (Selected Item window), once
#      its ball is in the ballpark.
#  Autopilot is still switched on by the pilot; manual navigation (double
#  click in space) still switches it off.
# ============================================================================

def _gm_autopilotloop():
    svc = Import('svc')

    _apOrigUpdate = svc.autoPilot.Update.im_func
    if _apOrigUpdate.func_name == '_apUpdate':
        return 0  # an earlier push in this client
    _apOrigSetOff = svc.autoPilot.SetOff.im_func
    _apOrigPSC = svc.autoPilot.ProcessSessionChange.im_func
    _apOrigMenu = svc.menu._CelestialMenu.im_func
    _apOrigClear = svc.map.ClearWaypoints.im_func
    _apOrigIcon = svc.tactical.UpdateIcon.im_func
    _apOrigDest = svc.bracket.OnDestinationSet.im_func
    _apG = _apOrigUpdate.func_globals      # parklife/autopilot.py
    _apTG = _apOrigIcon.func_globals       # parklife/tactical.py
    _apBG = _apOrigDest.func_globals       # parklife/bracketMgr.py
    _apX = _apTG['xtriui']
    _apOrigLoad = _apX.UpdateEntry.Load_update.im_func

    class _APLoop:
        KEY = 'gm_apStation'
        REACHED = '  - waypoint reached'
        NOPATH = '  - no destination path set'
        YELLOW = (1.0, 1.0, 0.0)
        WHITE = (1.0, 1.0, 1.0)
        REDOCK = 60 * 10000000L  # re-ask for docking after 60 s (blue time is 100 ns)

        def __init__(self, g, tg, bg):
            self.uthread = g['uthread']
            self.destiny = g['destiny']
            self.blue = g['blue']
            self.sys = g['sys']
            self.state = tg['state']
            self.uix = bg['uix']
            self.selGen = 0
            self.dockAt = None

        def Err(self, where):
            try:
                import log
                log.LogException(extraText='GuriMoon autopilotloop: ' + where, toAlertSvc=0, toMsgWindow=0)
            except:
                import traceback
                traceback.print_exc()

        # ---- destination station ------------------------------------------
        def Raw(self):
            try:
                d = settings.char.ui.Get(self.KEY, None)
            except:
                return None
            if not d:
                return None
            try:
                return (int(d[0]), int(d[1]))
            except:
                return None

        def Store(self, stationID, ssid):
            settings.char.ui.Set(self.KEY, (stationID, ssid))
            self.dockAt = None

        def Clear(self):
            self.dockAt = None
            try:
                if settings.char.ui.Get(self.KEY, None):
                    settings.char.ui.Set(self.KEY, None)
            except:
                pass

        def Dest(self):
            # (stationID, solarSystemID) while the station is still where the
            # route ends; otherwise forget it.  Docked at it: None, kept for
            # ProcessSessionChange to finish the trip.
            d = self.Raw()
            if d is None:
                return None
            (stationID, ssid) = d
            if eve.session.stationid == stationID:
                return None
            wps = eve.LocalSvc('map').GetWaypoints()
            if len(wps):
                if wps[-1] == ssid:
                    return d
            elif eve.session.solarsystemid2 == ssid:
                return d
            self.Clear()
            return None

        def HereDest(self):
            # The destination station when we are in its system.
            d = self.Dest()
            if d is not None and eve.session.solarsystemid2 == d[1]:
                return d
            return None

        def NextSystem(self):
            path = eve.LocalSvc('map').GetDestinationPath()
            if path and path[0] is not None:
                return path[0]
            return None

        def SetStation(self, stationID, ssid):
            mapSvc = eve.LocalSvc('map')
            if ssid == eve.session.solarsystemid2:
                mapSvc.ClearWaypoints()
                self.Store(stationID, ssid)
                sm.ScatterEvent('OnDestinationSet', None)
            else:
                self.Store(stationID, ssid)
                mapSvc.SetWaypoints([ssid])
            eve.Message('Command', {'command': ('Destination set: %s' % cfg.evelocations.Get(stationID).name)})

        # ---- menu ------------------------------------------------------------
        def StationOf(self, data):
            (itemID, mapItem, slimItem, noTrace, typeID, parentID, bookmark) = data
            tid = None
            if bookmark is not None:
                stationID = getattr(bookmark, 'itemID', None)
                tid = getattr(bookmark, 'typeID', None)
            else:
                stationID = itemID
                if slimItem is not None:
                    tid = slimItem.typeID
                elif typeID:
                    tid = typeID
                else:
                    bp = eve.LocalSvc('michelle').GetBallpark()
                    if bp:
                        sl = bp.GetInvItem(itemID)
                        if sl is not None:
                            tid = sl.typeID
                    if tid is None and mapItem is not None:
                        tid = getattr(mapItem, 'typeID', None)
            if not stationID or not tid:
                return None
            if cfg.invtypes.Get(tid).groupID != const.groupStation:
                return None
            return stationID

        def PatchMenu(self, data, m, filterFunc):
            label = 'Set destination'
            if filterFunc and label in filterFunc:
                return m
            stationID = self.StationOf(data)
            if stationID is None or eve.session.stationid == stationID:
                return m
            ssid = None
            try:
                ssid = sm.StartService('ui').GetStation(stationID).solarSystemID
            except:
                self.sys.exc_clear()
            if not ssid:
                return m
            entry = (label, self.SetStation, (stationID, ssid))
            m = list(m or [])
            found = 0
            for i in range(len(m)):
                e = m[i]
                if e is not None and len(e) >= 2 and e[0] == label:
                    m[i] = entry
                    found = 1
            if not found:
                n = len(m)
                if n >= 2 and m[-2] is None and m[-1] is not None and m[-1][0] == 'Show Info':
                    m = m[:n - 2] + [None, entry] + m[n - 2:]
                else:
                    m = m + [None, entry]
            return m

        # ---- highlight -------------------------------------------------------
        def IsTarget(self, slimItem):
            g = slimItem.groupID
            if g == const.groupStation:
                d = self.HereDest()
                if d is not None and d[0] == slimItem.itemID:
                    return 1
                return 0
            if g == const.groupStargate:
                nxt = self.NextSystem()
                if nxt is None:
                    return 0
                for j in (getattr(slimItem, 'jumps', None) or []):
                    if j.locationID == nxt:
                        return 1
            return 0

        def Tint(self, slimItem, icon, tempIcon=None):
            # Colour of a gate / station icon; None for anything else.
            if slimItem is None or icon is None:
                return None
            if slimItem.groupID not in (const.groupStargate, const.groupStation):
                return None
            col = self.WHITE
            if self.IsTarget(slimItem):
                col = self.YELLOW
            icon.color.SetRGB(*col)
            if tempIcon is not None:
                tempIcon.color.SetRGB(*col)
            return col

        def RecolorBrackets(self, mgr):
            wnd = getattr(mgr, 'wnd', None)
            if wnd is None or wnd.destroyed:
                return
            for each in wnd.children[:]:
                if each is None or each.destroyed or not getattr(each, 'IsBracket', 0):
                    continue
                wr = getattr(each, 'wr', None)
                slim = getattr(wr, 'slimItem', None)
                if not slim or not each.sr.icon:
                    continue
                if self.Tint(slim, each.sr.icon) is self.YELLOW:
                    self.uix.SetOrder(each, 0)

        def RefreshOverview(self):
            t = eve.LocalSvc('tactical')
            if getattr(t, 'overviewInited', 0) and getattr(t.sr, 'overview', None) is not None:
                t.sr.overview.UpdateAll()

        # ---- auto-select -----------------------------------------------------
        def FindTarget(self, bp):
            d = self.HereDest()
            if d is not None:
                if bp.GetBall(d[0]) is not None:
                    return d[0]
                return None
            nxt = self.NextSystem()
            if nxt is None:
                return None
            for ballID in bp.balls.iterkeys():
                slim = bp.GetInvItem(ballID)
                if slim is None or slim.groupID != const.groupStargate:
                    continue
                for j in (getattr(slim, 'jumps', None) or []):
                    if j.locationID == nxt:
                        return ballID
            return None

        def KickSelect(self):
            self.selGen = self.selGen + 1
            self.uthread.new(self.SelectLoop, self.selGen)

        def SelectLoop(self, gen):
            try:
                tries = 60
                while tries > 0:
                    tries = tries - 1
                    self.blue.pyos.synchro.Sleep(500)
                    if gen != self.selGen:
                        return
                    s = eve.session
                    if not s.solarsystemid or s.stationid:
                        return
                    if s.mutating or s.changing:
                        continue
                    if self.HereDest() is None and self.NextSystem() is None:
                        return
                    bp = eve.LocalSvc('michelle').GetBallpark()
                    if not bp or bp.solarsystemID != s.solarsystemid or bp.GetBall(s.shipid) is None:
                        continue
                    tid = self.FindTarget(bp)
                    if tid is None:
                        continue
                    st = eve.LocalSvc('state')
                    if st.GetExclState(self.state.selected) != tid:
                        st.SetState(tid, self.state.selected, 1)
                    return
            except:
                self.Err('select next target')

        # ---- final leg: warp to the station and dock -------------------------
        def Leg(self, ap):
            # 1 = handled this tick (the stock Update is skipped).
            if not ap.autopilot or ap.ignoreTimerCycles > 0:
                return 0
            s = eve.session
            if s.stationid or not s.solarsystemid:
                return 0
            d = self.HereDest()
            if d is None or self.NextSystem() is not None:
                return 0
            stationID = d[0]
            if not s.IsItSafe() or not s.semaphore.IsCool() or s.mutating or s.changing:
                return 1
            michelle = eve.LocalSvc('michelle')
            bp = michelle.GetBallpark()
            if not bp or bp.solarsystemID != s.solarsystemid:
                return 1
            ship = bp.GetBall(s.shipid)
            if ship is None or ship.mode == self.destiny.DSTBALL_WARP:
                return 1
            if bp.GetBall(stationID) is None:
                return 1
            if bp.GetSurfaceDist(ship.id, stationID) >= const.minWarpDistance:
                self.dockAt = None
                try:
                    eve.LocalSvc('space').WarpDestination(stationID, None, None)
                    michelle.GetRemotePark().WarpToStuff('item', stationID)
                    eve.Message('AutoPilotWarpingTo', {'what': (cfg.evelocations.Get(stationID).name)})
                    ap.LogInfo('Autopilot: warping to destination station')
                except:
                    self.sys.exc_clear()
                    item = eve.LocalSvc('godma').GetItem(s.shipid)
                    if item is not None and item.warpScrambleStatus > 0:
                        ap.SetOff('Autopilot cannot warp while warp scrambled.')
                ap.ignoreTimerCycles = 2
                return 1
            now = self.blue.os.GetTime()
            if self.dockAt is None or self.dockAt[0] != stationID or now - self.dockAt[1] > self.REDOCK:
                self.dockAt = (stationID, now)
                ap.LogInfo('Autopilot: docking at destination station')
                self.uthread.new(eve.LocalSvc('menu').Dock, stationID)
            return 1

    _ap = _APLoop(_apG, _apTG, _apBG)

    # ---- autopilot ----------------------------------------------------------
    def _apUpdate(self, _orig=_apOrigUpdate, _ap=_ap):
        try:
            if _ap.Leg(self):
                return
        except:
            _ap.Err('station leg')
        return _orig(self)

    def _apSetOff(self, reason='', _orig=_apOrigSetOff, _ap=_ap):
        try:
            if self.autopilot and reason in (_ap.REACHED, _ap.NOPATH) and _ap.HereDest() is not None:
                return  # arrived in the station's system: keep going to the station
        except:
            _ap.Err('SetOff')
        return _orig(self, reason)

    def _apProcessSessionChange(self, isremote, sess, change, _orig=_apOrigPSC, _ap=_ap):
        _orig(self, isremote, sess, change)
        try:
            d = _ap.Raw()
            newStation = None
            if change.has_key('stationid'):
                newStation = change['stationid'][1]
            if d is not None and newStation and newStation == d[0]:
                _ap.Clear()
                self.SetOff(_ap.REACHED)
            else:
                _ap.KickSelect()
        except:
            _ap.Err('session change')

    svc.autoPilot.Update = _apUpdate
    svc.autoPilot.SetOff = _apSetOff
    svc.autoPilot.ProcessSessionChange = _apProcessSessionChange

    # ---- destination ----------------------------------------------------------
    def _apCelestialMenu(self, data, showInactive=0, ignoreTypeCheck=0, ignoreDroneMenu=0, filterFunc=None, hint=None, _orig=_apOrigMenu, _ap=_ap):
        m = _orig(self, data, showInactive, ignoreTypeCheck, ignoreDroneMenu, filterFunc, hint)
        try:
            m = _ap.PatchMenu(data, m, filterFunc)
        except:
            _ap.Err('menu')
        return m

    def _apClearWaypoints(self, solarSystemID=None, _orig=_apOrigClear, _ap=_ap):
        if solarSystemID is None:
            _ap.Clear()
        return _orig(self, solarSystemID)

    svc.menu._CelestialMenu = _apCelestialMenu
    svc.map.ClearWaypoints = _apClearWaypoints

    # ---- highlight ------------------------------------------------------------
    def _apUpdateIcon(self, slimItem, uiwindow, _orig=_apOrigIcon, _ap=_ap):
        flag = _orig(self, slimItem, uiwindow)
        try:
            if flag != 1 and slimItem and uiwindow is not None and not uiwindow.destroyed and uiwindow.sr.icon is not None:
                col = _ap.Tint(slimItem, uiwindow.sr.icon, getattr(uiwindow.sr, 'tempIcon', None))
                if col is _ap.YELLOW:
                    flag = -1
                elif col is _ap.WHITE:
                    flag = 0
        except:
            _ap.Err('overview icon')
        return flag

    def _apLoadUpdate(self, slimItem, _orig=_apOrigLoad, _ap=_ap):
        _orig(self, slimItem)
        try:
            if slimItem is not None and not getattr(self, 'updateItem', 0) and self.sr.icon:
                if _ap.Tint(slimItem, self.sr.icon) is _ap.YELLOW and getattr(self, 'IsBracket', 0):
                    _ap.uix.SetOrder(self, 0)
        except:
            _ap.Err('bracket icon')

    def _apOnDestinationSet(self, destinationID=None, _orig=_apOrigDest, _ap=_ap):
        _orig(self, destinationID)
        try:
            _ap.RecolorBrackets(self)
            _ap.RefreshOverview()
            _ap.KickSelect()
        except:
            _ap.Err('destination set')

    svc.tactical.UpdateIcon = _apUpdateIcon
    _apX.UpdateEntry.Load_update = _apLoadUpdate
    svc.bracket.OnDestinationSet = _apOnDestinationSet
    return 1
