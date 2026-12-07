package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	usb       = "/sys/devices/pci0000:00/0000:00:14.0/usb1/"
	builtin   = "/sys/devices/platform/i8042/serio0/input/input1"
	ownKeys   = usb + "1-1/1-1:1.0/0003:046D:C31C.0001/input/input5"
	stick     = usb + "1-2/1-2:1.0/host2/target2:0:0/2:0:0:0/block/sdb"
	stickKeys = usb + "1-2/1-2:1.1/0003:DEAD:BEEF.0002/input/input9"
	hubStick  = usb + "1-3/1-3.1/1-3.1:1.0/host3/target3:0:0/3:0:0:0/block/sdc"
	hubKeys   = usb + "1-3/1-3.2/1-3.2:1.0/0003:DEAD:BEEF.0003/input/input10"
)

func TestUSBPlace(t *testing.T) {
	for _, c := range []struct{ path, device, hub string }{
		{builtin, "", ""},
		{stick, usb + "1-2", ""},
		{stickKeys, usb + "1-2", ""},
		{hubStick, usb + "1-3/1-3.1", usb + "1-3"},
	} {
		if d, h := usbPlace(c.path); d != c.device || h != c.hub {
			t.Errorf("usbPlace(%s) = %q, %q", c.path, d, h)
		}
	}
}

func TestSuspect(t *testing.T) {
	trusted := map[string]bool{builtin: true, ownKeys: true}
	for _, c := range []struct {
		name      string
		keyboards []string
		disks     []string
		trusted   map[string]bool
		want      string
	}{
		{"own keyboard and a plain stick", []string{builtin, ownKeys}, []string{stick}, trusted, ""},
		{"nothing trusted yet", []string{builtin}, []string{stick}, nil, ""},
		{"keyboard appears later", []string{builtin, ownKeys, stickKeys}, nil, trusted, "after you typed"},
		{"stick that is also a keyboard, present from the start",
			[]string{builtin, stickKeys}, []string{stick}, map[string]bool{builtin: true, stickKeys: true}, "also acting as a keyboard"},
		{"stick and keyboard behind one hub",
			[]string{builtin, hubKeys}, []string{hubStick}, map[string]bool{builtin: true, hubKeys: true}, "same hub"},
	} {
		got := suspect(c.keyboards, c.disks, c.trusted)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// A keyboard that types and then goes away leaves a doubt behind, which
// only typing the passphrase again clears.
func TestDoubtOutlivesTheKeyboard(t *testing.T) {
	attached := []string{builtin}
	a := &Appliance{devices: func() ([]string, []string) { return attached, nil }}
	a.TrustKeyboards()
	if got := a.KeyboardSuspect(); got != "" {
		t.Fatalf("own keyboard: %q", got)
	}
	attached = []string{builtin, stickKeys}
	a.NoticeKeys() // it types
	attached = []string{builtin}
	if got := a.KeyboardSuspect(); !strings.Contains(got, "after you typed") {
		t.Fatalf("after the keyboard left: %q", got)
	}
	a.TrustKeyboards()
	if got := a.KeyboardSuspect(); got != "" {
		t.Fatalf("after the passphrase: %q", got)
	}
}

func TestCanType(t *testing.T) {
	for _, c := range []struct {
		name, bitmap string
		want         bool
	}{
		{"a full keyboard", "120013000307f 0 0 0 0 0 1000000000007 ff9f207ac14057ff febeffdfffefffff fffffffffffffffe", true},
		// Only keypad Enter (96): the old test, for Enter (28), missed it.
		{"keypad Enter only", "100000000 0", true},
		// Ctrl (29) and M (50).
		{"Ctrl and M", "4000020000000", true},
		{"power button", "10000000000000 0", false},
		{"sleep and wake", "c000 0 0", false},
		{"volume keys", "e000000000000 0", false},
		{"mouse buttons", "1f0000 0 0 0 0", false},
		{"nothing", "0", false},
		{"unreadable", "zz", true},
	} {
		if got := canType(c.bitmap); got != c.want {
			t.Errorf("%s: canType = %v", c.name, got)
		}
	}
}

func TestKeysPartitionIsOne(t *testing.T) {
	sb := make([]byte, 1024)
	sb[56], sb[57] = 0x53, 0xEF
	copy(sb[120:], keysLabel)
	if got := ext4Label(sb); got != keysLabel {
		t.Fatalf("label %q", got)
	}
	sb[56] = 0 // not ext4: a FAT stick's bytes there mean nothing
	if got := ext4Label(sb); got != "" {
		t.Fatalf("label %q from a non-ext4 superblock", got)
	}
	if err := oneKeysPartition([]string{"sda2"}); err != nil {
		t.Fatal(err)
	}
	if err := oneKeysPartition([]string{"sda2", "sdb1"}); err == nil || !strings.Contains(err.Error(), "sda2, sdb1") {
		t.Fatalf("two keys partitions: %v", err)
	}
}

func TestWriteSystemReplacesTheFileAndLeavesNothingBehind(t *testing.T) {
	root := t.TempDir()
	final := filepath.Join(root, "EFI", "BOOT", "BOOTX64.EFI")
	os.MkdirAll(filepath.Dir(final), 0o755)
	os.WriteFile(final, []byte("old system"), 0o644)
	// A file left by an attempt that was cut short is cleared away.
	os.WriteFile(filepath.Join(root, "EFI", "BOOT", "BOOTX64.NEW"), []byte("half"), 0o644)

	if err := writeSystem(root, []byte("new system")); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(final); string(got) != "new system" {
		t.Fatalf("system file holds %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(final))
	if len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
}
