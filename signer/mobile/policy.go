package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/GalaxyPay/lute-airgap/signer/internal/review"
)

// FactsJSON is what the app found out about the phone, gathered fresh for
// every call that takes facts. Go, not the UI, decides what they mean.
type FactsJSON struct {
	// SocketOpened is true if the app managed to open an Internet socket,
	// which its missing INTERNET permission should make impossible.
	SocketOpened bool `json:"socketOpened"`
	// NetworkConnected is true when the phone is connected to any network
	// (Wi-Fi, mobile data, Ethernet), whether or not this app can use it.
	NetworkConnected bool `json:"networkConnected"`
	AirplaneMode     bool `json:"airplaneMode"`
	WifiOn           bool `json:"wifiOn"`
	BluetoothOn      bool `json:"bluetoothOn"`
	NFCOn            bool `json:"nfcOn"`
	// AccessibilityServices are all the enabled accessibility services.
	// Any of them could read the screen and tap Sign; the app says which
	// came with the phone, and evaluate decides what each means.
	AccessibilityServices []ServiceJSON `json:"accessibilityServices"`
	// DebuggingEnabled is USB or wireless debugging. It keeps keys locked,
	// except in the dev build.
	DebuggingEnabled bool `json:"debuggingEnabled"`
	// DeviceOwner is true when this app is the device owner (tier 2).
	DeviceOwner bool `json:"deviceOwner"`
	// LockTask is true while the app is pinned in lock-task mode.
	LockTask bool `json:"lockTask"`
	// Restrictions are the user restrictions in force, by Android's name.
	Restrictions []string `json:"restrictions"`
}

// ServiceJSON is one enabled accessibility service.
type ServiceJSON struct {
	Name string `json:"name"`
	// System is true for a service in the phone's system image, such as
	// TalkBack, which the owner cannot remove.
	System bool `json:"system"`
}

// FindingJSON is one line of the device status screen.
type FindingJSON struct {
	// Level is "block" (keys stay locked), "warn" or "ok".
	Level string `json:"level"`
	Text  string `json:"text"`
}

// PolicyJSON is the policy's verdict on a set of facts.
type PolicyJSON struct {
	// OK is false when the keys must stay locked.
	OK bool `json:"ok"`
	// LockedDown is true when the phone runs as a locked-down device
	// owner (tier 2).
	LockedDown bool          `json:"lockedDown"`
	Findings   []FindingJSON `json:"findings"`
}

// requiredRestrictions are the user restrictions a locked-down phone keeps,
// by the values of Android's UserManager.DISALLOW_* constants. The app sets
// them at every start. Three are lifted only while an update is installed:
// no_physical_media and no_usb_file_transfer while the file is read from
// the stick (Android mounts no USB disk while either is set), and
// no_install_apps, which also binds the device owner, while it installs.
// no_bluetooth switches Bluetooth off and keeps it off. Airplane mode is
// left alone: no_airplane_mode does not hold it on, it forbids it, and
// switches it off. Airplane mode is checked on every use of the keys
// instead. Factory reset is never restricted: the owner of the phone must
// always be able to wipe it.
func requiredRestrictions() []string {
	r := []string{
		"no_config_wifi",
		"no_config_bluetooth",
		"no_bluetooth",
		"no_config_mobile_networks",
		"no_install_apps",
		"no_install_unknown_sources",
		"no_add_user",
		"no_usb_file_transfer",
		"no_physical_media",
	}
	// The dev build keeps adb, to install and inspect it.
	if !dev {
		r = append(r, "no_debugging_features")
	}
	return r
}

// PolicyRestrictions returns requiredRestrictions as a JSON array, for the
// app to apply.
func PolicyRestrictions() string {
	s, _ := marshal(requiredRestrictions())
	return s
}

func evaluate(f FactsJSON) PolicyJSON {
	var out PolicyJSON
	add := func(level, text string) { out.Findings = append(out.Findings, FindingJSON{level, text}) }

	if f.SocketOpened {
		add("block", "The app could open a network connection, which should be impossible. This phone or this app has been changed.")
	} else {
		add("ok", "Lute Airgap itself cannot use a network.")
	}
	// Other apps and the phone itself can, so a connected phone is not
	// offline, whatever this app can do.
	if f.NetworkConnected {
		add("block", "This phone is connected to a network. Disconnect it: turn on airplane mode, and leave Wi-Fi off.")
	}
	if f.AirplaneMode {
		add("ok", "Airplane mode is on.")
	} else {
		add("block", "Airplane mode is off. Turn it on to use your keys.")
	}
	// A service the owner installed blocks. One that came with the phone
	// only warns: it is as trusted as the rest of the system image, and a
	// locked-down phone allows no other kind.
	var added, builtIn []string
	for _, s := range f.AccessibilityServices {
		name := review.Printable(s.Name, 80)
		if s.System {
			builtIn = append(builtIn, name)
		} else {
			added = append(added, name)
		}
	}
	if len(added) > 0 {
		add("block", fmt.Sprintf("Accessibility services can read the screen and tap for you, so keys stay locked while one you installed is on. Turn off: %s.", strings.Join(added, ", ")))
	}
	if len(builtIn) > 0 {
		add("warn", fmt.Sprintf("An accessibility service that came with this phone is on, and can read the screen and tap for you. Turn it off unless you need it: %s.", strings.Join(builtIn, ", ")))
	}
	if f.WifiOn {
		add("warn", "Wi-Fi is on. Turn it off.")
	}
	// no_bluetooth keeps the radio off, though the setting may still read
	// on.
	if f.BluetoothOn && !restricted(f, "no_bluetooth") {
		add("warn", "Bluetooth is on. Turn it off.")
	}
	if f.NFCOn {
		add("warn", "NFC is on. Turn it off.")
	}
	// A computer the phone has allowed to debug it can do all an
	// accessibility service can, and more: read the screen, record the
	// touches that type the passphrase, tap, and carry what it gets out over
	// the cable, without any network. The dev build is debugged on purpose.
	if f.DebuggingEnabled {
		if dev {
			add("warn", "USB debugging is on. Fine for the dev build; never with real keys.")
		} else {
			add("block", "USB or wireless debugging is on: a connected computer could read the screen and tap for you, so keys stay locked. Turn it off in Settings > System > Developer options.")
		}
	}

	if f.DeviceOwner {
		have := map[string]bool{}
		for _, r := range f.Restrictions {
			have[r] = true
		}
		var missing []string
		for _, r := range requiredRestrictions() {
			if !have[r] {
				missing = append(missing, r)
			}
		}
		switch {
		case len(missing) > 0:
			add("warn", "Not fully locked down; missing: "+strings.Join(missing, ", ")+". Restart the app.")
		case !f.LockTask:
			add("warn", "Not pinned: other apps can be opened. Restart the app.")
		default:
			out.LockedDown = true
			add("ok", "Locked down: this phone runs only Lute Airgap, and its radios and storage settings cannot be changed.")
		}
	} else {
		add("warn", "Not locked down. Other apps on this phone run alongside Lute Airgap. See the phone guide for setting it up as a dedicated device.")
	}

	out.OK = true
	for _, x := range out.Findings {
		if x.Level == "block" {
			out.OK = false
		}
	}
	return out
}

func restricted(f FactsJSON, r string) bool {
	for _, x := range f.Restrictions {
		if x == r {
			return true
		}
	}
	return false
}

// Policy returns the verdict on facts (a FactsJSON) as a PolicyJSON. Facts
// that cannot be read keep the keys locked.
func Policy(facts string) string {
	var out PolicyJSON
	if f, err := parseFacts(facts); err != nil {
		out = PolicyJSON{Findings: []FindingJSON{{"block", "The app could not check this phone."}}}
	} else {
		out = evaluate(f)
	}
	s, _ := marshal(out)
	return s
}

// AirgapError is returned when the policy keeps the keys locked. Its message
// lists why.
type AirgapError struct{ Reasons []string }

func (e *AirgapError) Error() string { return strings.Join(e.Reasons, " ") }

// blockingFacts are the facts whose absence would read as "all clear": a
// missing one is a fact that could not be read, not a false one.
var blockingFacts = []string{"socketOpened", "networkConnected", "airplaneMode", "accessibilityServices", "debuggingEnabled"}

// parseFacts decodes facts, refusing any that leave out a blocking fact or
// give null for any fact: JSON's null would read as false or as none.
func parseFacts(facts string) (FactsJSON, error) {
	var f FactsJSON
	var present map[string]json.RawMessage
	if err := json.Unmarshal([]byte(facts), &f); err != nil {
		return f, err
	}
	if err := json.Unmarshal([]byte(facts), &present); err != nil {
		return f, err
	}
	for _, k := range blockingFacts {
		if _, ok := present[k]; !ok {
			return f, errors.New("missing fact " + k)
		}
	}
	for k, v := range present {
		if string(bytes.TrimSpace(v)) == "null" {
			return f, errors.New("null fact " + k)
		}
	}
	return f, nil
}

func requireAirgap(facts string) error {
	f, err := parseFacts(facts)
	if err != nil {
		return &AirgapError{[]string{"The app could not check this phone."}}
	}
	p := evaluate(f)
	if p.OK {
		return nil
	}
	e := &AirgapError{}
	for _, x := range p.Findings {
		if x.Level == "block" {
			e.Reasons = append(e.Reasons, x.Text)
		}
	}
	return e
}
