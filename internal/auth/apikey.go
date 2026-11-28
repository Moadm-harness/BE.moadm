package auth

import "net/http"

const KeyPrefix = "mk_"

func Generate() (string, error) {
	return "", nil
}

func Hash(key string) string {
	return ""
}

func Prefix(key string) string {
	return ""
}

func ParseBearer(h http.Header) (string, bool) {
	return "", false
}
