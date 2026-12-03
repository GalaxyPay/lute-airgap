package qrstream

import "errors"

// base45 is RFC 9285: every 2 bytes become 3 characters from the QR
// alphanumeric set, and a last odd byte becomes 2.
const base45Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

var base45Value [256]int8

func init() {
	for i := range base45Value {
		base45Value[i] = -1
	}
	for i := 0; i < len(base45Alphabet); i++ {
		base45Value[base45Alphabet[i]] = int8(i)
	}
}

func base45Encode(src []byte) string {
	out := make([]byte, 0, (len(src)+1)/2*3)
	for i := 0; i+1 < len(src); i += 2 {
		n := int(src[i])<<8 | int(src[i+1])
		out = append(out, base45Alphabet[n%45], base45Alphabet[n/45%45], base45Alphabet[n/2025])
	}
	if len(src)%2 == 1 {
		n := int(src[len(src)-1])
		out = append(out, base45Alphabet[n%45], base45Alphabet[n/45])
	}
	return string(out)
}

var errBase45 = errors.New("invalid base45")

func base45Decode(s string) ([]byte, error) {
	if len(s)%3 == 1 {
		return nil, errBase45
	}
	out := make([]byte, 0, len(s)/3*2+1)
	digit := func(c byte) (int, bool) {
		v := base45Value[c]
		return int(v), v >= 0
	}
	for i := 0; i < len(s); i += 3 {
		c, ok0 := digit(s[i])
		d, ok1 := digit(s[i+1])
		if !ok0 || !ok1 {
			return nil, errBase45
		}
		if i+2 == len(s) {
			n := c + d*45
			if n > 0xFF {
				return nil, errBase45
			}
			out = append(out, byte(n))
			break
		}
		e, ok2 := digit(s[i+2])
		if !ok2 {
			return nil, errBase45
		}
		n := c + d*45 + e*2025
		if n > 0xFFFF {
			return nil, errBase45
		}
		out = append(out, byte(n>>8), byte(n))
	}
	return out, nil
}
