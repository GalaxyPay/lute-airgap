//go:build dev

package mobile

import "testing"

func TestDevBuildAcceptsShortPassphrases(t *testing.T) {
	if !DevBuild() || PassphraseProblem("a") != "" || PassphraseProblem("") == "" {
		t.Fatal("the dev build should accept any passphrase but an empty one")
	}
}
