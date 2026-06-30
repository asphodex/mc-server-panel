package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
)

// newID returns a short random hex identifier.
func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// jsonLine encodes a single string as a compact JSON string for SSE payloads.
func jsonLine(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
