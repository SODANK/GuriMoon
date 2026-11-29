package esp

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"math"
	"net/http"
	"path"
	"strings"
	"sync"
)

// Dungeon editor colour scheme. Saved apart from the ESP page scheme, edited
// on the same /theme page. The editor SPA (esp/editor/dist) hardcodes its
// maroon palette as inline styles, so serveEditor rewrites those colours to
// --ed-* CSS variables when it serves the bundle and injects the variables
// into index.html. The embedded build itself stays untouched.

const (
	editorThemeWindowKey     = "esp.theme.editor.window"
	editorThemeBackgroundKey = "esp.theme.editor.background"
)

// editorThemePresets lists the editor dropdown presets. The first entry is the
// default and reproduces the editor's original maroon palette.
var editorThemePresets = append([]themePreset{
	{"Editor Maroon", themeLayer{24, 13, 13, 255}, themeLayer{16, 5, 5, 255}},
}, themePresets...)

// loadEditorTheme answers the saved editor layers, else the editor default.
func loadEditorTheme() (win, bg themeLayer) {
	return loadThemeLayer(editorThemeWindowKey, editorThemePresets[0].Window),
		loadThemeLayer(editorThemeBackgroundKey, editorThemePresets[0].Background)
}

// themeLightness answers the HSL lightness of c, 0..1.
func themeLightness(c themeRGB) float64 {
	return (math.Max(c.R, math.Max(c.G, c.B)) + math.Min(c.R, math.Min(c.G, c.B))) / 2 / 255
}

// editorThemeVars derives the editor CSS variables from the two layers.
// Control colours sit a fixed lightness step above the panel; text colours
// keep a fixed lightness so they stay readable. With the default preset the
// results land on the editor's original hex values. The JS in
// templates/theme.html ports this function for the live preview; change both.
func editorThemeVars(win, bg themeLayer) [][2]string {
	page := themeMix(themeRGB{}, bg.rgb(), float64(bg.A)/255)
	panel := themeMix(page, win.rgb(), float64(win.A)/255)
	l := themeLightness(panel)
	step := func(satMul, dl float64) string { return themeAccent(panel, satMul, math.Min(1, l+dl)).hex() }
	text := func(satMul, light float64) string { return themeAccent(panel, satMul, light).hex() }
	return [][2]string{
		{"--ed-bg", page.hex()},
		{"--ed-deep", themeMix(page, panel, 0.5).hex()},
		{"--ed-panel", panel.hex()},
		{"--ed-input", step(0.84, 0.022)},
		{"--ed-btn", step(0.79, 0.061)},
		{"--ed-line", step(0.54, 0.124)},
		{"--ed-row", step(1.28, 0.092)},
		{"--ed-sel", step(1.62, 0.124)},
		{"--ed-on", step(1.08, 0.195)},
		{"--ed-text", text(0.9, 0.83)},
		{"--ed-text-hi", text(2.3, 0.80)},
		{"--ed-text-btn", text(1.35, 0.667)},
		{"--ed-label", text(0.74, 0.57)},
		{"--ed-text-dim", text(0.64, 0.51)},
		{"--ed-text-mute", text(0.71, 0.447)},
		{"--ed-text-faint", text(0.82, 0.384)},
	}
}

// editorThemeHead answers the <style> and <script> injected into the editor's
// index.html: the --ed-* variables, and window.edTheme for the Three.js scene
// colours, which cannot read CSS variables.
func editorThemeHead() string {
	win, bg := loadEditorTheme()
	vars := editorThemeVars(win, bg)
	get := map[string]string{}
	var b strings.Builder
	b.WriteString(`<style id="ed-theme">:root{`)
	for _, kv := range vars {
		get[kv[0]] = kv[1]
		b.WriteString(kv[0] + ":" + kv[1] + ";")
	}
	b.WriteString("}</style>")
	scene, _ := json.Marshal(map[string]string{
		"bg":     get["--ed-bg"],
		"grid":   get["--ed-row"],
		"gridHi": get["--ed-on"],
	})
	b.WriteString("<script>window.edTheme=" + string(scene) + ";</script>")
	return b.String()
}

// editorBundleReplacer maps the editor bundle's hardcoded palette to the
// --ed-* variables. Three.js colours (scene background, grid) go through
// window.edTheme instead; the scene light and the green/gold/red status
// colours are left alone. Longer, context-bearing patterns start earlier in
// the text than the bare hex they contain, so they win over it.
var editorBundleReplacer = strings.NewReplacer(
	// Three.js: THREE.Color scene background, drei grid colours.
	"(`#100505`)", "(window.edTheme?.bg||`#100505`)",
	"cellColor:`#3a1a1a`", "cellColor:window.edTheme?.grid||`#3a1a1a`",
	"sectionColor:`#5a2a2a`", "sectionColor:window.edTheme?.gridHi||`#5a2a2a`",
	// Scene light: keep as is.
	"intensity:.2,color:`#cc9888`", "intensity:.2,color:`#cc9888`",
	// Colours shared with Three.js materials: only their CSS uses.
	"background:`#100505`", "background:`var(--ed-bg)`",
	"1px solid #5a2a2a", "1px solid var(--ed-on)",
	"1px solid #4a2a2a", "1px solid var(--ed-on)",
	// Pure CSS palette.
	"#120a0a", "var(--ed-bg)",
	"#140a0a", "var(--ed-deep)",
	"#180d0d", "var(--ed-panel)",
	"#1a0e0e", "var(--ed-panel)",
	"#1e1212", "var(--ed-input)",
	"#2a1a1a", "var(--ed-btn)",
	"#3a2a2a", "var(--ed-line)",
	"#3a1a1a", "var(--ed-row)",
	"#4a1a1a", "var(--ed-sel)",
	"#5a2e2e", "var(--ed-on)",
	"#e0d0c8", "var(--ed-text)",
	"#e8e0dd", "var(--ed-text)",
	"#eebbaa", "var(--ed-text-hi)",
	"#cc9888", "var(--ed-text-btn)",
	"#bb9888", "var(--ed-text-btn)",
	"#aa9888", "var(--ed-text-btn)",
	"#aa7a7a", "var(--ed-label)",
	"#9a6a6a", "var(--ed-text-dim)",
	"#8a5a5a", "var(--ed-text-mute)",
	"#7a5a5a", "var(--ed-text-mute)",
	"#7a4a4a", "var(--ed-text-faint)",
)

// editorAssets caches the rewritten editor files, built once from the embedded FS.
type editorAssets struct {
	once  sync.Once
	index []byte            // index.html with the palette rewritten, theme not yet injected
	js    map[string][]byte // rewritten .js and .css files by clean path
}

func (a *editorAssets) load(dist fs.FS) {
	a.once.Do(func() {
		a.js = map[string][]byte{}
		if b, err := fs.ReadFile(dist, "index.html"); err == nil {
			a.index = []byte(editorBundleReplacer.Replace(string(b)))
		}
		_ = fs.WalkDir(dist, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if ext := path.Ext(p); ext == ".js" || ext == ".css" {
				if b, err := fs.ReadFile(dist, p); err == nil {
					a.js[p] = []byte(editorBundleReplacer.Replace(string(b)))
				}
			}
			return nil
		})
	})
}

// serveEditor serves the dungeon editor SPA under /editor/ with the editor
// colour scheme applied. Other files fall through to the plain file server.
func serveEditor(dist fs.FS) http.HandlerFunc {
	files := http.StripPrefix("/editor/", http.FileServer(http.FS(dist)))
	assets := &editorAssets{}
	return func(w http.ResponseWriter, r *http.Request) {
		assets.load(dist)
		p := strings.TrimPrefix(path.Clean("/"+strings.TrimPrefix(r.URL.Path, "/editor/")), "/")
		switch {
		case (p == "" || p == "." || p == "index.html") && assets.index != nil:
			page := bytes.Replace(assets.index, []byte("</head>"), []byte(editorThemeHead()+"</head>"), 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(page)
		case assets.js[p] != nil:
			ct := "text/javascript; charset=utf-8"
			if path.Ext(p) == ".css" {
				ct = "text/css; charset=utf-8"
			}
			w.Header().Set("Content-Type", ct)
			_, _ = w.Write(assets.js[p])
		default:
			files.ServeHTTP(w, r)
		}
	}
}
