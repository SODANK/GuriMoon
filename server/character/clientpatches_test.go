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
	want := []string{"asteroidlock", "bountyportraits", "contextmenu", "ctrllock", "industry", "jukebox", "reprocessmenu"}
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
