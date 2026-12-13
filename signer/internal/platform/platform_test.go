package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	usb       = "/sys/devices/pci0000:00/0000:00:14.0/usb1/"
	builtin   = "/sys/devices/platform/i8042/serio0/input/input1"
	ownKeys   = usb + "1-1/1-1:1.0/0003:046D:C31C.0001/input/input5"
	stick     = usb + "1-2/1-2:1.0/host2/target2:0:0/2:0:0:0/block/sdb"
	stickKeys = usb + "1-2/1-2:1.1/0003:DEAD:BEEF.0002/input/input9"
	hubStick  = usb + "1-3/1-3.1/1-3.1:1.0/host3/target3:0:0/3:0:0:0/block/sdc"
	hubKeys   = usb + "1-3/1-3.2/1-3.2:1.0/0003:DEAD:BEEF.0003/input/input10"
	// Two hubs deep on port 3, one hub away from hubKeys's hub.
	deepStick = usb + "1-3/1-3.4/1-3.4.1/1-3.4.1:1.0/host4/target4:0:0/4:0:0:0/block/sdd"
	// A USB 3 hub on port 4: its stick is on the USB 3 bus (2), its
	// keyboard on the USB 2 bus (1), and port 4 of each are peers.
	usb3      = "/sys/devices/pci0000:00/0000:00:14.0/usb2/"
	ssStick   = usb3 + "2-4/2-4.1/2-4.1:1.0/host5/target5:0:0/5:0:0:0/block/sde"
	ssHubKeys = usb + "1-4/1-4.2/1-4.2:1.0/0003:DEAD:BEEF.0004/input/input11"
)

// fakePeers stands in for sysfs's peer links: port 4 of the USB 2 bus and
// port 4 of the USB 3 bus are one connector.
func fakePeers(t *testing.T) {
	old := peerPort
	t.Cleanup(func() { peerPort = old })
	peerPort = func(dir string) string {
		switch filepath.Base(dir) {
		case "usb1-port4":
			return "usb2-port4"
		case "usb2-port4":
			return "usb1-port4"
		}
		return ""
	}
}

func TestUSBPlace(t *testing.T) {
	fakePeers(t)
	for _, c := range []struct{ path, device, port string }{
		{builtin, "", ""},
		{stick, usb + "1-2", "usb1-port2"},
		{stickKeys, usb + "1-2", "usb1-port2"},
		{hubStick, usb + "1-3/1-3.1", "usb1-port3"},
		{deepStick, usb + "1-3/1-3.4/1-3.4.1", "usb1-port3"},
		{ssStick, usb3 + "2-4/2-4.1", "usb1-port4+usb2-port4"},
		{ssHubKeys, usb + "1-4/1-4.2", "usb1-port4+usb2-port4"},
	} {
		if d, p := usbPlace(c.path); d != c.device || p != c.port {
			t.Errorf("usbPlace(%s) = %q, %q", c.path, d, p)
		}
	}
}

func TestSuspect(t *testing.T) {
	fakePeers(t)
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
		{"stick behind a second hub, keyboard on the first",
			[]string{builtin, hubKeys}, []string{deepStick}, map[string]bool{builtin: true, hubKeys: true}, "same hub"},
		{"USB 3 hub: stick and keyboard on different buses",
			[]string{builtin, ssHubKeys}, []string{ssStick}, map[string]bool{builtin: true, ssHubKeys: true}, "same hub"},
		{"keyboard on one port, hub with a stick on another",
			[]string{builtin, ownKeys}, []string{deepStick, ssStick}, trusted, ""},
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

// The search for the key partition waits for the drives to settle, so a
// second stick that appears soon after the first is seen; it stops at once
// when there are two, does not settle for a look-alike that showed up
// first, and gives up in the end when this stick's own never comes.
func TestWaitForKeys(t *testing.T) {
	type moment struct {
		at   time.Duration
		scan keysScan
	}
	run := func(script []moment) (keysScan, time.Duration) {
		var clock time.Duration
		scan := func() keysScan {
			var found keysScan
			for _, m := range script {
				if clock >= m.at {
					found = m.scan
				}
			}
			return found
		}
		base := time.Unix(0, 0)
		got := waitForKeys(scan, func() time.Time { return base.Add(clock) }, func(d time.Duration) { clock += d })
		return got, clock
	}
	own := keysScan{devices: "sda sda1 sda2", keys: []string{"sda2"}, own: true}
	got, took := run([]moment{{0, keysScan{}}, {time.Second, own}})
	if !got.own || took < time.Second+keysSettle || took > time.Second+keysSettle+keysPoll {
		t.Fatalf("one stick: %+v after %v", got, took)
	}
	// Another drive appearing restarts the wait, key partition or not: it
	// may yet show one.
	withOther := keysScan{devices: "sda sda1 sda2 sdb", keys: []string{"sda2"}, own: true}
	got, took = run([]moment{{0, own}, {1500 * time.Millisecond, withOther}})
	if !got.own || took < 1500*time.Millisecond+keysSettle {
		t.Fatalf("a drive that appeared was not waited for: %+v after %v", got, took)
	}
	// The transfer stick's partition shows first; this stick's comes 1.5 s
	// later, before the first has settled: both are seen.
	other := keysScan{devices: "sdb sdb1", keys: []string{"sdb1"}}
	both := keysScan{devices: "sda sda1 sda2 sdb sdb1", keys: []string{"sda2", "sdb1"}}
	got, _ = run([]moment{{0, other}, {1500 * time.Millisecond, both}})
	if len(got.keys) != 2 {
		t.Fatalf("a second stick was missed: %+v", got)
	}
	// A look-alike that shows long before this stick's own is not settled
	// on, however long it has been there alone.
	got, took = run([]moment{{0, other}, {10 * time.Second, both}})
	if len(got.keys) != 2 || took > 10*time.Second+keysPoll {
		t.Fatalf("a look-alike was taken: %+v after %v", got, took)
	}
	got, took = run([]moment{{0, other}})
	if got.own || took < keysWait || took > keysWait+keysPoll {
		t.Fatalf("only a look-alike: %+v after %v", got, took)
	}
	got, took = run([]moment{{0, keysScan{}}})
	if got.keys != nil || took < keysWait || took > keysWait+keysPoll {
		t.Fatalf("none: %+v after %v", got, took)
	}
}

// fakeDrives lays out a folder as the kernel shows drives, with files for
// the devices, and points the package at it. Each partition is given as
// "disk/part=kind", kind being keys (ext4 labeled LUTEKEYS), boot (FAT32
// labeled LUTE-BOOT), fatkeys (FAT32 labeled LUTEKEYS) or blank.
func fakeDrives(t *testing.T, mounts string, parts ...string) {
	t.Helper()
	root := t.TempDir()
	oldSys, oldDev, oldMounts := sysRoot, devRoot, procMounts
	t.Cleanup(func() { sysRoot, devRoot, procMounts = oldSys, oldDev, oldMounts })
	// mounts names devices as the stick does, /dev/sda2; here they are
	// files under a folder of the test's own.
	sysRoot, devRoot, procMounts = filepath.Join(root, "sys"), filepath.Join(root, "dev"), filepath.Join(root, "mounts")
	os.MkdirAll(devRoot, 0o755)
	os.MkdirAll(filepath.Join(sysRoot, "class", "block"), 0o755)
	os.WriteFile(procMounts, []byte(strings.ReplaceAll(mounts, "/dev/", devRoot+"/")), 0o644)
	for _, p := range parts {
		name, kind, _ := strings.Cut(p, "=")
		disk, part, _ := strings.Cut(name, "/")
		os.MkdirAll(filepath.Join(sysRoot, "block", disk, part), 0o755)
		content := make([]byte, 4096)
		switch kind {
		case "keys":
			content[1024+56], content[1024+57] = 0x53, 0xEF
			copy(content[1024+120:], keysLabel)
		case "boot":
			copy(content[71:], "LUTE-BOOT  ")
			copy(content[82:], "FAT32   ")
		case "fatkeys":
			copy(content[71:], "LUTEKEYS   ")
			copy(content[82:], "FAT32   ")
		}
		for _, dev := range []string{disk, part} {
			os.WriteFile(filepath.Join(sysRoot, "class", "block", dev), nil, 0o644)
		}
		os.WriteFile(filepath.Join(devRoot, disk), make([]byte, 4096), 0o644)
		os.WriteFile(filepath.Join(devRoot, part), content, 0o644)
	}
}

// Which partition is this stick's key partition, from the drives alone.
func TestScanKeys(t *testing.T) {
	fakeDrives(t, "", "sda/sda1=boot", "sda/sda2=keys")
	if got := scanKeys(); !got.own || strings.Join(got.keys, " ") != "sda2" || got.devices != "sda sda1 sda2" {
		t.Fatalf("this stick alone: %+v", got)
	}
	// A FAT volume that only has the label is an ordinary transfer stick.
	fakeDrives(t, "", "sda/sda1=boot", "sda/sda2=keys", "sdb/sdb1=fatkeys")
	if got := scanKeys(); !got.own || len(got.keys) != 1 {
		t.Fatalf("with a FAT stick labeled LUTEKEYS: %+v", got)
	}
	// An ext4 partition with the label, on a drive without the system, is
	// not this stick's and is not offered for mounting.
	fakeDrives(t, "", "sdb/sdb1=keys")
	if got := scanKeys(); got.own || len(got.keys) != 1 {
		t.Fatalf("a look-alike alone: %+v", got)
	}
	fakeDrives(t, "", "sda/sda1=blank", "sda/sda2=keys", "sdb/sdb1=boot")
	if got := scanKeys(); got.own {
		t.Fatalf("the boot partition is on another disk: %+v", got)
	}
	// Two of them, whatever else their drives hold: neither.
	fakeDrives(t, "", "sda/sda1=boot", "sda/sda2=keys", "sdb/sdb1=keys")
	got := scanKeys()
	if got.own || oneKeysPartition(got.keys) == nil {
		t.Fatalf("two key partitions: %+v", got)
	}
}

// CheckKeys holds only while /data is mounted from the one key partition
// attached, this stick's own.
func TestCheckKeys(t *testing.T) {
	a := &Appliance{}
	const mounted = "/dev/sda2 /data ext4 rw 0 0\n"
	fakeDrives(t, mounted, "sda/sda1=boot", "sda/sda2=keys")
	if err := a.CheckKeys(); err != nil {
		t.Fatal(err)
	}
	if bootDisk() != "sda" {
		t.Fatalf("boot disk %q", bootDisk())
	}
	if dev, err := bootPartition(); err != nil || filepath.Base(dev) != "sda1" {
		t.Fatalf("boot partition %q: %v", dev, err)
	}
	fakeDrives(t, "", "sda/sda1=boot", "sda/sda2=keys")
	if err := a.CheckKeys(); err != errNoKeys {
		t.Fatalf("nothing mounted: %v", err)
	}
	// A second stick appeared since the start.
	fakeDrives(t, mounted, "sda/sda1=boot", "sda/sda2=keys", "sdb/sdb1=keys")
	if err := a.CheckKeys(); err == nil || !strings.Contains(err.Error(), "More than one stick") {
		t.Fatalf("two key partitions: %v", err)
	}
	// /data is mounted from a device other than the one found: the sticks
	// were swapped, or a look-alike was mounted before this stick showed.
	fakeDrives(t, "/dev/sdb1 /data ext4 rw 0 0\n", "sda/sda1=boot", "sda/sda2=keys")
	if err := a.CheckKeys(); err != errNoKeys {
		t.Fatalf("mounted from another device: %v", err)
	}
	fakeDrives(t, "/dev/sdb1 /data ext4 rw 0 0\n", "sdb/sdb1=keys")
	if err := a.CheckKeys(); err != errNoKeys {
		t.Fatalf("mounted from a look-alike: %v", err)
	}
}
