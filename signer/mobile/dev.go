//go:build dev

package mobile

// dev is set by the dev build (android/build.sh app-dev): a separate app,
// for trying the UI, that accepts any passphrase of one character or more.
// Never put real keys in it.
const dev = true
