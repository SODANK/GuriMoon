package character

import (
	"strings"
	"testing"
)

func TestClientPatchesWellFormed(t *testing.T) {
	entries, err := clientPatchFS.ReadDir("clientpatches")
	if err != nil {
		t.Fatal(err)
	}
	if len(clientPatches) != len(entries) {
		t.Fatalf("loaded %d client patches from %d embedded files", len(clientPatches), len(entries))
	}
	want := []string{"asteroidlock", "audiolib", "autopilotloop", "bountyportraits", "contextmenu", "ctrllock", "damagefx", "dblclick", "engines", "flyby", "fxsounds", "industry", "jukebox", "reprocessmenu", "shiplod", "structuresfx", "turretsfx", "uisfx", "uisound"}
	for i, p := range clientPatches {
		if i >= len(want) || p.name != want[i] {
			t.Fatalf("client patch %d is %q, want the list %v", i, p.name, want)
		}
		if strings.Contains(p.source, "\r") {
			t.Errorf("%s: source still has CR", p.name)
		}
		if strings.Contains(p.source, "\t") {
			t.Errorf("%s: tab in source; Python 2.3 indentation here is spaces", p.name)
		}
		// Every exit of the patch function says whether it applied.
		if !strings.HasSuffix(p.source, "\n    return 1\n") {
			t.Errorf("%s: _gm_%s() does not end in return 1", p.name, p.name)
		}
	}
}

func TestClientPatchCode(t *testing.T) {
	p := clientPatch{name: "demo", source: "def _gm_demo():\n    return 1\n"}
	code := clientPatchCode(p)
	if !strings.HasPrefix(code, clientPatchRunner) {
		t.Error("code does not start with the runner")
	}
	if !strings.HasSuffix(code, "\n_gmClientPatch('demo', _gm_demo)\n") {
		t.Errorf("code does not end in the call: %q", code[len(code)-60:])
	}
}

func TestRegisterModuleClientPatch(t *testing.T) {
	saved := moduleClientPatches
	defer func() { moduleClientPatches = saved }()
	moduleClientPatches = nil

	if !RegisterModuleClientPatch("demo", "def _gm_demo():\r\n    return 1\r\n") {
		t.Fatal("well-formed patch refused")
	}
	if len(moduleClientPatches) != 1 || strings.Contains(moduleClientPatches[0].source, "\r") {
		t.Fatalf("patch not stored LF-only: %+v", moduleClientPatches)
	}
	if RegisterModuleClientPatch("demo", "def _gm_demo():\n    return 1\n") {
		t.Error("duplicate module patch accepted")
	}
	if len(clientPatches) > 0 && RegisterModuleClientPatch(clientPatches[0].name, "def _gm_"+clientPatches[0].name+"():\n    return 1\n") {
		t.Error("module patch shadowing an embedded patch accepted")
	}
	if RegisterModuleClientPatch("other", "def _gm_demo():\n    return 1\n") {
		t.Error("patch without its own _gm_ function accepted")
	}
	if RegisterModuleClientPatch("bad name", "def _gm_bad name():\n    return 1\n") {
		t.Error("non-identifier name accepted")
	}
	if len(moduleClientPatches) != 1 {
		t.Errorf("have %d module patches, want 1", len(moduleClientPatches))
	}
}

// TestClientPythonRiskyCalls: every piece of client Python in this repository uses only the
// risky calls riskyAllowed lists for it.
func TestClientPythonRiskyCalls(t *testing.T) {
	sources := map[string]string{
		"portraitfix": portraitFixSource,
		"npcchatter":  npcChatterSource,
	}
	for _, p := range clientPatches {
		sources[p.name] = p.source
	}
	for name, src := range sources {
		if hits := unreviewedRisky(name, src); len(hits) > 0 {
			t.Errorf("%s uses unreviewed risky calls %v: remove them, or review and add them to riskyAllowed", name, hits)
		}
	}
	// Every exemption is still used, so a dropped call does not leave a stale allowance behind.
	for name, allowed := range riskyAllowed {
		src, ok := sources[name]
		if !ok {
			t.Errorf("riskyAllowed names %s, which is not a client Python source", name)
			continue
		}
		have := map[string]bool{}
		for _, h := range riskyPython(src) {
			have[h] = true
		}
		for _, a := range allowed {
			if !have[a] {
				t.Errorf("riskyAllowed[%s] lists %q, which it no longer uses", name, a)
			}
		}
	}
}

func TestRiskyPython(t *testing.T) {
	cases := []struct {
		src  string
		want string // "" = no hits
	}{
		{"import subprocess\n", "subprocess"},
		{"os.system('x')\n", "os.system"},
		{"os.popen('x')\n", "os.popen"},
		{"os.remove(p)\n", "os.remove"},
		{"f = open(p, 'w')\n", "open("},
		{"x = file(p)\n", "file("},
		{"    exec src in ns\n", "exec"},
		{"if 1: exec(src)\n", "exec"},
		{"m = __import__('os')\n", "__import__"},
		{"v = eval(s)\n", "eval("},
		{"import urllib\n", "network module"},
		{"import _winreg\n", "native module"},
		{"# os.system('x') in a comment\n", ""},
		{"d = {}  # cue file (no args)\n", ""},
		{"s = '#'; os.system(s)\n", "os.system"},
		{"s = \"it's #\"; open(p)\n", "open("},
		{"wnd.open()\nself.Open(1)\n", ""},
		{"doc = 'exec\\'d by the client'\n", ""},
		{"t = blue.os.GetTime()\n", ""},
		{"x.eval(1)\nself.compile(2)\n", ""},
	}
	for _, c := range cases {
		got := strings.Join(riskyPython(c.src), ",")
		if got != c.want {
			t.Errorf("riskyPython(%q) = %q, want %q", c.src, got, c.want)
		}
	}
}
