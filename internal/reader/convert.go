package reader

import "math/rand"

const keyChars = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ"

func GenerateKey() string {
	var b [8]byte
	for i := range b {
		b[i] = keyChars[rand.Intn(len(keyChars))]
	}
	return string(b[:])
}
