package server

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	evedb "gurimoon/db"
)

// decodePyStringLiteral undoes PyStringLiteral, and rejects anything PyStringLiteral must never
// emit: a raw quote, backslash, control or non-ASCII byte inside the quotes, or an unknown escape.
func decodePyStringLiteral(t testing.TB, lit string) string {
	t.Helper()
	if len(lit) < 2 || lit[0] != '\'' || lit[len(lit)-1] != '\'' {
		t.Fatalf("not single-quoted: %q", lit)
	}
	body := lit[1 : len(lit)-1]
	var out strings.Builder
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if ch == '\'' || ch < 0x20 || ch >= 0x7f {
			t.Fatalf("raw byte %#x inside literal %q", ch, lit)
		}
		if ch != '\\' {
			out.WriteByte(ch)
			continue
		}
		i++
		if i >= len(body) {
			t.Fatalf("dangling backslash in %q", lit)
		}
		switch body[i] {
		case '\\', '\'':
			out.WriteByte(body[i])
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case 'x':
			if i+2 >= len(body) {
				t.Fatalf("short \\x escape in %q", lit)
			}
			var v byte
			for _, h := range body[i+1 : i+3] {
				v <<= 4
				switch {
				case h >= '0' && h <= '9':
					v |= byte(h - '0')
				case h >= 'a' && h <= 'f':
					v |= byte(h-'a') + 10
				default:
					t.Fatalf("bad hex in %q", lit)
				}
			}
			out.WriteByte(v)
			i += 2
		default:
			t.Fatalf("unknown escape \\%c in %q", body[i], lit)
		}
	}
	return out.String()
}

func TestPyStringLiteral(t *testing.T) {
	cases := map[string]string{
		"":                       `''`,
		"res:/Sound/Music/a.ogg": `'res:/Sound/Music/a.ogg'`,
		"it's":                   `'it\'s'`,
		`a\b`:                    `'a\\b'`,
		"x')\nimport os\n#":      `'x\')\nimport os\n#'`,
		"tab\there\r":            `'tab\there\r'`,
		"\x00\x7f\xff":           `'\x00\x7f\xff'`,
		"café":                   `'caf\xc3\xa9'`,
	}
	for in, want := range cases {
		if got := PyStringLiteral(in); got != want {
			t.Errorf("PyStringLiteral(%q) = %s, want %s", in, got, want)
		}
		if back := decodePyStringLiteral(t, PyStringLiteral(in)); back != in {
			t.Errorf("round trip of %q gave %q", in, back)
		}
	}
}

func FuzzPyStringLiteral(f *testing.F) {
	for _, s := range []string{"", "'", "\\", "\n", "a'b\\c\nd", "\x00\xff", "res:/x.ogg"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		lit := PyStringLiteral(s)
		if strings.ContainsAny(lit, "\n\r") {
			t.Fatalf("literal spans lines: %q", lit)
		}
		if back := decodePyStringLiteral(t, lit); back != s {
			t.Fatalf("round trip of %q gave %q", s, back)
		}
	})
}

func TestRemoteExecKillSwitch(t *testing.T) {
	defer evedb.SetConfigSettingDefaults(map[string]string{})

	evedb.SetConfigSettingDefaults(map[string]string{})
	if !RemoteExecEnabled() {
		t.Fatal("remote exec off with no setting; want on by default")
	}
	evedb.SetConfigSettingDefaults(map[string]string{"remoteExec.enabled": " 0 "})
	if RemoteExecEnabled() {
		t.Fatal("remoteExec.enabled = 0 did not switch it off")
	}
	// Off, nothing is sent: a nil connection would panic if it were used.
	if err := SendRemoteExecute(nil, 1, "test", RemoteExec{Label: "x", Code: "pass\n"}); err != nil {
		t.Fatalf("switched-off send returned %v", err)
	}
}

func TestCodeHash(t *testing.T) {
	// sha256("") is fixed; a change here would orphan every operator's module pins.
	if got := CodeHash(""); got != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("CodeHash(\"\") = %s", got)
	}
}

// TestRemoteExecuteChokepoint keeps every push of client Python going through
// SendRemoteExecute: no other non-test Go file in the tree, overlay modules included, may name
// the OnRemoteExecute notification.
func TestRemoteExecuteChokepoint(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(root, "server", "remoteexec.go")
	needle := []byte(`"OnRemoteExecute"`)
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || path == self {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), string(needle)) {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s sends OnRemoteExecute directly; use server.SendRemoteExecute", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
