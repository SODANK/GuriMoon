package character

import (
	"strings"
	"testing"

	"gurimoon/marshal"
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

func TestClientPatchArgs(t *testing.T) {
	p := clientPatch{name: "demo", source: "def _gm_demo():\n    return 1\n"}
	args := clientPatchArgs(p)
	if len(args.Items) != 1 {
		t.Fatalf("args has %d items, want 1", len(args.Items))
	}
	code := args.Items[0].(marshal.PyString).Value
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
