package esp

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// The default editor preset must reproduce the editor's original palette, so
// an unconfigured server shows the editor as it always looked.
func TestEditorThemeDefaultMatchesOriginal(t *testing.T) {
	want := map[string]string{
		"--ed-bg":    "#100505",
		"--ed-deep":  "#140909",
		"--ed-panel": "#180d0d",
		"--ed-input": "#1e1212",
		"--ed-btn":   "#2a1a1a",
		"--ed-line":  "#3a2a2a",
		"--ed-row":   "#3a1a1a",
		"--ed-sel":   "#4a1a1a",
		"--ed-on":    "#5a2e2e",
	}
	p := editorThemePresets[0]
	got := map[string]string{}
	for _, kv := range editorThemeVars(p.Window, p.Background) {
		got[kv[0]] = kv[1]
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %s, want %s", k, got[k], v)
		}
	}
}

// After the rewrite the bundle keeps the original palette only where Three.js
// needs a literal colour: fallbacks after window.edTheme, and the scene light.
func TestEditorBundleRewrite(t *testing.T) {
	dist, err := fs.Sub(editorFS, "editor/dist")
	if err != nil {
		t.Fatal(err)
	}
	a := &editorAssets{}
	a.load(dist)
	if len(a.js) == 0 || a.index == nil {
		t.Fatal("no editor files loaded")
	}
	palette := regexp.MustCompile(`#(120a0a|140a0a|180d0d|1a0e0e|1e1212|2a1a1a|3a2a2a|3a1a1a|4a1a1a|5a2e2e|e0d0c8|e8e0dd|eebbaa|cc9888|bb9888|aa9888|aa7a7a|9a6a6a|8a5a5a|7a5a5a|7a4a4a|100505|5a2a2a)`)
	allowed := []string{
		"edTheme?.bg||`#100505`",
		"edTheme?.grid||`#3a1a1a`",
		"edTheme?.gridHi||`#5a2a2a`",
		"intensity:.2,color:`#cc9888`",
	}
	for name, b := range a.js {
		s := string(b)
		for _, ok := range allowed {
			s = strings.ReplaceAll(s, ok, "")
		}
		for _, loc := range palette.FindAllStringIndex(s, -1) {
			lo, hi := max(0, loc[0]-50), min(len(s), loc[1]+30)
			t.Errorf("%s: palette colour left: %s", name, s[lo:hi])
		}
	}
	if !strings.Contains(string(a.index), "var(--ed-bg)") {
		t.Error("index.html body background not rewritten")
	}
	if !strings.Contains(editorThemeHead(), "window.edTheme=") {
		t.Error("theme head missing window.edTheme")
	}
}
