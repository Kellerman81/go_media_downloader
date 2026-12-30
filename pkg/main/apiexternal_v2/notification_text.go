package apiexternal_v2

import "unicode/utf8"

// TruncateRunes cuts s to at most n characters without splitting a UTF-8
// sequence: notification services refuse texts over their limit.
func TruncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}

	return string([]rune(s)[:n])
}
