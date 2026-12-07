# ============================================================================
#  GuriMoon client patch: a held or dragged click is not half a double click
#
#  Pushed by the server at the character list (server/character/clientpatches.go)
#  and exec'd by svc.debug.OnRemoteExecute.  Python 2.3 (Stackless): no
#  decorators, no generator expressions, no `with`, no conditional
#  expressions, no set().  Returns 1 when applied, 0 when already in place.
#
#  The client makes its own double clicks.  QuickDeco.ProcessTriuiMessage
#  (ui/control/base.py) treats two UI_CLICKs on one object, released within
#  250 ms of each other, as a double click.  UI_CLICK comes on release however
#  long the button was down and however far the mouse went, so letting go
#  after turning the camera counts as the first click.  One tap right after it
#  is then a double click: align to that point in space, or open the cargo
#  hold in a station.  Brackets in space do the same with a 1000 ms window
#  (xtriui.BracketChild.OnClick), where the double click activates the object.
#
#  Fixed: a press that lasted over _DC_HOLD_MS, or moved over _DC_TRAVEL
#  pixels, still does its single click, but neither completes a double click
#  nor starts one.  Brackets also get the 250 ms window the rest of the UI
#  uses, so two separate clicks on one object no longer activate it.
# ============================================================================

def _gm_dblclick():
    xtriui = Import('xtriui')

    _dcOrig = xtriui.QuickDeco.ProcessTriuiMessage.im_func
    if _dcOrig.func_name == '_DCProcessTriuiMessage':
        return 0  # an earlier push in this client process
    _dcUix = _dcOrig.func_globals['uix']
    _dcBlue = _dcOrig.func_globals['blue']

    _DC_HOLD_MS = 250.0
    _DC_TRAVEL = 6  # InflightNav._OnDblClick's own limit
    _DC_BRACKET_MS = 250.0  # stock 1000.0

    def _DCHeld(down, _blue=_dcBlue, _ms=_DC_HOLD_MS, _travel=_DC_TRAVEL):
        if eve.triapp.uilib.mouseTravel > _travel:
            return 1
        return down is not None and _blue.os.TimeDiffInMs(down) > _ms

    def _DCMake(orig, uix, blue, held):
        def _DCProcessTriuiMessage(self, what_happened, *args):
            if what_happened == uix.UI_MOUSEDOWN and not eve.triapp.uilib.rightbtn:
                self._gmDown = blue.os.GetTime()
            if what_happened != uix.UI_CLICK or not held(getattr(self, '_gmDown', None)):
                return orig(self, what_happened, *args)
            self.clicktime = None
            try:
                return orig(self, what_happened, *args)
            finally:
                self.clicktime = None
        return _DCProcessTriuiMessage

    _dcNew = _DCMake(_dcOrig, _dcUix, _dcBlue, _DCHeld)

    _dcDown = xtriui.BracketChild.OnMouseDown.im_func
    _dcClick = xtriui.BracketChild.OnClick.im_func

    def _DCMakeBracket(down, click, blue, held, window):
        def _DCBracketDown(self, *args):
            if not eve.triapp.uilib.rightbtn:
                self.sr.gmDown = blue.os.GetTime()
            return down(self, *args)

        def _DCBracketClick(self, *args):
            sr = self.sr
            # BracketChild.OnClick tests 1000 ms itself: forget an older click.
            last = getattr(sr, 'clicktime', None)
            if last and blue.os.TimeDiffInMs(last) >= window:
                sr.clicktime = None
            if not held(getattr(sr, 'gmDown', None)):
                return click(self, *args)
            sr.clicktime = None
            try:
                return click(self, *args)
            finally:
                sr.clicktime = None

        return (_DCBracketDown, _DCBracketClick)

    (_dcBDown, _dcBClick) = _DCMakeBracket(_dcDown, _dcClick, _dcBlue, _DCHeld, _DC_BRACKET_MS)

    # SendMessage is a second name for the same function, and the Do* event
    # methods call it by that name.
    xtriui.QuickDeco.ProcessTriuiMessage = _dcNew
    xtriui.QuickDeco.SendMessage = _dcNew
    xtriui.BracketChild.OnMouseDown = _dcBDown
    xtriui.BracketChild.OnClick = _dcBClick
    return 1
