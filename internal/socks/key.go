// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

package socks

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"
)

// A key is what a client gives, as its SOCKS5 or HTTP proxy password, to use
// the proxy from another machine: "yb_" and 58 letters and digits that carry
// 256 random bits and a CRC-32 of them. 256 bits leave 128 even to a quantum
// computer's search (Grover's algorithm needs about the square root of the
// number of keys), and that search needs a way to test guesses offline, which
// the proxy never gives: online it answers about one wrong guess a second per
// connection. The check digits tell a mistyped key from a wrong one.
//
// The alphabet is Crockford's base 32 in lower case: no i, l, o or u, so a key
// read off a screen and typed by hand has no look-alikes; o is read as 0 and
// i or l as 1 all the same, and dashes and spaces are skipped.

const (
	keyPrefix = "yb_"
	keyRandom = 32                        // bytes of randomness
	keyBytes  = keyRandom + 4             // and the CRC-32
	keyChars  = (keyBytes*8 + 4) / 5      // 58
	keyLen    = len(keyPrefix) + keyChars // 61
)

var keyEnc = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

var (
	errKeyForm = errors.New("not a key: a key is yb_ and 58 letters and digits")
	errKeyTypo = errors.New("the key is mistyped: its check digits do not match")
)

// NewKey makes a key from the system's random source.
func NewKey() (string, error) {
	var b [keyBytes]byte
	if _, err := rand.Read(b[:keyRandom]); err != nil {
		return "", err
	}
	binary.BigEndian.PutUint32(b[keyRandom:], crc32.ChecksumIEEE(b[:keyRandom]))
	return keyPrefix + keyEnc.EncodeToString(b[:]), nil
}

// keySum reads a key, forgiving case and the look-alikes, and gives the
// SHA-256 of its random part: what the proxy keeps and compares.
func keySum(s string) (sum [sha256.Size]byte, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	rest, ok := strings.CutPrefix(s, keyPrefix)
	if !ok {
		return sum, errKeyForm
	}
	rest = strings.Map(func(r rune) rune {
		switch r {
		case 'o':
			return '0'
		case 'i', 'l':
			return '1'
		case '-', ' ':
			return -1
		}
		return r
	}, rest)
	if len(rest) != keyChars {
		return sum, errKeyForm
	}
	b, err := keyEnc.DecodeString(rest)
	if err != nil || len(b) != keyBytes {
		return sum, errKeyForm
	}
	if crc32.ChecksumIEEE(b[:keyRandom]) != binary.BigEndian.Uint32(b[keyRandom:]) {
		return sum, errKeyTypo
	}
	return sha256.Sum256(b[:keyRandom]), nil
}
