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
