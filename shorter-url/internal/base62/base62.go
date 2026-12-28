// Package base62 turns numeric IDs into 7-character short codes.
package base62

import "fmt"

const (
	alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

	// Length is the length of every short code.
	Length = 7
	// Max is the highest ID that fits in a code: 62^7 - 1.
	Max = 62*62*62*62*62*62*62 - 1
)

// Encode returns id in base62, left-padded with '0' to Length characters.
func Encode(id uint64) (string, error) {
	if id > Max {
		return "", fmt.Errorf("base62: ID %d does not fit in %d characters", id, Length)
	}
	var code [Length]byte
	for i := Length - 1; i >= 0; i-- {
		code[i] = alphabet[id%62]
		id /= 62
	}
	return string(code[:]), nil
}

// Valid reports whether s is exactly Length characters of the alphabet.
func Valid(s string) bool {
	if len(s) != Length {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}
