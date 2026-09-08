package provider

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// newClientToken returns an idempotency token for the write operations.
//
// crypto/rand rather than a UUID dependency: the token only has to be unique per
// request, and a provider that can lock people out of an account should carry as
// few dependencies as it can. The timestamp prefix keeps tokens sortable in a
// CloudTrail trace, which is where anyone debugging a bad apply will be looking.
func newClientToken() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// rand.Read on a healthy system does not fail; if it does, a
		// timestamp-only token is still unique enough for one apply.
		return fmt.Sprintf("tf-%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("tf-%d-%s", time.Now().Unix(), hex.EncodeToString(buf))
}
