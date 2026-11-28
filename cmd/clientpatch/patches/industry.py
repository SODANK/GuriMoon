# ============================================================================
#  GuriMoon client patch: Science & Industry blueprint lists
#
#  Installed by cmd/clientpatch in the GuriMoon server repository and run
#  from script/my_autoexec.py.  Do not edit this copy -- rerun the patcher.
#  Python 2.3 (Stackless): no decorators, no generator expressions, no `with`,
#  no conditional expressions, no set().
#
#  1) Corp Blueprints tab, Division combo (svc.manufacturing.GetAvailableHangars).
#     The S&I window's own tab calls it with the default canTake=1, so a
#     division is listed only with both Query and Take on it.  The server lets
#     a Factory Manager install corporation jobs from any division they may
#     Query (db.CorpJobRoleAllowed), and the blueprint picker already asks with
#     canTake=0, so a library held on Query only went missing from the tab.
#     The default is now canTake=0; callers that pass canTake keep it.
#
#  2) Pick Blueprint window (form.PickBlueprintWindow.LoadBlueprints).
#     - It reads self.installationDetails.containerTypeID before listing
#       anything.  Opened from a blueprint's Copy / Research / Manufacture
#       entry with no installation picked yet, installationDetails is None and
#       the window stays empty.  The starbase-array section now needs an
#       installation; station blueprints are listed regardless.
#     - It marked only the Corp tab as built, so every reload of My Blueprints
#       (changing Copies / Originals) stacked another filter bar and list on
#       top of the old one.  Both tabs are now built once, and the Copies /
#       Division filters the list reads are the visible tab's own.
#
#  Everything is wrapped: if anything here fails the client starts exactly
#  as it would without the patch.
# ============================================================================

print ">>> GuriMoon industry patch loading..."

try:
    Import('svc')
    Import('form')

    # ------------------------------------------------------------------
    #  1) Division combo: Query is enough.
    # ------------------------------------------------------------------
    _ipOrigHangars = svc.manufacturing.GetAvailableHangars.im_func

    def _IPGetAvailableHangars(self, canView=1, canTake=0, _orig=_ipOrigHangars):
        return _orig(self, canView, canTake)

    svc.manufacturing.GetAvailableHangars = _IPGetAvailableHangars
    print ">>>   S&I corp blueprints: divisions listed on Query role"

    # ------------------------------------------------------------------
    #  2) Pick Blueprint window.
    #  The method is rebuilt in the client module's own globals so uix,
    #  xtriui, listentry, util, cfg, const and friends resolve as they do
    #  for the original.
    # ------------------------------------------------------------------
    _ipOrigLoad = form.PickBlueprintWindow.LoadBlueprints.im_func
    _ipNS = _ipOrigLoad.func_globals.copy()

    _ipSrc = '''
def _IPLoadBlueprints(self, isMine=1):
    key = ['corp', 'pers'][isMine]
    isCorp = not isMine
    if not getattr(self, '%sInited' % key, None):
        parent = getattr(self.sr, '%sParent' % key, None)
        filters = uix.GetContainer('filters', where=parent, height=33, align=uix.UI_ALTOP)
        copies = [('All', None), ('Copies', 1), ('Originals', 0)]
        c = uix.GetCombo('Copies', filters, copies, 'copies', settings.user.ui.Get('blueprint_copyfilter', None), self.BlueprintComboChange, left=7, top=15)
        setattr(self.sr, '%sPickCopyFilter' % key, c)
        t = uix.GetText('On applying filters, the total blueprint count will still show the total amount in that station.', filters, left=c.width + c.left + 8, top=14, width=320, autoHeight=1, fontsize=9, hspace=2, uppercase=1)
        if isCorp:
            divisions = eve.LocalSvc('manufacturing').GetAvailableHangars(canTake=0)
            divisions.insert(0, ('All', (None, None)))
            d = uix.GetCombo('Division', filters, divisions, 'divisions', settings.user.ui.Get('blueprint_divisionfilter', (None, None)), self.BlueprintComboChange, left=c.left + c.width + 4, top=15)
            setattr(self.sr, '%sPickDivisionFilter' % key, d)
            t.left += d.width + 4
        scroll = xtriui.Scroll(uix.GetContainer('scroll', where=parent, left=uix.Border(), top=uix.Border(), width=uix.Border(), height=uix.Border(), align=uix.UI_ALCLIENT))
        scroll.Startup()
        scroll.sr.id = '%sPickBlueprintsScroll' % key
        scroll.multiSelect = 0
        setattr(self.sr, '%sPickBlueprintsScroll' % key, scroll)
        setattr(self, '%sInited' % key, 1)
    # GetSubContent reads these two; point them at this tab's own combos.
    self.sr.blueprintCopyFilter = getattr(self.sr, '%sPickCopyFilter' % key, None)
    if isCorp:
        self.sr.blueprintDivisionFilter = getattr(self.sr, '%sPickDivisionFilter' % key, None)
    scroll = getattr(self.sr, '%sPickBlueprintsScroll' % key, None)
    accessScrollHint = 'You do not have any blueprints in the %s region' % cfg.evelocations.Get(eve.session.regionid).name
    headers = ['name', 'qty', 'group', 'copy', 'ml', 'pl', 'runs']
    scrolllist = []
    details = getattr(self, 'installationDetails', None)
    if isCorp and details is not None:
        containerGroup = cfg.invgroups.Get(cfg.invtypes.Get(details.containerTypeID).groupID)
        if containerGroup.groupID in (const.groupAssemblyArray, const.groupMobileLaboratory):
            if eve.session.solarsystemid == details.containerLocationID:
                locationName = cfg.evelocations.Get(details.containerID).locationName
                if not (locationName and locationName[0] != '@'):
                    locationName = cfg.invtypes.Get(details.containerTypeID).typeName
                dist = 0
                bp = sm.StartService('michelle').GetBallpark()
                if bp:
                    otherBall = bp and bp.GetBall(details.containerID) or None
                    dist = otherBall and max(0, otherBall.surfaceDist)
                if dist is None:
                    dist = 2 * const.maxCargoContainerTransferDistance
                if dist >= const.maxCargoContainerTransferDistance:
                    text = '%s - Out of range. Max access range is: %s' % (locationName, util.FmtDist(const.maxCargoContainerTransferDistance))
                    scrolllist.append(listentry.Get('Text', {'text': text}))
                else:
                    blueprintCount = 0
                    installationID = details.containerID
                    inv = eve.GetInventoryFromId(installationID)
                    for invItem in inv.List():
                        if invItem.categoryID == const.categoryBlueprint:
                            blueprintCount += 1
                    if blueprintCount > 0:
                        structure = util.KeyVal()
                        structure.structureID = installationID
                        structure.blueprintCount = blueprintCount
                        locationData = self.GetLocationDataStructure(eve.session.solarsystemid, structure, 'allitems', isCorp=isCorp, locationName=locationName)
                        scrolllist.append(listentry.Get('Group', locationData))
    sortlocations = eve.LocalSvc('assets').GetAll('regitems', blueprintOnly=1, isCorp=isCorp)
    for (solarsystemID, station) in sortlocations:
        if station.blueprintCount:
            scrolllist.append(listentry.Get('Group', self.GetLocationData(solarsystemID, station, 'allitems', isCorp=isCorp)))
    scroll.Load(contentList=scrolllist, headers=headers)
    if not len(scrolllist):
        scroll.ShowHint(accessScrollHint)
    else:
        scroll.ShowHint('')
'''
    exec _ipSrc in _ipNS
    form.PickBlueprintWindow.LoadBlueprints = _ipNS['_IPLoadBlueprints']
    print ">>>   S&I pick blueprint: lists without an installation, no stacked filters"

    print ">>> GuriMoon industry patch applied"

except:
    import traceback
    traceback.print_exc()
    print ">>> ERROR: GuriMoon industry patch failed to apply (client unchanged)"
