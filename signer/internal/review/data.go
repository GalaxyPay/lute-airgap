package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/arc60"
)

// Data is the review of a data request: a sign-in message. It is not a
// transaction and is not dressed up as one; it has its own screen.
type Data struct {
	ID string
	// Headline is one plain sentence saying what signing does.
	Headline string
	Fields   []Field
	// Warnings include the standing cautions every sign-in carries.
	Warnings []Warning
	// Status is Sign or NoKey.
	Status Status
	Signer string
	// Raw is the message as the site wrote it, indented, for the raw view.
	// Like Raw, it is printable ASCII and newlines only.
	Raw string
}

// ChainOf names the network of a SIWA chain_id: a CAIP-2 id,
// "algorand:" and the first 32 characters of the genesis hash in base64url,
// or "algorand:localnet" as Lute writes it. known is false for any other.
func ChainOf(chainID string) (name string, known bool) {
	ns, ref, _ := strings.Cut(chainID, ":")
	if ns == "algorand" {
		if ref == "localnet" {
			return "LocalNet (development)", true
		}
		if len(ref) == 32 {
			for hash, n := range networks {
				url := strings.NewReplacer("+", "-", "/", "_").Replace(hash)
				// Standard base64 too: Lute matches either.
				if ref == url[:32] || ref == hash[:32] {
					return n.name, true
				}
			}
		}
	}
	return fmt.Sprintf("Unrecognized chain %q", Printable(chainID, 60)), false
}

// maxShown is above arc60's largest field (a URI or resource of 2048
// bytes): a field is shown whole, so nothing signed is hidden behind "...".
const maxShown = 2048

// ReviewData explains a checked sign-in message.
func ReviewData(m *arc60.Message, ctx Context) Data {
	req, s := m.Request, m.SIWA
	d := &describer{ctx: ctx}
	domain := Printable(*s.Domain, 255)
	out := Data{
		ID:       req.ID,
		Headline: fmt.Sprintf("Sign in to %s", domain),
		Signer:   req.Signer,
		Status:   NoKey,
		Raw:      rawMessage(req.Data),
	}
	if _, ok := ctx.Own[req.Signer]; ok {
		out.Status = Sign
	}

	d.field("Domain", domain)
	d.fields = append(d.fields, d.account("Account", *s.AccountAddress))
	if req.Signer != *s.AccountAddress {
		d.fields = append(d.fields, d.account("Signing key", req.Signer))
	}
	opt := func(label string, v *string) {
		if v != nil {
			d.field(label, Printable(*v, maxShown))
		}
	}
	opt("Statement", s.Statement)
	d.field("URI", Printable(*s.URI, maxShown))
	d.field("Version", Printable(*s.Version, 60))
	chain, known := ChainOf(*s.ChainID)
	if known {
		d.field("Network", fmt.Sprintf("%s (%s)", chain, Printable(*s.ChainID, 60)))
	} else {
		d.field("Network", chain)
		d.caution("%s: this device does not know which network the sign-in is for.", chain)
	}
	opt("Nonce", s.Nonce)
	opt("Issued at", s.IssuedAt)
	opt("Expires", s.ExpirationTime)
	opt("Not before", s.NotBefore)
	opt("Request ID", s.RequestID)
	if req.RequestID != "" && (s.RequestID == nil || *s.RequestID != req.RequestID) {
		d.field("Wallet request ID", Printable(req.RequestID, 128))
	}
	if s.Resources != nil {
		for i, r := range *s.Resources {
			d.field(fmt.Sprintf("Resource %d", i+1), Printable(r, maxShown))
		}
	}
	if extra := req.AuthenticatorData[32:]; len(extra) > 0 {
		d.field("Authenticator data", fmt.Sprintf("%d bytes after the domain's hash, base64 %s", len(extra), b64.EncodeToString(extra)))
	}
	if req.HDPath != "" {
		d.field("Derivation path", Printable(req.HDPath, 64))
	}
	d.field("Signature", m.Scheme)

	// The standing cautions: what the device cannot know.
	d.caution("This device cannot see which site asked. Sign only if %s is the site you are signing in to.", domain)
	if s.IssuedAt != nil || s.ExpirationTime != nil || s.NotBefore != nil {
		d.caution("This device has no clock it can trust, so it does not check the times shown. Check them yourself.")
	}
	out.Fields, out.Warnings = d.fields, d.warns
	return out
}

// account is an address field, named when it is an account on this device.
func (d *describer) account(label, addr string) Field {
	f := Field{Label: label, Value: addr, Address: true}
	if name, ok := d.ctx.Own[addr]; ok {
		f.Name = Printable(name, 40)
	}
	return f
}

// rawMessage indents the message without changing a byte of its strings,
// then escapes what is outside printable ASCII, as Raw does.
func rawMessage(data []byte) string {
	var b bytes.Buffer
	if err := json.Indent(&b, data, "", "  "); err != nil {
		return "(the message could not be shown: " + err.Error() + ")"
	}
	return asciiOnly(b.String())
}
