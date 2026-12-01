# ============================================================================
#  GuriMoon client patch: Reprocess / Refine on the item context menu
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set().  Returns 1 when applied, 0 when already in place.
#
#  svc.menu._InvItemMenu has Refine / Reprocess entries that open
#  svc.reprocessing.ReprocessDlg (the "Select items to reprocess" quote
#  window) straight from the hangar, but they rarely show (issue #18):
#
#    - checkRecyclable / checkRefinable ask svc.reprocessing
#      .GetOptionsForItemTypes, which answers from util.GetReprocessingOptions
#      (cfg.ramtypematerials, built from login bulk data).  When that says no,
#      the entries are hidden, and ReprocessDlg's own item list (which asks the
#      same thing) comes up empty too.
#    - checkIfAtStation wants invItem.locationID to be the station, so a stack
#      in a corp hangar division (locationID is the office) or in a docked
#      ship's cargo never gets them, though reprocessingSvc takes both
#      (db.GetHangarItem / corpHangarItem).
#
#  Fixed:
#
#    GetOptionsForItemTypes   types the local table calls neither recyclable
#                             nor refinable are asked of the server's bound
#                             reprocessingSvc.GetOptionsForItemTypes once per
#                             type (only while docked at a station with the
#                             service).  A yes is stored as refinable for
#                             asteroids and recyclable for everything else, so
#                             the client's own Refine / Reprocess entries and
#                             ReprocessDlg's list pick it up.
#    InvItemMenu              when the built menu has neither entry, adds
#                             Refine (all ore) or Reprocess for the selected
#                             items that qualify: docked (not in space), the
#                             station has a Reprocessing Plant or Refinery,
#                             the stack is packaged (not a singleton: ships
#                             must be repackaged first), not the active ship,
#                             and it is in your hangar here, a docked ship's
#                             cargo, or a corp hangar division here you may
#                             take from.  It opens ReprocessDlg directly, so
#                             the quote window comes up without going through
#                             the station's Reprocessing Plant service.
#
#  The server still decides: an item it will not reprocess gets no quote and
#  drops out of the dialog's list.
# ============================================================================

def _gm_reprocessmenu():
    svc = Import('svc')

    _rpOrigMenu = svc.menu.InvItemMenu.im_func
    if _rpOrigMenu.func_name == '_rpInvItemMenu':
        return 0  # an earlier push in this client process
    _rpOrigOptions = svc.reprocessing.GetOptionsForItemTypes.im_func
    _rpG = _rpOrigMenu.func_globals
    _rpUtil = _rpG['util']
    _rpUthread = _rpG['uthread']
    _rpLog = _rpG['log']

    _rpServiceBits = const.stationServiceReprocessingPlant | const.stationServiceRefinery
    _rpNoneTypes = (const.typeCredits, const.typeBookmark, const.typeBiomass)
    _rpNoneGroups = (const.groupRookieship, const.groupMineral)
    _rpNoneCategories = (const.categoryBlueprint, const.categoryReaction)
    _rpSkipFlags = (const.flagReward, const.flagCorpMarket)
    _rpCorpFlags = (const.flagHangar, const.flagCorpSAG2, const.flagCorpSAG3, const.flagCorpSAG4,
                    const.flagCorpSAG5, const.flagCorpSAG6, const.flagCorpSAG7)

    def _rpStationOK():
        # Docked (session.solarsystemid is only set in space) at a station
        # that offers reprocessing or refining.
        if not eve.session.stationid or eve.session.solarsystemid:
            return 0
        try:
            mask = eve.stationItem.serviceMask
        except:
            return 0
        if not mask:
            return 0
        return (mask & _rpServiceBits) != 0

    def _rpCategoryID(typeID):
        return cfg.invtypes.Get(typeID).Group().categoryID

    def _rpExcluded(typeID):
        # The types util.GetReprocessingOptions never offers.
        if typeID in _rpNoneTypes:
            return 1
        ty = cfg.invtypes.Get(typeID)
        if ty.groupID in _rpNoneGroups:
            return 1
        if ty.Group().categoryID in _rpNoneCategories:
            return 1
        return 0

    def _rpGetOptionsForItemTypes(self, itemtypes, _orig=_rpOrigOptions):
        out = _orig(self, itemtypes)
        try:
            if not _rpStationOK():
                return out
            checked = getattr(self, '_gmServerChecked', None)
            if checked is None:
                checked = {}
                self._gmServerChecked = checked
            ask = {}
            for typeID in itemtypes.iterkeys():
                if checked.has_key(typeID):
                    continue
                opt = out.get(typeID)
                if opt is not None and (opt.isRecyclable or opt.isRefinable):
                    continue
                if _rpExcluded(typeID):
                    continue
                ask[typeID] = 0
            if ask:
                answer = self.GetReprocessingSvc().GetOptionsForItemTypes(ask)
                for typeID in ask.iterkeys():
                    checked[typeID] = 1
                    opt = None
                    if answer:
                        opt = answer.get(typeID)
                    if opt is None:
                        continue
                    if not (getattr(opt, 'isRecyclable', 0) or getattr(opt, 'isRefinable', 0)):
                        continue
                    isOre = _rpCategoryID(typeID) == const.categoryAsteroid
                    fixed = _rpUtil.KeyVal(typeID=typeID, isRecyclable=not isOre, isRefinable=not not isOre)
                    self.optionsByItemType[typeID] = fixed
                    out[typeID] = fixed
        except:
            _rpLog.LogException(extraText='GuriMoon reprocessmenu: server reprocessing options', toAlertSvc=0, toMsgWindow=0)
        return out

    def _rpItemOK(menu, invItem):
        if invItem.itemID in (eve.session.shipid, eve.session.charid):
            return 0
        if invItem.singleton:
            return 0  # assembled: ships and containers must be repackaged
        if invItem.flag in _rpSkipFlags:
            return 0
        if _rpExcluded(invItem.typeID):
            return 0
        if invItem.ownerID == eve.session.charid:
            if invItem.flag == const.flagHangar:
                return invItem.locationID == eve.session.stationid
            return invItem.flag == const.flagCargo
        if eve.session.corpid and invItem.ownerID == eve.session.corpid and not _rpUtil.IsNPC(invItem.ownerID):
            if invItem.flag not in _rpCorpFlags:
                return 0
            if not menu.CheckSameLocation(invItem)[0]:
                return 0  # an office somewhere else
            return menu.CheckIfInHangarOrCorpHangarAndCanTake(invItem)[0]
        return 0

    def _rpOpen(invItems):
        if not _rpStationOK():
            return
        # Own tasklet: the dialog asks the server for quotes as it opens.
        _rpUthread.new(sm.StartService('reprocessing').ReprocessDlg, invItems)

    def _rpInsert(res, entry):
        # Next to the client's own spot for it: after "Trash It..." and its separator.
        res = list(res)
        i = 0
        while i < len(res):
            each = res[i]
            if each is not None and isinstance(each[0], basestring) and each[0].startswith('Trash It'):
                if i + 1 < len(res) and res[i + 1] is None:
                    res.insert(i + 2, entry)
                else:
                    res[i + 1:i + 1] = [None, entry]
                return res
            i += 1
        if res and res[-1] is not None:
            res.append(None)
        res.append(entry)
        return res

    def _rpAddEntry(menu, res, invItems, viewOnly, voucher, filterFunc):
        if not _rpStationOK():
            return res
        if filterFunc and ('Reprocess' in filterFunc or 'Refine' in filterFunc):
            return res
        for each in res or []:
            if each is not None and each[0] in ('Reprocess', 'Refine'):
                return res  # the client built one itself
        if type(invItems) == list:
            triples = invItems
        else:
            triples = [(invItems, viewOnly, voucher)]
        candidates = []
        types = {}
        for triple in triples:
            invItem = triple[0]
            if triple[1]:
                continue  # view only
            if _rpItemOK(menu, invItem):
                candidates.append(invItem)
                types[invItem.typeID] = 0
        if not candidates:
            return res
        options = sm.StartService('reprocessing').GetOptionsForItemTypes(types)
        items = []
        allOre = 1
        for invItem in candidates:
            opt = options.get(invItem.typeID)
            if opt is None or not (opt.isRecyclable or opt.isRefinable):
                continue
            items.append(invItem)
            if _rpCategoryID(invItem.typeID) != const.categoryAsteroid:
                allOre = 0
        if not items:
            return res
        label = 'Reprocess'
        if allOre:
            label = 'Refine'
        return _rpInsert(res or [], (label, _rpOpen, (items,)))

    def _rpInvItemMenu(self, invItems, viewOnly=0, voucher=None, showInactive=0, unparsed=0, filterFunc=None, _orig=_rpOrigMenu):
        res = _orig(self, invItems, viewOnly, voucher, showInactive, unparsed, filterFunc)
        if unparsed:
            return res
        try:
            res = _rpAddEntry(self, res, invItems, viewOnly, voucher, filterFunc)
        except:
            _rpLog.LogException(extraText='GuriMoon reprocessmenu: menu entry', toAlertSvc=0, toMsgWindow=0)
        return res

    svc.reprocessing.GetOptionsForItemTypes = _rpGetOptionsForItemTypes
    svc.menu.InvItemMenu = _rpInvItemMenu
    return 1
