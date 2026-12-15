package redact_test

import (
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/crash"
	"github.com/spacingmind/smind/internal/learning/redact"
)

// TestRedact_ParityBetweenLearningAndCrash verifies that every shared secret
// token shape and credential header is scrubbed by both internal/learning/redact
// and internal/crash (#1566), so neither redactor leaks a secret the other catches.
func TestRedact_ParityBetweenLearningAndCrash(t *testing.T) {
	lr := redact.New(nil, nil)
	cases := []struct {
		name   string
		input  string
		secret string
	}{
		{"github ghp 16-char", "token " + "ghp_" + "0123456789abcdef", "0123456789abcdef"},
		{"github gho 16-char", "token " + "gho_" + "ABCDEFGHIJKLMNOP", "ABCDEFGHIJKLMNOP"},
		{"github pat 16-char", "github_pat_" + "11ABCDEFGHijklMNOP", "11ABCDEFGHijklMNOP"},
		{"sk key 8-char", "key " + "sk-" + "12345678", "sk-12345678"},
		{"sk proj key", "key " + "sk-proj-" + "abcdefghijklmnop123", "abcdefghijklmnop123"},
		{"aws AKIA", "aws " + "AKIA" + "IOSFODNN7EXAMPLE", "IOSFODNN7EXAMPLE"},
		{"aws ASIA", "aws " + "ASIA" + "IOSFODNN7EXAMPLE", "IOSFODNN7EXAMPLE"},
		{"jwt short", "eyJabcde" + ".eyJfghij" + ".sig123", "eyJfghij"},
		{"slack xoxb 8-char", "slack " + "xoxb-" + "12345678", "xoxb-12345678"},
		{"slack xapp", "app " + "xapp-" + "1-A0B1C2D3E4", "1-A0B1C2D3E4"},
		{"google api key", "g " + "AIza" + "SyDaGmWKa4JsXZ-HjGw7ISLn_3namBGqe", "SyDaGmWKa4JsXZ"},
		{"google oauth ya29", "tok " + "ya29." + "a0AfH6SMBx9cDeFgHiJkLmNoPq", "a0AfH6SMBx9cDeFgHiJkLmNoPq"},
		{"gitlab pat", "tok " + "glpat-" + "AbCdEf0123456789", "AbCdEf0123456789"},
		{"npm token", "tok " + "npm_" + "abcdefghijklmnopqrst", "abcdefghijklmnopqrst"},
		{"hf token", "tok " + "hf_" + "abcdefghijklmnopqrst", "abcdefghijklmnopqrst"},
		{"stripe sk_live", "tok " + "sk_live_" + "1234567890ab", "1234567890ab"},
		{"stripe pk_live", "tok " + "pk_live_" + "1234567890ab", "1234567890ab"},
		{"bearer short", "Bearer " + "shortTok1", "shortTok1"},
		{"basic auth", "Basic " + "dXNlcjpwYXNz", "dXNlcjpwYXNz"},
		{"authorization header", "Authorization: Digest " + "opaque-secret-val", "opaque-secret-val"},
		{"proxy-authorization header", "Proxy-Authorization: Basic " + "cHJveHk6c2VjcmV0", "cHJveHk6c2VjcmV0"},
		{"cookie header", "Cookie: session=" + "s3cr3tCookieVal; theme=dark", "s3cr3tCookieVal"},
		{"set-cookie header", "Set-Cookie: sid=" + "xyz987secret; HttpOnly", "xyz987secret"},
		{"scheme cred token", "token " + "AbCdEf1234567890", "AbCdEf1234567890"},
		{"url userinfo", "https://alice:" + "superSecretPw" + "@example.com/repo", "superSecretPw"},
		{"pem private key", "-----BEGIN RSA PRIVATE KEY-----\nMIIE" + "secretBody\n-----END RSA PRIVATE KEY-----", "secretBody"},
		{"pgp private key block", "-----BEGIN PGP PRIVATE KEY BLOCK-----\nlQOY" + "secretPgp\n-----END PGP PRIVATE KEY BLOCK-----", "secretPgp"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotLearn := lr.String(tc.input)
			if strings.Contains(gotLearn, tc.secret) {
				t.Errorf("learning/redact leaked %q in %q -> %q", tc.secret, tc.input, gotLearn)
			}
			gotCrash := crash.Redact(tc.input, "/home/tester", "/home/tester/.smind")
			if strings.Contains(gotCrash, tc.secret) {
				t.Errorf("crash.Redact leaked %q in %q -> %q", tc.secret, tc.input, gotCrash)
			}
		})
	}
}
