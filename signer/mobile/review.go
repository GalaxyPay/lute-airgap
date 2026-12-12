package mobile

import (
	"github.com/GalaxyPay/lute-airgap/signer/internal/core"
	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

// ReviewJSON is what the review screen shows, with every text already made
// safe to display. The UI lays it out; it decides nothing.
type ReviewJSON struct {
	// ID is passed to Sign or Discard.
	ID string `json:"id"`
	// Kind is "txns" for transactions, or "data" for a sign-in, whose
	// review is in Data; Network, Fee and Txns are then empty, and ToSign
	// and Total count the one signature.
	Kind string    `json:"kind"`
	Data *DataJSON `json:"data,omitempty"`
	// Request is the request's own id, from Lute.
	Request string      `json:"request"`
	Network NetworkJSON `json:"network"`
	// ToSign and Total count the transactions this device signs, and all.
	ToSign int `json:"toSign"`
	Total  int `json:"total"`
	// Fee is the total fee of the transactions to sign, with its unit.
	Fee string `json:"fee"`
	// Warnings are about the request as a whole.
	Warnings []WarningJSON `json:"warnings"`
	// Flagged counts every warning, here and on the transactions.
	Flagged int `json:"flagged"`
	// Dangers counts the warnings with danger set.
	Dangers int `json:"dangers"`
	// NeedsCare means signing must take an acknowledgement of each danger
	// warning as well as the slide. Cautions are shown, and need none.
	NeedsCare bool `json:"needsCare"`
	// CanSign is false when no key here is asked to sign anything.
	CanSign bool      `json:"canSign"`
	Txns    []TxnJSON `json:"txns"`
}

// NetworkJSON names the network. An unknown one is shown as a warning.
type NetworkJSON struct {
	Name  string `json:"name"`
	Known bool   `json:"known"`
	Unit  string `json:"unit"`
}

// TxnJSON is one transaction.
type TxnJSON struct {
	Kind     string `json:"kind"`
	Headline string `json:"headline"`
	// Status is "sign", "noKey" or "context".
	Status   string        `json:"status"`
	Signer   string        `json:"signer"`
	Group    *GroupJSON    `json:"group"`
	Warnings []WarningJSON `json:"warnings"`
	Fields   []FieldJSON   `json:"fields"`
	// Raw is the transaction as indented JSON, for the raw view. It is
	// printable ASCII and newlines only (review.Raw), so it is shown as is.
	Raw string `json:"raw"`
}

// WarningJSON is one warning. Danger ones are red and must be
// acknowledged before signing; the others are cautions, in amber.
type WarningJSON struct {
	Text   string `json:"text"`
	Danger bool   `json:"danger"`
}

// GroupJSON is a transaction's place in its atomic group.
type GroupJSON struct {
	Position int `json:"position"`
	Size     int `json:"size"`
}

// FieldJSON is one labeled value. Address values are shown in full, never
// shortened.
type FieldJSON struct {
	Label   string `json:"label"`
	Value   string `json:"value"`
	Address bool   `json:"address"`
	// Name is the account's name when the address is an account here.
	Name string `json:"name,omitempty"`
}

// DataJSON is a sign-in (an ARC-60 data request). Its warnings, the
// standing cautions among them, are the review's own.
type DataJSON struct {
	Headline string `json:"headline"`
	// Status is "sign" or "noKey".
	Status string      `json:"status"`
	Signer string      `json:"signer"`
	Fields []FieldJSON `json:"fields"`
	// Raw is the message as indented JSON, printable ASCII and newlines.
	Raw string `json:"raw"`
}

var statusNames = map[review.Status]string{review.Sign: "sign", review.NoKey: "noKey", review.ContextOnly: "context"}

func clean(list []review.Warning) []WarningJSON {
	out := make([]WarningJSON, len(list))
	for i, w := range list {
		out[i] = WarningJSON{Text: review.Printable(w.Text, 4096), Danger: w.Severity == review.Danger}
	}
	return out
}

func reviewJSON(id string, rv review.File) ReviewJSON {
	out := ReviewJSON{
		ID:      id,
		Kind:    "txns",
		Request: review.Printable(rv.ID, 64),
		Network: NetworkJSON{
			Name:  review.Printable(rv.Network.Name, 120),
			Known: rv.Network.Known,
			Unit:  review.Printable(rv.Network.Unit, 16),
		},
		ToSign:    rv.SignCount,
		Total:     len(rv.Txns),
		Fee:       review.FormatAmount(rv.FeeToSign, 6) + " " + review.Printable(rv.Network.Unit, 16),
		Warnings:  clean(rv.Warnings),
		Flagged:   core.Flagged(rv),
		Dangers:   core.Dangers(rv),
		NeedsCare: core.NeedsCare(rv),
		CanSign:   rv.SignCount > 0,
		Txns:      []TxnJSON{},
	}
	for _, t := range rv.Txns {
		tj := TxnJSON{
			Kind:     review.Printable(t.Kind, 60),
			Headline: review.Printable(t.Headline, 4096),
			Status:   statusNames[t.Status],
			Signer:   t.Signer,
			Warnings: clean(t.Warnings),
			Fields:   []FieldJSON{},
			Raw:      t.Raw,
		}
		if t.Group != nil {
			tj.Group = &GroupJSON{Position: t.Group.Position, Size: t.Group.Size}
		}
		tj.Fields = fieldsJSON(t.Fields)
		out.Txns = append(out.Txns, tj)
	}
	return out
}

func fieldsJSON(fields []review.Field) []FieldJSON {
	out := []FieldJSON{}
	for _, f := range fields {
		out = append(out, FieldJSON{
			Label:   review.Printable(f.Label, 60),
			Value:   review.Printable(f.Value, 4096),
			Address: f.Address,
			Name:    review.Printable(f.Name, 40),
		})
	}
	return out
}

// dataDangers counts a sign-in review's danger warnings.
func dataDangers(rv review.Data) int {
	n := 0
	for _, w := range rv.Warnings {
		if w.Severity == review.Danger {
			n++
		}
	}
	return n
}

func dataReviewJSON(id string, rv review.Data) ReviewJSON {
	dangers := dataDangers(rv)
	canSign := rv.Status == review.Sign
	toSign := 0
	if canSign {
		toSign = 1
	}
	return ReviewJSON{
		ID:        id,
		Kind:      "data",
		Request:   review.Printable(rv.ID, 64),
		ToSign:    toSign,
		Total:     1,
		Warnings:  clean(rv.Warnings),
		Flagged:   len(rv.Warnings),
		Dangers:   dangers,
		NeedsCare: dangers > 0,
		CanSign:   canSign,
		Txns:      []TxnJSON{},
		Data: &DataJSON{
			Headline: review.Printable(rv.Headline, 4096),
			Status:   statusNames[rv.Status],
			Signer:   rv.Signer,
			Fields:   fieldsJSON(rv.Fields),
			Raw:      rv.Raw,
		},
	}
}
