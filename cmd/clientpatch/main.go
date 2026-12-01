// Command clientpatch removes the client script patches older versions of this tool installed
// into an RMR client.
//
//	go run ./cmd/clientpatch [-apply] [-client dir]   (no -apply is a dry run)
//
// It installs nothing any more. The UI patches it used to copy in (asteroidlock,
// bountyportraits, contextmenu, industry, jukebox) are pushed by the server at the character
// list (server/character/clientpatches.go) and need nothing installed; researchfacility was
// dropped. This deletes script/gurimoon_<name>.py and the pre-rename eveclassic_<name>.py for
// each, and the marker block that ran them from my_autoexec.py. Anything else in
// my_autoexec.py, and its .pre-gurimoon / .pre-eveclassic backups, is left alone.
//
// A running client keeps the copies it already loaded until restarted; the pushed patches see
// them in place and skip themselves.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"gurimoon/config"
)

const (
	blockBegin = "# >>> gurimoon client patches (managed by cmd/clientpatch -- do not edit) >>>"
	blockEnd   = "# <<< gurimoon client patches <<<"
	autoexec   = "my_autoexec.py"
	filePrefix = "gurimoon_"

	// Names written by clients patched before the rename.
	legacyBlockBegin = "# >>> eveclassic client patches (managed by cmd/clientpatch -- do not edit) >>>"
	legacyBlockEnd   = "# <<< eveclassic client patches <<<"
	legacyFilePrefix = "eveclassic_"
)

// removed lists every patch this tool ever installed.
var removed = []string{"asteroidlock", "bountyportraits", "contextmenu", "industry", "jukebox", "researchfacility"}

// stripBlock removes the marker block, current or legacy, and the blank line before it,
// and reports whether there was one.
func stripBlock(s string) (string, bool) {
	s, cur := stripMarked(s, blockBegin, blockEnd)
	s, old := stripMarked(s, legacyBlockBegin, legacyBlockEnd)
	return s, cur || old
}

// stripMarked removes one begin..end marker block and the blank line before it.
func stripMarked(s, begin, end string) (string, bool) {
	i := strings.Index(s, begin)
	if i < 0 {
		return s, false
	}
	j := strings.Index(s[i:], end)
	if j < 0 {
		return s, false // half a block: leave it for a human
	}
	return cutBlock(s, i, i+j+len(end)), true
}

// cutBlock drops s[i:stop] plus the line breaks after it, keeping the text before it
// separated from what follows by one line break.
func cutBlock(s string, i, stop int) string {
	end := stop
	for end < len(s) && (s[end] == '\r' || s[end] == '\n') {
		end++
	}
	head := strings.TrimRight(s[:i], "\r\n")
	if head != "" {
		head += detectEOL(s)
	}
	return head + s[end:]
}

func detectEOL(s string) string {
	if strings.Contains(s, "\r\n") || s == "" {
		return "\r\n"
	}
	return "\n"
}

func main() {
	apply := flag.Bool("apply", false, "write changes (default: dry-run report)")
	flag.Bool("uninstall", false, "accepted for old command lines; removing is all this tool does")
	cfgPath := flag.String("config", "config.json", "config.json path")
	clientFlag := flag.String("client", "", "client folder (default: esp.clientPath from config)")
	flag.Parse()

	client := *clientFlag
	if client == "" {
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			log.Fatalf("need -client, or a readable config: %v", err)
		}
		client = cfg.ESP.ClientPath
	}
	if client == "" {
		log.Fatal("no client path: set esp.clientPath in config.json or pass -client")
	}
	scriptDir := filepath.Join(client, "script")
	if _, err := os.Stat(filepath.Join(scriptDir, "sys", "autoexec.py")); err != nil {
		log.Fatalf("%s does not look like an RMR client folder (no script/sys/autoexec.py): %v", client, err)
	}

	var actions []string
	var writes []func() error

	axPath := filepath.Join(scriptDir, autoexec)
	orig, err := os.ReadFile(axPath)
	if err != nil && !os.IsNotExist(err) {
		log.Fatalf("read %s: %v", axPath, err)
	}
	if stripped, had := stripBlock(string(orig)); had {
		actions = append(actions, "remove the patch block from "+autoexec)
		writes = append(writes, func() error { return os.WriteFile(axPath, []byte(stripped), 0o644) })
	} else if bytes.Contains(orig, []byte("client patches (managed by cmd/clientpatch")) {
		fmt.Printf("  %s has a patch block with no end marker; left for you to remove\n", autoexec)
	}

	for _, name := range removed {
		for _, prefix := range []string{filePrefix, legacyFilePrefix} {
			path := filepath.Join(scriptDir, prefix+name+".py")
			if _, err := os.Stat(path); err == nil {
				actions = append(actions, "delete "+filepath.Base(path))
				writes = append(writes, func() error { return os.Remove(path) })
			}
		}
	}

	fmt.Printf("client: %s\n", client)
	if len(actions) == 0 {
		fmt.Println("nothing to do")
		return
	}
	for _, a := range actions {
		fmt.Println("  " + a)
	}
	if !*apply {
		fmt.Println("DRY RUN — rerun with -apply")
		return
	}
	for _, w := range writes {
		if err := w(); err != nil {
			log.Fatalf("write: %v", err)
		}
	}
	fmt.Println("removed. Restart the client.")
}
