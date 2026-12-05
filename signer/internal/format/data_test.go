package format_test

import (
	"strings"
	"testing"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
)

func dataFile(fields string) []byte {
	return []byte(`{"format":"lute-airgap/data","v":1,"id":"data1234","signer":"` + a + `",` +
		`"data":"e30=","domain":"example.com","authenticatorData":"AAAA",` + fields + `}`)
}

func TestDataRequest(t *testing.T) {
	req, err := format.ParseData(dataFile(`"scope":1,"encoding":"base64","hdPath":"m/44'/283'/0'/0/0"`))
	if err != nil {
		t.Fatal(err)
	}
	if string(req.Data) != "{}" || req.Scope != 1 || req.HDPath == "" || req.Signature != nil {
		t.Fatalf("parsed %+v", req)
	}
	back, err := format.ParseData(format.BuildSignedData(req, []byte{1, 2, 3}))
	if err != nil || len(back.Signature) != 3 || back.HDPath != req.HDPath || back.Domain != req.Domain {
		t.Fatalf("round trip %+v, %v", back, err)
	}
	if format.Kind(dataFile(`"scope":1`)) != format.DataFormat || format.Kind([]byte("nope")) != "" {
		t.Fatal("Kind")
	}
	// A device that reads only transaction files refuses it cleanly.
	if _, err := format.ParseRequest(dataFile(`"scope":1,"encoding":"base64"`)); err == nil || !strings.Contains(err.Error(), "lute-airgap/data") {
		t.Fatalf("got %v", err)
	}
}

func TestDataRequestRefusals(t *testing.T) {
	for name, f := range map[string][]byte{
		"no scope":      dataFile(`"encoding":"base64"`),
		"no encoding":   dataFile(`"scope":1`),
		"bad signer":    []byte(strings.Replace(string(dataFile(`"scope":1,"encoding":"base64"`)), a, "ABC", 1)),
		"empty data":    []byte(strings.Replace(string(dataFile(`"scope":1,"encoding":"base64"`)), `"e30="`, `""`, 1)),
		"bad signature": dataFile(`"scope":1,"encoding":"base64","signature":"!!"`),
		"empty hd path": dataFile(`"scope":1,"encoding":"base64","hdPath":""`),
		"too much data": []byte(strings.Replace(string(dataFile(`"scope":1,"encoding":"base64"`)), `"e30="`, `"`+strings.Repeat("AAAA", format.MaxDataBytes/3+1)+`"`, 1)),
		"wrong format":  []byte(strings.Replace(string(dataFile(`"scope":1,"encoding":"base64"`)), "lute-airgap/data", "lute-airgap/txns", 1)),
	} {
		if _, err := format.ParseData(f); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
