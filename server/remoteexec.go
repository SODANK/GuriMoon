package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"strings"

	evedb "gurimoon/db"
	"gurimoon/marshal"
	evenet "gurimoon/net"
)

// The client's svc.debug.OnRemoteExecute execs any string the server sends, with the
// player's OS rights. Every push of client Python goes through SendRemoteExecute, so there is
// one place to audit, switch off, and review (TestRemoteExecuteChokepoint fails on any other
// "OnRemoteExecute" in the tree).

// RemoteExec is one piece of Python 2.3 source (LF line ends) for the client to exec. Label
// names it in the audit log line.
type RemoteExec struct {
	Label string
	Code  string
}

// RemoteExecEnabled reads server_settings remoteExec.enabled; anything but 0 is on. Off, no
// client Python is pushed at all: client patches, portrait fix, NPC chatter, dungeon music.
func RemoteExecEnabled() bool {
	v, ok := evedb.CachedSetting("remoteExec.enabled")
	return !ok || strings.TrimSpace(v) != "0"
}

// CodeHash is the hex SHA-256 of code, as the audit log and module patch pins use it.
func CodeHash(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

// SendRemoteExecute sends each item as its own OnRemoteExecute notification, so a syntax error
// in one cannot stop the others, and logs one audit line naming every item with the first 8
// hex digits of its code's SHA-256. It stops at the first send error (the connection is gone).
func SendRemoteExecute(c *evenet.Conn, accountID int64, addr string, items ...RemoteExec) error {
	if len(items) == 0 {
		return nil
	}
	if !RemoteExecEnabled() {
		log.Printf("[%s] remote-exec acct=%d: %d item(s) not sent, server_settings remoteExec.enabled = 0", addr, accountID, len(items))
		return nil
	}
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, it.Label+"@"+CodeHash(it.Code)[:8])
	}
	log.Printf("[%s] remote-exec acct=%d %s", addr, accountID, strings.Join(parts, " "))
	for _, it := range items {
		args := marshal.PyTuple{Items: []marshal.PyRep{marshal.PyString{Value: it.Code}}}
		if err := SendNotification(c, accountID, "OnRemoteExecute", "clientID", args); err != nil {
			return fmt.Errorf("remote-exec %s: %w", it.Label, err)
		}
	}
	return nil
}

// PyStringLiteral quotes s as a single-quoted Python 2 byte-string literal. Backslash, quote,
// and every byte outside printable ASCII are escaped, so the result is one line that cannot end
// the string early. Use it for any value spliced into code sent through SendRemoteExecute.
func PyStringLiteral(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('\'')
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\':
			b.WriteString(`\\`)
		case ch == '\'':
			b.WriteString(`\'`)
		case ch == '\n':
			b.WriteString(`\n`)
		case ch == '\r':
			b.WriteString(`\r`)
		case ch == '\t':
			b.WriteString(`\t`)
		case ch < 0x20 || ch >= 0x7f:
			fmt.Fprintf(&b, `\x%02x`, ch)
		default:
			b.WriteByte(ch)
		}
	}
	b.WriteByte('\'')
	return b.String()
}
