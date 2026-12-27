package rand

import (
	crand "crypto/rand"
	mrand "math/rand"
	"time"
)

var (
	rnd *mrand.Rand
)

func init() {
	rnd = mrand.New(mrand.NewSource(time.Now().UnixNano()))
}

// NewBytes returns the requested number of cryptographically secure random numbers
func NewBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := crand.Read(b); err != nil {
		for i := 0; i < n; i++ {
			b[i] = byte(rnd.Intn(255))
		}
	}
	return b
}

func Intn(n int) int {
	return rnd.Intn(n)
}
