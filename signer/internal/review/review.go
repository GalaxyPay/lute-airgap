// Package review turns a request into what the person holding the keys must
// read before signing. Nothing here trusts the file beyond the transaction
// bytes: names and decimals supplied by the wallet are shown as claims beside
// raw values.
package review

import (
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/types"

	"github.com/GalaxyPay/lute-airgap/signer/internal/format"
)

// Field is one labeled value of a transaction.
type Field struct {
	Label string
	Value string
	// Address values are rendered in full, on a line of their own.
	Address bool
	// Name is set when the address is an account on this device: its name
	// there, shown beside the label.
	Name string
}

// Status says what this device will do with a transaction.
type Status int

const (
	// Sign: a key on this device will sign it.
	Sign Status = iota
	// NoKey: it wants a signature from a key this device does not hold.
	NoKey
	// ContextOnly: it is included only so the group can be read.
	ContextOnly
)

// Group is a transaction's place in its atomic group.
type Group struct {
	Position, Size int
}

// Severity says how much a warning asks of the person signing.
type Severity int

const (
	// Caution is worth knowing, but common and usually intended (a smart
	// contract call, say): it is shown in amber, and signing goes ahead as
	// usual.
	Caution Severity = iota
	// Danger moves funds or control in a way that is easy to miss or
	// cannot be undone: it is shown in red, and signing takes a deliberate
	// extra act.
	Danger
)

// Warning is one thing the person signing must know about.
type Warning struct {
	Text     string
	Severity Severity
}

// Texts returns the warnings' texts.
func Texts(ws []Warning) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.Text
	}
	return out
}

// Txn is the review of one transaction.
type Txn struct {
	Index int
	Kind  string
	// Headline is one plain sentence saying what the transaction does.
	Headline string
	Fields   []Field
	// Warnings are things that move funds or control in ways easy to miss.
	Warnings []Warning
	Status   Status
	Signer   string
	Group    *Group
	// Raw is the transaction itself as indented JSON, for those who want
	// to check every field (see raw.go).
	Raw string
}

// Network identifies the chain a transaction is for.
type Network struct {
	Name  string
	Known bool
	// Unit is the ticker of the native coin.
	Unit string
}

// File is the review of a whole request.
type File struct {
	ID       string
	Network  Network
	Txns     []Txn
	Warnings []Warning
	// FeeToSign is the total fee of the transactions this device will sign,
	// in base units.
	FeeToSign uint64
	SignCount int
}

type knownNetwork struct{ name, unit, id string }

var networks = map[string]knownNetwork{
	"wGHE2Pwdvd7S12BL5FaOP20EGYesN73ktiC1qzkkit8=": {"Algorand MainNet", "ALGO", "mainnet-v1.0"},
	"SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI=": {"Algorand TestNet", "ALGO", "testnet-v1.0"},
	"mFgazF+2uRS1tMiL9dsj01hJGySEmPN28B/TjjvpVW0=": {"Algorand BetaNet", "ALGO", "betanet-v1.0"},
	"r20fSQI8gWe/kFZziNonSPCXLwcQmH/nxROvnnueWOk=": {"Voi", "VOI", "voimain-v1.0"},
}

// localNetworks are development networks, matched by genesis id alone: every
// LocalNet makes a new genesis hash when it is created or reset, so there is
// no hash to record. "sandnet-v1" is the older name of the same genesis.
var localNetworks = map[string]bool{"dockernet-v1": true, "sandnet-v1": true}

var b64 = base64.StdEncoding

// NetworkOf names the network of a transaction from its genesis hash.
func NetworkOf(tx types.Transaction) Network {
	hash := ""
	if tx.GenesisHash != (types.Digest{}) {
		hash = b64.EncodeToString(tx.GenesisHash[:])
	}
	// The hash alone identifies a network; a mismatched id is someone's typo
	// at best, so it is not allowed to borrow the known name.
	n, knownHash := networks[hash]
	if knownHash && (tx.GenesisID == "" || tx.GenesisID == n.id) {
		return Network{Name: n.name, Known: true, Unit: n.unit}
	}
	// A public network's hash with a LocalNet id is not a LocalNet: such a
	// transaction is invalid everywhere, so it stays unrecognized.
	if !knownHash && hash != "" && localNetworks[tx.GenesisID] {
		return Network{Name: "LocalNet (development)", Known: true, Unit: "ALGO"}
	}
	id := tx.GenesisID
	if id == "" {
		id = "?"
	}
	if hash == "" {
		hash = "no genesis hash"
	}
	return Network{
		Name: fmt.Sprintf("Unrecognized network %q (%s)", Printable(id, 40), hash),
		// Every network but Voi spends ALGO: a new LocalNet or test
		// network, most likely.
		Unit: "ALGO",
	}
}

// FormatAmount renders an integer amount with a decimal point, exactly.
func FormatAmount(amount uint64, decimals int) string {
	digits := strconv.FormatUint(amount, 10)
	for len(digits) <= decimals {
		digits = "0" + digits
	}
	whole := digits[:len(digits)-decimals]
	frac := strings.TrimRight(digits[len(digits)-decimals:], "0")
	var grouped strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(c)
	}
	if frac != "" {
		return grouped.String() + "." + frac
	}
	return grouped.String()
}

// Printable replaces control characters with "?", so file contents cannot
// drive the terminal, and cuts the text to max runes. Invisible format
// characters go too (Unicode category Cf, and the line and paragraph
// separators): bidirectional overrides would let the phone, which lays out
// right-to-left text, show a name in a different order from its bytes, and
// zero-width characters would let two different names look the same.
func Printable(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			b.WriteString("...")
			break
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == utf8.RuneError ||
			unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			r = '?'
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func schema(s types.StateSchema) string {
	return fmt.Sprintf("%d integers, %d byte slices", s.NumUint, s.NumByteSlice)
}

// creationBalance is the minimum balance that creating the application adds
// to the creator's account, in microunits, from the consensus parameters
// (AppFlatParamsMinBalance, SchemaMinBalancePerEntry, SchemaUintMinBalance,
// SchemaBytesMinBalance). ok is false for values beyond the network's
// limits, which it would reject anyway.
func creationBalance(tx types.Transaction) (locked uint64, ok bool) {
	g := tx.GlobalStateSchema
	if g.NumUint > 64 || g.NumByteSlice > 64 || tx.ExtraProgramPages > 3 {
		return 0, false
	}
	const flat, perEntry, perUint, perBytes = 100_000, 25_000, 3_500, 25_000
	return flat*(1+uint64(tx.ExtraProgramPages)) +
		(perEntry+perUint)*g.NumUint + (perEntry+perBytes)*g.NumByteSlice, true
}

// ShortAddr abbreviates an address for running text. Addresses that must be
// compared are always also shown in full.
func ShortAddr(addr string) string {
	if len(addr) < 14 {
		return addr
	}
	return addr[:6] + "..." + addr[len(addr)-6:]
}

func describeBytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	text := true
	for _, c := range b {
		if (c < 0x20 && c != '\n' && c != '\r' && c != '\t') || c > 0x7e {
			text = false
			break
		}
	}
	if text {
		clean := strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(string(b))
		return `"` + Printable(clean, 200) + `"`
	}
	enc := b64.EncodeToString(b)
	if len(enc) > 88 {
		enc = enc[:88] + "..."
	}
	return fmt.Sprintf("%d bytes, base64 %s", len(b), enc)
}

func programHash(p []byte) string {
	sum := sha512.Sum512_256(p)
	return hex.EncodeToString(sum[:])
}

var onComplete = map[types.OnCompletion]string{
	types.NoOpOC:              "Call",
	types.OptInOC:             "Opt in",
	types.CloseOutOC:          "Close out",
	types.ClearStateOC:        "Clear state",
	types.UpdateApplicationOC: "Update application",
	types.DeleteApplicationOC: "Delete application",
}

// Context is what the device knows when reviewing.
type Context struct {
	// Own maps the addresses of accounts on this device to their names.
	Own    map[string]string
	Assets map[string]format.AssetHint
}

const highFee = 1_000_000

type describer struct {
	ctx    Context
	net    Network
	fields []Field
	warns  []Warning
}

func (d *describer) who(addr string) string {
	if name, ok := d.ctx.Own[addr]; ok {
		return fmt.Sprintf("%s (%q, on this device)", ShortAddr(addr), Printable(name, 40))
	}
	return ShortAddr(addr)
}

func (d *describer) field(label, value string) {
	d.fields = append(d.fields, Field{Label: label, Value: value})
}

func (d *describer) addr(label string, a types.Address) {
	s := a.String()
	f := Field{Label: label, Value: s, Address: true}
	if name, ok := d.ctx.Own[s]; ok {
		f.Name = Printable(name, 40)
	}
	d.fields = append(d.fields, f)
}

// danger warns of something that moves funds or control in a way that is
// easy to miss or cannot be undone.
func (d *describer) danger(format string, a ...any) {
	d.warns = append(d.warns, Warning{Text: fmt.Sprintf(format, a...), Severity: Danger})
}

// caution notes something worth knowing that is usually intended.
func (d *describer) caution(format string, a ...any) {
	d.warns = append(d.warns, Warning{Text: fmt.Sprintf(format, a...), Severity: Caution})
}

func (d *describer) coin(amount uint64) string {
	return FormatAmount(amount, 6) + " " + d.net.Unit
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func describe(item format.Item, index int, ctx Context) Txn {
	tx := item.Txn
	d := &describer{ctx: ctx, net: NetworkOf(tx)}
	sender := tx.Sender.String()
	zeroAddr := types.Address{}
	kind := string(tx.Type)
	headline := fmt.Sprintf("Transaction of type %q", Printable(kind, 16))

	d.addr("From", tx.Sender)

	switch tx.Type {
	case types.PaymentTx:
		amount := uint64(tx.Amount)
		kind = "Payment"
		headline = fmt.Sprintf("Send %s to %s", d.coin(amount), d.who(tx.Receiver.String()))
		d.field("Amount", d.coin(amount))
		d.addr("To", tx.Receiver)
		if tx.CloseRemainderTo != zeroAddr {
			d.addr("Close account to", tx.CloseRemainderTo)
			d.danger("CLOSES THE ACCOUNT: after this payment, the ENTIRE remaining %s balance of %s is sent to %s.",
				d.net.Unit, ShortAddr(sender), d.who(tx.CloseRemainderTo.String()))
		}

	case types.AssetTransferTx:
		id := strconv.FormatUint(uint64(tx.XferAsset), 10)
		to := tx.AssetReceiver.String()
		raw := fmt.Sprintf("%s base units of asset %s", FormatAmount(tx.AssetAmount, 0), id)
		kind = "Asset transfer"
		optIn := tx.AssetAmount == 0 && to == sender && tx.AssetSender == zeroAddr && tx.AssetCloseTo == zeroAddr
		if optIn {
			headline = "Opt in to asset " + id
		} else {
			headline = fmt.Sprintf("Send %s to %s", raw, d.who(to))
		}
		d.field("Asset ID", id)
		d.field("Amount", FormatAmount(tx.AssetAmount, 0)+" base units")
		if hint, ok := ctx.Assets[id]; ok {
			label := hint.Unit
			if label == "" {
				label = hint.Name
			}
			if label == "" {
				label = "units"
			}
			name := ""
			if hint.Name != "" {
				name = " (" + Printable(hint.Name, 64) + ")"
			}
			d.field("Wallet says", fmt.Sprintf("%s %s%s. Unverified: check the asset ID.",
				FormatAmount(tx.AssetAmount, hint.Decimals), Printable(label, 32), name))
		}
		d.addr("To", tx.AssetReceiver)
		if tx.AssetSender != zeroAddr {
			d.addr("Clawback from", tx.AssetSender)
			d.danger("CLAWBACK: takes the asset out of %s, not out of the sender's account.", d.who(tx.AssetSender.String()))
		}
		if tx.AssetCloseTo != zeroAddr {
			d.addr("Close asset to", tx.AssetCloseTo)
			d.danger("CLOSES THE ASSET HOLDING: ALL remaining units of asset %s are sent to %s and the account opts out.",
				id, d.who(tx.AssetCloseTo.String()))
		}

	case types.AssetConfigTx:
		p := tx.AssetParams
		type role struct {
			label string
			addr  types.Address
		}
		var roles []role
		for _, r := range []role{{"Manager", p.Manager}, {"Reserve", p.Reserve}, {"Freeze", p.Freeze}, {"Clawback", p.Clawback}} {
			if r.addr != zeroAddr {
				roles = append(roles, r)
			}
		}
		id := strconv.FormatUint(uint64(tx.ConfigAsset), 10)
		switch {
		case tx.ConfigAsset == 0:
			kind = "Asset creation"
			headline = fmt.Sprintf("Create asset %q", Printable(p.AssetName, 64))
			d.field("Name", Printable(p.AssetName, 64))
			d.field("Unit", Printable(p.UnitName, 16))
			d.field("Total", fmt.Sprintf("%s base units, %d decimals", FormatAmount(p.Total, 0), p.Decimals))
			if p.URL != "" {
				d.field("URL", Printable(p.URL, 200))
			}
			if p.DefaultFrozen {
				d.field("Default frozen", "yes")
			}
		case len(roles) == 0:
			kind = "Asset destruction"
			headline = "Destroy asset " + id
			d.field("Asset ID", id)
			d.danger("DESTROYS asset %s, or permanently removes every management address from it. This cannot be undone.", id)
		default:
			kind = "Asset reconfiguration"
			headline = "Change who controls asset " + id
			d.field("Asset ID", id)
			d.danger("Changes the management addresses of asset %s. Any role not listed below is removed for good.", id)
		}
		for _, r := range roles {
			d.addr(r.label+" address", r.addr)
		}

	case types.AssetFreezeTx:
		id := strconv.FormatUint(uint64(tx.FreezeAsset), 10)
		verb := "Unfreeze"
		if tx.AssetFrozen {
			verb = "Freeze"
		}
		kind = "Asset freeze"
		headline = fmt.Sprintf("%s asset %s for %s", verb, id, d.who(tx.FreezeAccount.String()))
		d.field("Asset ID", id)
		d.addr("Account", tx.FreezeAccount)

	case types.KeyRegistrationTx:
		kind = "Key registration"
		switch {
		case tx.Nonparticipation:
			headline = "Mark the account as permanently non-participating"
			d.danger("PERMANENT: the account can never take part in consensus again.")
		case tx.VotePK != (types.VotePK{}):
			headline = "Register participation keys (go online)"
			d.field("Vote key", b64.EncodeToString(tx.VotePK[:]))
			d.field("Selection key", b64.EncodeToString(tx.SelectionPK[:]))
			if tx.StateProofPK != (types.MerkleVerifier{}) {
				d.field("State proof key", b64.EncodeToString(tx.StateProofPK[:]))
			}
			d.field("Valid rounds", fmt.Sprintf("%d to %d", tx.VoteFirst, tx.VoteLast))
			d.field("Key dilution", strconv.FormatUint(tx.VoteKeyDilution, 10))
		default:
			headline = "Take the account offline"
		}

	case types.ApplicationCallTx:
		id := strconv.FormatUint(uint64(tx.ApplicationID), 10)
		action, ok := onComplete[tx.OnCompletion]
		if !ok {
			action = fmt.Sprintf("On-complete %d", tx.OnCompletion)
		}
		if tx.ApplicationID == 0 {
			kind = "Application creation"
			headline = "Create a new application"
		} else {
			kind = "Application call"
			headline = fmt.Sprintf("%s: application %s", action, id)
			d.field("Application ID", id)
		}
		d.field("Action", action)
		if len(tx.ApprovalProgram) > 0 {
			d.field("Approval program", fmt.Sprintf("%d bytes, sha512/256 %s", len(tx.ApprovalProgram), programHash(tx.ApprovalProgram)))
		}
		if len(tx.ClearStateProgram) > 0 {
			d.field("Clear program", fmt.Sprintf("%d bytes, sha512/256 %s", len(tx.ClearStateProgram), programHash(tx.ClearStateProgram)))
		}
		for i, arg := range tx.ApplicationArgs {
			v := describeBytes(arg)
			if v == "" {
				v = "(empty)"
			}
			d.field(fmt.Sprintf("Argument %d", i), v)
		}
		for i, a := range tx.Accounts {
			d.addr(fmt.Sprintf("Account ref %d", i+1), a)
		}
		if len(tx.ForeignApps) > 0 {
			d.field("App refs", joinNumbers(tx.ForeignApps))
		}
		if len(tx.ForeignAssets) > 0 {
			d.field("Asset refs", joinNumbers(tx.ForeignAssets))
		}
		if len(tx.BoxReferences) > 0 {
			d.field("Box refs", strconv.Itoa(len(tx.BoxReferences)))
		}
		if len(tx.Access) > 0 {
			d.field("Access list", fmt.Sprintf("%d entries", len(tx.Access)))
		}
		// The network reads these only when an application is created, but
		// they are signed either way, so they are shown whenever set.
		if s := tx.GlobalStateSchema; s.NumUint != 0 || s.NumByteSlice != 0 {
			d.field("Global state", schema(s))
		}
		if s := tx.LocalStateSchema; s.NumUint != 0 || s.NumByteSlice != 0 {
			d.field("Local state", schema(s)+" for each account that opts in")
		}
		if tx.ExtraProgramPages != 0 {
			d.field("Extra program pages", strconv.FormatUint(uint64(tx.ExtraProgramPages), 10))
		}
		if tx.RejectVersion != 0 {
			d.field("Reject if version", fmt.Sprintf("%d or later", tx.RejectVersion))
		}
		if tx.ApplicationID == 0 {
			if locked, ok := creationBalance(tx); ok {
				d.field("Balance it locks", d.coin(locked)+" in your account while the application exists")
			}
		}
		if tx.OnCompletion == types.UpdateApplicationOC {
			d.danger("REPLACES THE CODE of application %s.", id)
		}
		if tx.OnCompletion == types.DeleteApplicationOC {
			d.danger("DELETES application %s.", id)
		}
		if tx.ApplicationID != 0 {
			d.caution("A smart contract call can move funds in ways this screen cannot show. Sign only if you trust the application.")
		}

	default:
		d.danger("This device does not know how to explain %q transactions. Do not sign unless you know exactly what it is.", Printable(kind, 16))
	}

	fee := uint64(tx.Fee)
	d.field("Fee", d.coin(fee))
	if fee >= highFee {
		d.danger("UNUSUALLY HIGH FEE: %s.", d.coin(fee))
	}
	if tx.RekeyTo != zeroAddr {
		d.addr("Rekey to", tx.RekeyTo)
		// A rekey to the account's own address does something only when
		// the account is rekeyed now, and is then signed by another key:
		// that key gives the account up to the account's original key,
		// which may be held anywhere (by the online computer, for an
		// account made there and rekeyed to this device). It is harmless
		// only when this device signs with the account's own key, or holds
		// that key.
		_, ownKeyHere := d.ctx.Own[sender]
		switch {
		case tx.RekeyTo != tx.Sender:
			d.danger("REKEY: hands ALL control of %s to %s. Its current key will no longer be able to sign for it.",
				ShortAddr(sender), d.who(tx.RekeyTo.String()))
		case item.Signer == "" || item.Signer == sender || ownKeyHere:
			d.caution("REKEY: returns signing authority over %s to its own key.", ShortAddr(sender))
		default:
			d.danger("REKEY: hands ALL control of %s back to its original key, which is not on this device. Whoever holds that key will control the account, and %s will no longer be able to sign for it.",
				ShortAddr(sender), d.who(item.Signer))
		}
	}
	if len(tx.Note) > 0 {
		d.field("Note", describeBytes(tx.Note))
	}
	if tx.Lease != [32]byte{} {
		d.field("Lease", b64.EncodeToString(tx.Lease[:]))
	}
	d.field("Valid rounds", fmt.Sprintf("%d to %d", tx.FirstValid, tx.LastValid))
	d.field("Transaction ID", crypto.GetTxID(tx))

	status := ContextOnly
	if item.Signer != "" {
		if _, ok := ctx.Own[item.Signer]; ok {
			status = Sign
		} else {
			status = NoKey
		}
		if item.Signer != sender {
			d.fields = append(d.fields, Field{Label: "Signing key", Value: item.Signer, Address: true})
		}
	}
	return Txn{
		Index: index, Kind: Printable(kind, 16), Headline: headline, Fields: d.fields,
		Warnings: d.warns, Status: status, Signer: item.Signer, Raw: Raw(tx),
	}
}

func joinNumbers[T ~uint64](ids []T) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatUint(uint64(id), 10)
	}
	return strings.Join(parts, ", ")
}

// checkGroups verifies that every atomic group in the file is whole. A group
// is all or nothing on chain, so a missing member is a transaction the user
// would be agreeing to without seeing.
func checkGroups(items []format.Item, txns []Txn, warnings *[]Warning) {
	groups := map[types.Digest][]int{}
	var order []types.Digest
	for i, item := range items {
		g := item.Txn.Group
		if g == (types.Digest{}) {
			continue
		}
		if _, seen := groups[g]; !seen {
			order = append(order, g)
		}
		groups[g] = append(groups[g], i)
	}
	for _, g := range order {
		idxs := groups[g]
		bare := make([]types.Transaction, len(idxs))
		for pos, i := range idxs {
			txns[i].Group = &Group{Position: pos + 1, Size: len(idxs)}
			bare[pos] = items[i].Txn
			bare[pos].Group = types.Digest{}
		}
		gid, err := crypto.ComputeGroupID(bare)
		if err == nil && gid == g {
			continue
		}
		nums := make([]string, len(idxs))
		for k, i := range idxs {
			nums[k] = strconv.Itoa(i + 1)
		}
		*warnings = append(*warnings, Warning{Severity: Danger, Text: fmt.Sprintf(
			"INCOMPLETE GROUP: %s %s %s to an atomic group whose other members are missing from this file or out of order. They would execute together with transactions you cannot see here.",
			plural(len(idxs), "transaction", "transactions"), strings.Join(nums, ", "), plural(len(idxs), "belongs", "belong"))})
		for _, i := range idxs {
			txns[i].Warnings = append([]Warning{{Text: "Part of an incomplete group: see the summary.", Severity: Danger}}, txns[i].Warnings...)
		}
	}
}

// Review explains a whole request.
func Review(req *format.Request, ctx Context) File {
	if req.Assets != nil {
		ctx.Assets = req.Assets
	}
	first := req.Items[0].Txn
	out := File{ID: req.ID, Network: NetworkOf(first)}
	for _, item := range req.Items {
		if item.Txn.GenesisHash != first.GenesisHash || item.Txn.GenesisID != first.GenesisID {
			out.Warnings = append(out.Warnings, Warning{Severity: Danger, Text: "MIXED NETWORKS: the transactions in this file are not all for the same network."})
			break
		}
	}
	if !out.Network.Known {
		// The genesis hash ties a transaction to its own network, so one for
		// an unknown network cannot spend on a known one.
		out.Warnings = append(out.Warnings, Warning{Severity: Caution, Text: out.Network.Name + ". Amounts are shown in ALGO, its base coin."})
	}
	for i, item := range req.Items {
		out.Txns = append(out.Txns, describe(item, i, ctx))
	}
	checkGroups(req.Items, out.Txns, &out.Warnings)

	missing := map[string]bool{}
	noKey := 0
	for i, t := range out.Txns {
		switch t.Status {
		case Sign:
			out.SignCount++
			// Saturating: two huge fees must not add up to a small one.
			fee := uint64(req.Items[i].Txn.Fee)
			if out.FeeToSign+fee < out.FeeToSign {
				out.FeeToSign = math.MaxUint64
			} else {
				out.FeeToSign += fee
			}
		case NoKey:
			noKey++
			missing[ShortAddr(t.Signer)] = true
		}
	}
	if noKey > 0 {
		addrs := make([]string, 0, len(missing))
		for a := range missing {
			addrs = append(addrs, a)
		}
		sort.Strings(addrs)
		out.Warnings = append(out.Warnings, Warning{Severity: Caution, Text: fmt.Sprintf(
			"No key on this device for %s: %d %s will be left unsigned.",
			strings.Join(addrs, ", "), noKey, plural(noKey, "transaction", "transactions"))})
	}
	// Each fee is checked on its own transaction; many fees just under the
	// limit (256 of 0.99 ALGO) are checked here, together.
	if out.SignCount > 1 && out.FeeToSign >= highFee {
		out.Warnings = append(out.Warnings, Warning{Severity: Danger, Text: fmt.Sprintf(
			"UNUSUALLY HIGH TOTAL FEE: %s for the %d transactions this device signs.",
			FormatAmount(out.FeeToSign, 6)+" "+out.Network.Unit, out.SignCount)})
	}
	return out
}
