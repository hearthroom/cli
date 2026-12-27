// Package jsonnum refuses JSON numbers whose exponents would expand into huge
// plain-digit strings when stored.
package jsonnum

import "strconv"

// Exponents float64 can carry, which covers everything JSON.stringify writes.
const (
	maxExponent = 308
	minExponent = -324
)

// maxExpansion bounds the extra digits all numbers of one value may add, so a
// long list of in-range numbers cannot multiply its size either.
const maxExpansion = 256 << 10

// Bounded reports whether every number stays close to the length it was
// written in. It only scans the text and never evaluates a number. raw should
// be valid JSON; for anything else the answer is unspecified, not a panic.
func Bounded(raw []byte) bool {
	extra := 0
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '"' {
			for i++; i < len(raw) && raw[i] != '"'; i++ {
				if raw[i] == '\\' {
					i++
				}
			}
			continue
		}
		if c != '-' && (c < '0' || c > '9') {
			continue
		}
		exponent := -1
		for ; i < len(raw) && numberByte(raw[i]); i++ {
			if raw[i] == 'e' || raw[i] == 'E' {
				exponent = i + 1
			}
		}
		if exponent >= 0 {
			n, err := strconv.Atoi(string(raw[exponent:i]))
			if err != nil || n > maxExponent || n < minExponent {
				return false
			}
			if extra += max(n, -n); extra > maxExpansion {
				return false
			}
		}
		i-- // the loop steps past the byte that ended the number
	}
	return true
}

func numberByte(c byte) bool {
	return c >= '0' && c <= '9' || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E'
}
