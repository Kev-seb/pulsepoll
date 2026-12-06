// Package ids generates unguessable identifiers from crypto/rand.
package ids

import (
	"crypto/rand"
	"encoding/hex"
)

const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// Base62 returns a random string of length n over [A-Za-z0-9].
// Rejection sampling keeps the distribution uniform.
func Base62(n int) string {
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			panic("crypto/rand unavailable: " + err.Error())
		}
		for _, b := range buf {
			if b >= 248 { // 248 = 62*4, discard to avoid modulo bias
				continue
			}
			out = append(out, alphabet[int(b)%62])
			if len(out) == n {
				break
			}
		}
	}
	return string(out)
}

// Hex returns 2*nBytes hex characters of randomness.
func Hex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return hex.EncodeToString(b)
}
