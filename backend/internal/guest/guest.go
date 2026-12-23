package guest

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	IDPrefix      = "guest-"
	MaxNameLen    = 40
	idRandomBytes = 16
)

func NewID() (string, error) {
	b := make([]byte, idRandomBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return IDPrefix + hex.EncodeToString(b), nil
}

func IsID(s string) bool {
	hexPart, ok := strings.CutPrefix(s, IDPrefix)
	if !ok || len(hexPart) != idRandomBytes*2 {
		return false
	}
	_, err := hex.DecodeString(hexPart)
	return err == nil
}

func CleanName(raw string) (string, bool) {
	name := strings.Join(strings.Fields(raw), " ")
	if name == "" || utf8.RuneCountInString(name) > MaxNameLen {
		return "", false
	}
	for _, r := range name {
		if !unicode.IsGraphic(r) {
			return "", false
		}
	}
	return name, true
}
