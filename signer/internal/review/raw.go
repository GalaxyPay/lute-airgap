package review

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
	"github.com/algorand/go-codec/codec"
)

// addressKeys are the transaction fields whose 32 bytes are an address:
// shown as one, so it can be compared with the summary. The one-letter keys
// are the asset roles inside "apar" and the address of an access-list
// entry.
var addressKeys = map[string]bool{
	"snd": true, "rcv": true, "close": true, "rekey": true,
	"asnd": true, "arcv": true, "aclose": true, "fadd": true,
	"m": true, "r": true, "f": true, "c": true, "d": true,
}

var rawHandle = func() *codec.MsgpackHandle {
	h := new(codec.MsgpackHandle)
	h.MapType = reflect.TypeOf(map[string]any(nil))
	// Text (msgpack str) as strings; bytes (bin) stay []byte.
	h.RawToString = true
	return h
}()

// Raw renders a transaction as indented JSON with its own short field
// names, as Lute's "View raw" does: the canonical encoding that is signed,
// with nothing left out or explained. Addresses are written in base32,
// other bytes in base64. Every character outside printable ASCII is
// escaped, so nothing in a field can disguise itself as something else.
func Raw(tx types.Transaction) string {
	var fields map[string]any
	if err := codec.NewDecoderBytes(msgpack.Encode(tx), rawHandle).Decode(&fields); err != nil {
		return "(the transaction could not be shown: " + err.Error() + ")"
	}
	out, err := json.MarshalIndent(rawValue("", fields), "", "  ")
	if err != nil {
		return "(the transaction could not be shown: " + err.Error() + ")"
	}
	return asciiOnly(string(out))
}

// rawValue makes a decoded msgpack value fit for JSON, key being the name
// of the field it is in.
func rawValue(key string, v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = rawValue(k, x)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			name := fmt.Sprint(k)
			out[name] = rawValue(name, x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		// "apat" is the list of foreign accounts.
		elem := key
		if key != "apat" {
			elem = ""
		}
		for i, x := range v {
			out[i] = rawValue(elem, x)
		}
		return out
	case []byte:
		if len(v) == len(types.Address{}) && (addressKeys[key] || key == "apat") {
			return types.Address(v).String()
		}
		return base64.StdEncoding.EncodeToString(v)
	default:
		return v
	}
}

// asciiOnly escapes every rune outside printable ASCII as JSON does, \uXXXX
// (a surrogate pair above the BMP). Outside strings JSON has only ASCII,
// so this changes nothing but the strings' spelling.
func asciiOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || (r >= 0x20 && r < 0x7f):
			b.WriteRune(r)
		case r > 0xffff:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
