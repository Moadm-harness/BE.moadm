package app_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestBodyLimit_DefaultRoutesKeep64KB(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	big := strings.Repeat("a", 70*1024)
	cases := map[string]struct{ path, auth, body string }{
		"login":    {"/v1/auth/login", "", `{"email":"big@example.com","password":"` + big + `"}`},
		"kit_save": {"/v1/kits", bearer(acc.Token), `{"name":"` + big + `","answers":{"tool":["claude"],"lang":["py"]}}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			expectError(t, e.do(http.MethodPost, tc.path, tc.auth, tc.body), http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE")
		})
	}
}

func TestBodyLimit_LoginUnder64KBIsNotRejectedForSize(t *testing.T) {
	e := newEnv(t)
	acc := e.newAccount()
	pad := strings.Repeat(" ", 60*1024)
	r := e.do(http.MethodPost, "/v1/auth/login", "", `{"email":"`+acc.Email+`","password":"`+testPassword+`"}`+pad)
	expectStatus(t, r, http.StatusOK)
}
