package character

import (
	"regexp"
	"sort"
	"strings"
)

// riskyPython lists the risky calls client Python pushed through server.SendRemoteExecute
// should not need: process spawning, network, dynamic code, file writes and deletes. It catches
// mistakes and makes a reviewer look; it does not stop a determined author (getattr and string
// building get past any text scan). Comments are skipped. Labels come back sorted and
// deduplicated.
func riskyPython(src string) []string {
	var code strings.Builder
	for _, line := range strings.Split(src, "\n") {
		code.WriteString(stripPyComment(line))
		code.WriteByte('\n')
	}
	text := code.String()
	seen := map[string]bool{}
	for _, p := range riskyPatterns {
		for _, m := range p.re.FindAllStringSubmatch(text, -1) {
			label := p.label
			if label == "" {
				label = "os." + m[1]
			}
			seen[label] = true
		}
	}
	out := make([]string, 0, len(seen))
	for l := range seen {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// stripPyComment drops a # comment from one line of Python, leaving a # inside a quoted string.
// Quote state starts fresh on each line, so the lines of a triple-quoted block are scanned as
// code: that is what industry's exec'd source is.
func stripPyComment(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case quote != 0 && ch == '\\':
			i++
		case quote != 0 && ch == quote:
			quote = 0
		case quote == 0 && (ch == '\'' || ch == '"'):
			quote = ch
		case quote == 0 && ch == '#':
			return line[:i]
		}
	}
	return line
}

// riskyPatterns: an empty label means "os.<first submatch>".
var riskyPatterns = []struct {
	label string
	re    *regexp.Regexp
}{
	{"", regexp.MustCompile(`\bos\s*\.\s*(system|popen\w*|spawn\w*|exec\w*|startfile|remove|unlink|rename|renames|rmdir|removedirs|mkdir|makedirs|chmod)\b`)},
	{"subprocess", regexp.MustCompile(`\bsubprocess\b`)},
	{"popen", regexp.MustCompile(`(?:^|[^.\w])popen\w*\s*\(`)},
	{"socket", regexp.MustCompile(`\bsocket\b`)},
	{"network module", regexp.MustCompile(`\b(?:urllib2?|httplib|ftplib|smtplib|telnetlib)\b`)},
	{"native module", regexp.MustCompile(`\b(?:ctypes|_winreg|win32\w*)\b`)},
	{"shutil", regexp.MustCompile(`\bshutil\b`)},
	{"__import__", regexp.MustCompile(`\b__import__\b`)},
	{"eval(", regexp.MustCompile(`(?:^|[^.\w])eval\s*\(`)},
	{"execfile", regexp.MustCompile(`\bexecfile\b`)},
	{"compile(", regexp.MustCompile(`(?:^|[^.\w])compile\s*\(`)},
	{"exec", regexp.MustCompile(`(?m)(?:^|[:;])\s*exec(?:\s+[\w'"(]|\s*\()`)},
	{"open(", regexp.MustCompile(`(?:^|[^.\w])open\s*\(`)},
	{"file(", regexp.MustCompile(`(?:^|[^.\w])file\s*\(`)},
}

// riskyAllowed are reviewed uses of riskyPython hits, by patch name. Adding one is a review
// decision: say in the patch what the call does and why it is safe.
var riskyAllowed = map[string][]string{
	"industry":        {"exec"},               // builds _IPLoadBlueprints from a fixed source string
	"bountyportraits": {"open("},              // reads a cached portrait PNG ('rb')
	"portraitfix":     {"open(", "os.remove"}, // cache version marker; purges listed pilots' cached portraits
}

// unreviewedRisky is riskyPython(src) minus the reviewed uses for name.
func unreviewedRisky(name, src string) []string {
	ok := map[string]bool{}
	for _, l := range riskyAllowed[name] {
		ok[l] = true
	}
	var out []string
	for _, l := range riskyPython(src) {
		if !ok[l] {
			out = append(out, l)
		}
	}
	return out
}
