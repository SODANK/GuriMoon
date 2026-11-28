package contentpkg

import (
	"html"
	"regexp"
	"strings"
)

// Package text reaches players: the client renders mission briefings, agent conversation,
// transmissions, popups, offer and Show Info text as HTML, and a link or form there can call
// client services (localsvc:) or open outside sites. Content authored on this server may use any
// markup; content from a package may use display markup and Show Info links only.
//
// markupProblem checks one text value and returns what is not allowed, or "". The text is
// checked after HTML entities are decoded, so &#108;ocalsvc: is caught like localsvc:.

var (
	// tagPattern finds a tag: its name and everything up to the closing bracket.
	tagPattern = regexp.MustCompile(`<\s*/?\s*([a-zA-Z][a-zA-Z0-9]*)([^>]*)>?`)
	// attrPattern finds name=value pairs inside a tag, quoted or not.
	attrPattern = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*("[^"]*"|'[^']*'|[^\s>]*)`)
	// remoteURL is any scheme://, the way outside addresses are written (res:// excepted).
	remoteURL = regexp.MustCompile(`[a-z][a-z0-9+.\-]*://`)
	// schemePattern reads the scheme of a link value.
	schemePattern = regexp.MustCompile(`^([a-z][a-z0-9+.\-]*):`)
)

// blockedTags take input or load or run something; none belongs in game text.
var blockedTags = map[string]bool{
	"form": true, "input": true, "textarea": true, "button": true, "select": true, "option": true,
	"script": true, "style": true, "iframe": true, "frame": true, "frameset": true, "object": true,
	"embed": true, "applet": true, "meta": true, "link": true, "base": true, "svg": true, "math": true,
}

// linkAttrs are the attributes whose value the client follows or loads.
var linkAttrs = map[string]bool{
	"href": true, "src": true, "action": true, "formaction": true, "url": true, "background": true,
	"data": true, "lowsrc": true, "dynsrc": true, "poster": true, "codebase": true, "cite": true,
}

// allowedSchemes may appear in a link: Show Info and route links, and client resources.
var allowedSchemes = map[string]bool{"showinfo": true, "showrouteto": true, "res": true, "icon": true, "typeicon": true}

// bannedText is caught anywhere, inside a tag or not.
var bannedText = []string{"localsvc:", "javascript:", "vbscript:", "livescript:", "data:text", "file:"}

func markupProblem(s string) string {
	if !strings.ContainsAny(s, "<&:") {
		return ""
	}
	// Decode until stable: the client decodes once, so this is stricter than needed.
	t := s
	for i := 0; i < 4; i++ {
		u := html.UnescapeString(t)
		if u == t {
			break
		}
		t = u
	}
	t = strings.ToLower(t)
	for _, b := range bannedText {
		if strings.Contains(t, b) {
			return "holds " + strings.TrimSuffix(b, ":") + " markup, which packages may not carry"
		}
	}
	for _, m := range remoteURL.FindAllString(t, -1) {
		if m != "res://" {
			return "holds a web address (" + m + "), which packages may not carry"
		}
	}
	for _, m := range tagPattern.FindAllStringSubmatch(t, -1) {
		name, rest := m[1], m[2]
		if blockedTags[name] {
			return "holds a <" + name + "> tag, which packages may not carry"
		}
		// <url=showinfo:...> is the client's own link form.
		if r := strings.TrimSpace(rest); strings.HasPrefix(r, "=") {
			target := ""
			if f := strings.Fields(r[1:]); len(f) > 0 {
				target = f[0]
			}
			if msg := linkProblem(target); msg != "" {
				return msg
			}
		}
		for _, a := range attrPattern.FindAllStringSubmatch(rest, -1) {
			attr, val := a[1], strings.Trim(a[2], `"'`)
			switch {
			case strings.HasPrefix(attr, "on"):
				return "holds an " + attr + " handler, which packages may not carry"
			case attr == "style" && (strings.Contains(val, "url(") || strings.Contains(val, "expression(")):
				return "holds a style that loads something, which packages may not carry"
			case linkAttrs[attr]:
				if msg := linkProblem(val); msg != "" {
					return msg
				}
			}
		}
	}
	return ""
}

// linkProblem checks one link value: empty, a fragment, or an allowed scheme.
func linkProblem(v string) string {
	v = strings.TrimSpace(strings.Trim(strings.TrimSpace(v), `"'`))
	if v == "" || strings.HasPrefix(v, "#") {
		return ""
	}
	m := schemePattern.FindStringSubmatch(v)
	if m == nil {
		return "holds a link without a showinfo: or res: target, which packages may not carry"
	}
	if !allowedSchemes[m[1]] {
		return "holds a " + m[1] + ": link, which packages may not carry (only showinfo, showrouteto and res)"
	}
	return ""
}
