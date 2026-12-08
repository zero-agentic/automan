package schema

import (
	"errors"
	"strings"
)

// Punycode (RFC 3492).

const (
	punycodeBase        = 36
	punycodeTMin        = 1
	punycodeTMax        = 26
	punycodeSkew        = 38
	punycodeDamp        = 700
	punycodeInitialBias = 72
	punycodeInitialN    = 128
)

var errPunycode = errors.New("invalid punycode")

func isAcePrefixed(value string) bool {
	return strings.HasPrefix(strings.ToLower(value), "xn--")
}

func adapt(delta, numPoints int, firstTime bool) int {
	if firstTime {
		delta /= punycodeDamp
	} else {
		delta >>= 1
	}
	delta += delta / numPoints
	k := 0
	for delta > ((punycodeBase-punycodeTMin)*punycodeTMax)>>1 {
		delta /= punycodeBase - punycodeTMin
		k += punycodeBase
	}
	return k + ((punycodeBase-punycodeTMin+1)*delta)/(delta+punycodeSkew)
}

func punycodeDecode(value string) (string, error) {
	var output []rune
	n := punycodeInitialN
	i := 0
	bias := punycodeInitialBias
	delimIdx := strings.LastIndexByte(value, '-')
	if delimIdx > 0 {
		for j := 0; j < delimIdx; j++ {
			if value[j] >= 128 {
				return "", errPunycode
			}
			output = append(output, rune(value[j]))
		}
	}
	inIdx := 0
	if delimIdx >= 0 {
		inIdx = delimIdx + 1
	}
	for inIdx < len(value) {
		oldi := i
		w := 1
		for k := punycodeBase; ; k += punycodeBase {
			if inIdx >= len(value) {
				return "", errPunycode
			}
			ch := value[inIdx]
			inIdx++
			var digit int
			switch {
			case ch >= 'a' && ch <= 'z':
				digit = int(ch - 'a')
			case ch >= '0' && ch <= '9':
				digit = int(ch-'0') + 26
			default:
				return "", errPunycode
			}
			i += digit * w
			t := k - bias
			if k <= bias {
				t = punycodeTMin
			} else if k >= bias+punycodeTMax {
				t = punycodeTMax
			}
			if digit < t {
				break
			}
			w *= punycodeBase - t
			if i > 0x10ffff*(len(output)+1) {
				return "", errPunycode
			}
		}
		outLen := len(output) + 1
		bias = adapt(i-oldi, outLen, oldi == 0)
		n += i / outLen
		i %= outLen
		if n > 0x10ffff {
			return "", errPunycode
		}
		output = append(output[:i], append([]rune{rune(n)}, output[i:]...)...)
		i++
	}
	return string(output), nil
}

func digitToChar(digit int) byte {
	if digit < 26 {
		return byte(digit + 'a')
	}
	return byte(digit - 26 + '0')
}

// punycodeEncode encodes a Unicode string into its Punycode payload (what
// follows xn--), for the length of a U-label's A-label.
func punycodeEncode(input string) string {
	var result []byte
	codePoints := []rune(input)
	basicLength := 0
	for _, r := range codePoints {
		if r < 0x80 {
			result = append(result, byte(r))
			basicLength++
		}
	}
	if basicLength > 0 {
		result = append(result, '-')
	}
	n := punycodeInitialN
	delta := 0
	bias := punycodeInitialBias
	handled := basicLength
	for handled < len(codePoints) {
		m := int(^uint(0) >> 1)
		for _, cp := range codePoints {
			if int(cp) >= n && int(cp) < m {
				m = int(cp)
			}
		}
		delta += (m - n) * (handled + 1)
		n = m
		for _, cp := range codePoints {
			if int(cp) < n {
				delta++
			}
			if int(cp) == n {
				q := delta
				for k := punycodeBase; ; k += punycodeBase {
					t := k - bias
					if k <= bias {
						t = punycodeTMin
					} else if k >= bias+punycodeTMax {
						t = punycodeTMax
					}
					if q < t {
						break
					}
					result = append(result, digitToChar(t+(q-t)%(punycodeBase-t)))
					q = (q - t) / (punycodeBase - t)
				}
				result = append(result, digitToChar(q))
				bias = adapt(delta, handled+1, handled == basicLength)
				delta = 0
				handled++
			}
		}
		delta++
		n++
	}
	return string(result)
}
