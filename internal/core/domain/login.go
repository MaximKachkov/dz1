package domain

import "regexp"

const MaxLoginLength = 32

var normalizedLoginPattern = regexp.MustCompile(`^[a-z0-9_]{3,}$`)

func IsNormalizedLogin(login string) bool {
	return len(login) <= MaxLoginLength && normalizedLoginPattern.MatchString(login)
}
