package main

import (
	"crypto/sha256"
	"encoding/hex"
)

// Browser profiles may be shared. Give every native/preview instance its own
// cookie name as well as its own token; the frontend also sends the token header.
func (d *desktop) sessionCookieName() string {
	sum := sha256.Sum256([]byte(d.origin + "\x00" + d.token))
	return "wx_desktop_session_" + hex.EncodeToString(sum[:12])
}
