package character

import (
	"embed"
	"log"
	"sort"
	"strings"

	evedb "gurimoon/db"
	"gurimoon/server"
)

// Client UI patches pushed as OnRemoteExecute at the character list, so a client needs nothing
// installed. Each clientpatches/<name>.py defines _gm_<name>(), which patches client classes and
// returns 1, or returns 0 when the patch is already in place: a relog in the same client process,
// or a copy an older cmd/clientpatch installed into the client's script folder. server_settings
// clientPatches.<name> = 0 stops pushing one to clients that log in afterwards; a client that
// already has it keeps it until restarted. cmd/clientpatch deletes copies older versions installed.
// remoteExec.enabled = 0 (server.SendRemoteExecute) stops them all.
//
//go:embed clientpatches/*.py
var clientPatchFS embed.FS

// clientPatchRunner calls one patch function and logs the outcome through the client's own log,
// since svc.debug.Exec sends print output and its own tracebacks to a buffer nobody reads. It is
// exec'd with the debug module as globals and a session dict as locals, so it takes the patch
// function as an argument rather than naming it.
const clientPatchRunner = `
def _gmClientPatch(name, fn):
    import log
    try:
        if fn():
            log.general.Log('GuriMoon client patch %s applied' % name)
    except:
        log.LogException(extraText='GuriMoon client patch %s failed to apply' % name, toAlertSvc=0, toMsgWindow=0)
`

type clientPatch struct {
	name   string
	source string // Python 2.3, LF line ends
}

var clientPatches = loadClientPatches()

// loadClientPatches reads the embedded patches. A file without its _gm_<name>() function is
// skipped with a log line (TestClientPatchesWellFormed catches it first).
func loadClientPatches() []clientPatch {
	entries, err := clientPatchFS.ReadDir("clientpatches")
	if err != nil {
		log.Printf("client patches: %v", err)
		return nil
	}
	var out []clientPatch
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".py") {
			continue
		}
		b, err := clientPatchFS.ReadFile("clientpatches/" + e.Name())
		if err != nil {
			log.Printf("client patches: %v", err)
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".py")
		// A Windows checkout may hand go:embed CRLF files; Python 2.3 source must be LF.
		src := strings.ReplaceAll(string(b), "\r\n", "\n")
		if !strings.Contains(src, "\ndef _gm_"+name+"():\n") {
			log.Printf("client patches: %s has no _gm_%s() function, not pushed", e.Name(), name)
			continue
		}
		out = append(out, clientPatch{name: name, source: src})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// moduleClientPatches holds patches overlay modules register from init() with
// RegisterModuleClientPatch. Empty in a module-free build. They are pushed after the embedded
// ones and obey the same clientPatches.<name> switch.
var moduleClientPatches []clientPatch

// RegisterModuleClientPatch adds an overlay module's client patch. source follows the embedded
// patches' rules: Python 2.3, spaces not tabs, defines _gm_<name>() returning 1 when it applied
// and 0 when already in place. name must be a plain identifier that no embedded or earlier module
// patch uses. It returns false (with a log line) when the patch is refused. Call from init().
func RegisterModuleClientPatch(name, source string) bool {
	if name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_") != "" {
		log.Printf("client patches: module patch name %q is not a plain identifier, not pushed", name)
		return false
	}
	src := strings.ReplaceAll(source, "\r\n", "\n")
	if !strings.HasPrefix(src, "\n") {
		src = "\n" + src
	}
	if !strings.Contains(src, "\ndef _gm_"+name+"():\n") {
		log.Printf("client patches: module patch %s has no _gm_%s() function, not pushed", name, name)
		return false
	}
	for _, list := range [][]clientPatch{clientPatches, moduleClientPatches} {
		for _, p := range list {
			if p.name == name {
				log.Printf("client patches: module patch %s duplicates an existing patch, not pushed", name)
				return false
			}
		}
	}
	// A module is trusted code compiled into the server; the scan only points a reviewer at calls
	// worth a look.
	if hits := riskyPython(src); len(hits) > 0 {
		log.Printf("client patches: module patch %s uses risky calls: %s", name, strings.Join(hits, ", "))
	}
	moduleClientPatches = append(moduleClientPatches, clientPatch{name: name, source: src})
	return true
}

// clientPatchCode is the code sent for one patch: the runner, the patch source and the call.
func clientPatchCode(p clientPatch) string {
	return clientPatchRunner + "\n" + p.source + "\n_gmClientPatch(" + server.PyStringLiteral(p.name) + ", _gm_" + p.name + ")\n"
}

// clientPatchEnabled reads server_settings clientPatches.<name>; anything but 0 is on.
func clientPatchEnabled(name string) bool {
	v, ok := evedb.CachedSetting("clientPatches." + name)
	return !ok || strings.TrimSpace(v) != "0"
}

// clientPatchItems is every enabled patch for server.SendRemoteExecute, embedded ones first.
// They go before the character list answer, like the portrait fix, so the patches are in place
// before the client enters the game.
func clientPatchItems() []server.RemoteExec {
	var out []server.RemoteExec
	for _, list := range [][]clientPatch{clientPatches, moduleClientPatches} {
		for _, p := range list {
			if !clientPatchEnabled(p.name) {
				continue
			}
			out = append(out, server.RemoteExec{Label: p.name, Code: clientPatchCode(p)})
		}
	}
	return out
}
