// Package platform holds what differs between the appliance (the booted
// stick) and a developer's machine: where keys live, how the transfer stick
// is reached, and whether the absence of networking can be asserted.
package platform

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Volume is a mounted transfer medium.
type Volume struct {
	Label string
	Path  string
}

// AirgapReport is the result of looking for any way onto a network.
type AirgapReport struct {
	OK bool
	// Findings say what was checked and found, for the status screen.
	Findings []string
}

// Platform is the environment the signer runs in.
type Platform interface {
	// Appliance is true on the booted stick and false in development.
	Appliance() bool
	Airgap() AirgapReport
	// DataDir is the folder holding the keystore. On the stick it finds
	// and mounts the key partition first.
	DataDir() (string, error)
	// CheckKeys confirms that the folder DataDir gave is still on the only
	// key partition attached. It is called before the keystore is created,
	// opened or written: a stick that appeared since the start would make
	// the key partition ambiguous.
	CheckKeys() error
	// MountTransfer mounts whatever transfer media are attached.
	MountTransfer() []Volume
	// ReleaseTransfer flushes and unmounts; the stick can then be pulled.
	ReleaseTransfer()
	// TrustKeyboards records the keyboards attached now as the user's own.
	// The app calls it once the passphrase has been typed, which only a
	// person at a real keyboard can do.
	TrustKeyboards()
	// KeyboardSuspect gives a reason to doubt that the keys being typed
	// come from the user, or "" when there is none. A doubt stays until
	// the passphrase is typed again.
	KeyboardSuspect() string
	// NoticeKeys is called as keys arrive, so that a keyboard that types
	// and then goes away is noticed.
	NoticeKeys()
	// InstallSystem replaces the system file on this stick's boot
	// partition with image, which the caller has already verified. The
	// keys partition is not touched. On error the old system is still the
	// one that starts.
	InstallSystem(image []byte) error
	Poweroff()
	Restart()
}

// MaxSystemBytes is the largest system file an update may install. The
// boot partition is 64 MiB and holds the old file while the new one is
// written, so neither may take much more than half of it.
const MaxSystemBytes = 30 << 20

// systemPath is where UEFI firmware looks for the system on a removable
// drive, relative to the boot partition.
const systemPath = "EFI/BOOT/BOOTX64.EFI"

// systemTemp is the name the new system is written under before it takes
// the old one's place.
func systemTemp(root string) string {
	return strings.TrimSuffix(filepath.Join(root, filepath.FromSlash(systemPath)), ".EFI") + ".NEW"
}

// writeSystem puts image in place under root, which holds the boot
// partition's files. The new file is written beside the old one, flushed
// and read back, and only then renamed over it, so a failure or a power
// cut at any point before the rename leaves the old system in place. The
// rename itself is not atomic on FAT: a power cut during it can leave the
// partition with neither name pointing at a whole file, and the stick then
// has to be written again (technical/security-model.md, "Updates"). The
// read-back comes from the kernel's cache, so it catches a write the
// kernel refused, not a flash cell that went bad.
func writeSystem(root string, image []byte) error {
	final := filepath.Join(root, filepath.FromSlash(systemPath))
	tmp := systemTemp(root)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return err
	}
	_ = os.Remove(tmp) // left by an earlier attempt that was cut short
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(image)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		var back []byte
		back, err = os.ReadFile(tmp)
		if err == nil && string(back) != string(image) {
			err = errors.New("the new system file did not read back as it was written")
		}
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("The update could not be written, and the current version is still installed: %w", err)
	}
	if err := os.Rename(tmp, final); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("The update could not be put in place, and the current version is still installed: %w", err)
	}
	if d, err := os.Open(filepath.Dir(final)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func list(path string) []string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

const (
	dataMount    = "/data"
	transferRoot = "/run/transfer"
)

// Where the kernel shows its devices and mounts. Tests point these at a
// folder laid out the same way, with files standing in for the devices.
var (
	sysRoot    = "/sys"
	devRoot    = "/dev"
	procMounts = "/proc/mounts"
)

// Appliance is the booted stick. Its kernel has no networking code and no
// network, radio or internal-disk drivers. This type re-checks that at run
// time instead of taking the build's word for it, and does its own mounting
// through system calls, so the signer never starts another program.
type Appliance struct {
	mounted []string

	// mu guards what follows: the console's reader calls NoticeKeys.
	mu sync.Mutex
	// trusted holds the keyboards present when the passphrase was typed.
	trusted map[string]bool
	// doubt is the first reason found, since then, to doubt the keyboard.
	doubt string
	// devices lists keyboards and disks; nil means sysfs. Tests set it.
	devices func() (keyboards, disks []string)
}

func (*Appliance) Appliance() bool { return true }

// Airgap looks for anything that could carry data off the machine.
func (*Appliance) Airgap() AirgapReport {
	var problems []string
	var ifaces []string
	for _, n := range list("/sys/class/net") {
		if n != "lo" {
			ifaces = append(ifaces, n)
		}
	}
	if len(ifaces) > 0 {
		problems = append(problems, "Network interface present: "+strings.Join(ifaces, ", "))
	}
	// The strongest evidence: the kernel cannot create a socket at all.
	for _, family := range []struct {
		af   int
		name string
	}{{unix.AF_INET, "IPv4"}, {unix.AF_INET6, "IPv6"}, {unix.AF_PACKET, "raw packet"}, {unix.AF_BLUETOOTH, "Bluetooth"}} {
		fd, err := unix.Socket(family.af, unix.SOCK_DGRAM, 0)
		if err == nil {
			unix.Close(fd)
			problems = append(problems, "This kernel can open "+family.name+" sockets")
		}
	}
	if exists("/proc/sys/net/ipv4") || exists("/proc/sys/net/ipv6") {
		problems = append(problems, "This kernel contains a TCP/IP stack")
	}
	for _, s := range [][2]string{
		{"/sys/class/ieee80211", "Wi-Fi"},
		{"/sys/class/bluetooth", "Bluetooth"},
		{"/sys/class/rfkill", "A radio"},
		{"/sys/class/wwan", "A cellular modem"},
	} {
		if len(list(s[0])) > 0 {
			problems = append(problems, s[1]+" subsystem is active")
		}
	}
	if len(problems) > 0 {
		return AirgapReport{Findings: problems}
	}
	return AirgapReport{OK: true, Findings: []string{
		"The kernel refuses to create a network socket of any kind.",
		"No network interface exists on this system.",
		"No Wi-Fi, Bluetooth, cellular or other radio subsystem is present.",
	}}
}

func mountedAt(point string) (device string, ok bool) {
	for _, line := range strings.Split(read(procMounts), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[1] == point {
			return f[0], true
		}
	}
	return "", false
}

// keysLock serializes DataDir between sessions; /run is a tmpfs. It is held
// while the partition is found and mounted, not while the keystore is
// written: only the test image runs a second session.
const keysLock = "/run/lute-airgap-keys.lock"

// errNoKeys is DataDir's error when no key partition is found or mounted.
var errNoKeys = errors.New("The key storage partition of this stick could not be opened. The stick may be damaged or was not written completely. Create it again from the official image.")

// DataDir finds this stick's key partition and mounts it at /data, unless
// it is mounted already (the signer was restarted). Only an ext4 file
// system labeled LUTEKEYS counts, found by reading superblocks, and only
// on a disk that also has this system's boot partition: nothing on another
// stick is mounted to find it, a partition that merely has the label is
// never mounted, and when two disks offer one, neither is.
func (a *Appliance) DataDir() (string, error) {
	// The test image runs a second session on the serial port: one at a
	// time decides and mounts.
	if lock, err := os.OpenFile(keysLock, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		defer lock.Close()
		_ = unix.Flock(int(lock.Fd()), unix.LOCK_EX)
	}
	if _, ok := mountedAt(dataMount); !ok {
		found := waitForKeys(scanKeys, time.Now, time.Sleep)
		if err := oneKeysPartition(found.keys); err != nil {
			return "", err
		}
		if !found.own {
			return "", errNoKeys
		}
		// No links are followed on it either: the signer makes none, so
		// one found there was planted, to lead a write somewhere else.
		flags := uintptr(unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOEXEC | unix.MS_NOATIME | unix.MS_NOSYMFOLLOW)
		if err := unix.Mount(devRoot+"/"+found.keys[0], dataMount, "ext4", flags, ""); err != nil {
			return "", errNoKeys
		}
		_ = os.Chmod(dataMount, 0o700)
	}
	if err := a.CheckKeys(); err != nil {
		return "", err
	}
	return dataMount, nil
}

// CheckKeys confirms that /data is mounted from the only key partition
// attached, and that it is this stick's own.
func (*Appliance) CheckKeys() error {
	dev, ok := mountedAt(dataMount)
	if !ok {
		return errNoKeys
	}
	found := scanKeys()
	if err := oneKeysPartition(found.keys); err != nil {
		return err
	}
	if !found.own || devRoot+"/"+found.keys[0] != dev {
		return errNoKeys
	}
	return nil
}

// Waiting for the key partition: a USB stick can take a few seconds to
// appear after the kernel starts, and a second one may appear after the
// first. The search ends when the whole list of drives and partitions has
// stayed the same for keysSettle with this stick's key partition in it, or
// at once when two key partitions are found, and gives up after keysWait.
// Waiting on every drive, not only on those with a key partition, gives a
// stick that is still being read time to show what it holds.
const (
	keysSettle = 2 * time.Second
	keysWait   = 20 * time.Second
	keysPoll   = 250 * time.Millisecond
)

// keysScan is one look at the drives attached.
type keysScan struct {
	// devices names every drive and partition present.
	devices string
	// keys are the partitions with an ext4 file system labeled keysLabel.
	keys []string
	// own is true when there is exactly one, on a disk that also has the
	// boot partition: this stick's.
	own bool
}

func (k keysScan) same(o keysScan) bool {
	return k.devices == o.devices && strings.Join(k.keys, " ") == strings.Join(o.keys, " ") && k.own == o.own
}

// waitForKeys polls scan until its answer settles. now and sleep are the
// clock, which tests replace.
func waitForKeys(scan func() keysScan, now func() time.Time, sleep func(time.Duration)) keysScan {
	start := now()
	last := scan()
	since := start
	for {
		t := now()
		switch {
		case len(last.keys) > 1:
			return last
		case last.own && t.Sub(since) >= keysSettle:
			return last
		case t.Sub(start) >= keysWait:
			return last
		}
		sleep(keysPoll)
		if next := scan(); !next.same(last) {
			last, since = next, now()
		}
	}
}

// keysLabel is the label of the keys partition (post-image.sh), by which
// DataDir finds it and mounts it at /data.
const keysLabel = "LUTEKEYS"

// scanKeys looks at the drives attached: every block device, which of them
// hold an ext4 file system labeled keysLabel, and whether the only such one
// shares its disk with the boot partition. Only the superblock and the
// boot sector are read, from the raw devices: nothing is mounted or parsed
// beyond them.
func scanKeys() keysScan {
	var all, keys []string
	for _, name := range list(sysRoot + "/class/block") {
		if notMedia.MatchString(name) {
			continue
		}
		all = append(all, name)
		f, err := os.Open(devRoot + "/" + name)
		if err != nil {
			continue
		}
		sb := make([]byte, 1024)
		_, err = f.ReadAt(sb, 1024)
		f.Close()
		if err == nil && ext4Label(sb) == keysLabel {
			keys = append(keys, name)
		}
	}
	sort.Strings(all)
	sort.Strings(keys)
	scan := keysScan{devices: strings.Join(all, " "), keys: keys}
	if len(keys) == 1 {
		// Every stick written from the image has both partitions. A label
		// alone, on some other drive, is not this stick's key partition,
		// and such a file system is never handed to the kernel to mount.
		if disk := diskOf(keys[0]); disk != "" {
			_, err := bootPartitionOn(disk)
			scan.own = err == nil
		}
	}
	return scan
}

// diskOf is the disk a partition is on, or "".
func diskOf(part string) string {
	for _, d := range list(sysRoot + "/block") {
		if d != part && exists(filepath.Join(sysRoot, "block", d, part)) {
			return d
		}
	}
	return ""
}

// ext4Label is the volume label in an ext2, ext3 or ext4 superblock, or ""
// for anything else.
func ext4Label(sb []byte) string {
	if len(sb) < 136 || binary.LittleEndian.Uint16(sb[56:]) != 0xEF53 {
		return ""
	}
	return strings.TrimRight(string(sb[120:136]), "\x00")
}

// oneKeysPartition refuses when more than one disk offers a keys partition.
// Nothing tells two such partitions apart (every stick is written from the
// same image), so a transfer stick carrying one could be taken for this
// stick's own: a keystore set up or restored there would then travel to the
// online computer.
func oneKeysPartition(found []string) error {
	if len(found) > 1 {
		return fmt.Errorf("More than one stick with a Lute Airgap key partition is attached (%s), so this stick's own cannot be told apart. Unplug every stick but this one, then start again.", strings.Join(found, ", "))
	}
	return nil
}

// bootDisk is the disk this system keeps its keys on, which is never a
// transfer medium.
func bootDisk() string {
	dev, ok := mountedAt(dataMount)
	if !ok {
		return ""
	}
	return diskOf(strings.TrimPrefix(dev, devRoot+"/"))
}

var notMedia = regexp.MustCompile(`^(loop|ram|zram|sr|dm-|md)`)

func describe(disk, part string) string {
	vendor := read("/sys/block/" + disk + "/device/vendor")
	model := read("/sys/block/" + disk + "/device/model")
	name := strings.TrimSpace(vendor + " " + model)
	if name == "" {
		name = "USB drive"
	}
	sectors, _ := strconv.ParseFloat(read("/sys/block/"+disk+"/size"), 64)
	gb := sectors * 512 / 1e9
	size := fmt.Sprintf("%.0f GB", gb)
	if gb < 1 {
		size = fmt.Sprintf("%.0f MB", gb*1000)
	}
	return fmt.Sprintf("%s, %s (%s)", name, size, part)
}

func (a *Appliance) isMounted(mnt string) bool {
	for _, m := range a.mounted {
		if m == mnt {
			return true
		}
	}
	return false
}

func (a *Appliance) scan() []Volume {
	boot := bootDisk()
	var found []Volume
	const flags = unix.MS_NOEXEC | unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOATIME
	for _, disk := range list("/sys/block") {
		if notMedia.MatchString(disk) || disk == boot || read("/sys/block/"+disk+"/size") == "0" {
			continue
		}
		var parts []string
		for _, p := range list("/sys/block/" + disk) {
			if strings.HasPrefix(p, disk) {
				parts = append(parts, p)
			}
		}
		// A stick formatted without a partition table is one big volume.
		if len(parts) == 0 {
			parts = []string{disk}
		}
		for _, part := range parts {
			mnt := filepath.Join(transferRoot, part)
			if a.isMounted(mnt) {
				found = append(found, Volume{describe(disk, part), mnt})
				continue
			}
			if os.MkdirAll(mnt, 0o700) != nil {
				continue
			}
			dev := "/dev/" + part
			err := unix.Mount(dev, mnt, "vfat", flags, "flush,utf8,shortname=mixed")
			if err != nil {
				err = unix.Mount(dev, mnt, "exfat", flags, "")
			}
			if err != nil {
				os.Remove(mnt)
				continue
			}
			a.mounted = append(a.mounted, mnt)
			found = append(found, Volume{describe(disk, part), mnt})
		}
	}
	return found
}

func (a *Appliance) MountTransfer() []Volume {
	// A stick plugged in a moment ago may still be enumerating.
	for attempt := 0; attempt < 8; attempt++ {
		if found := a.scan(); len(found) > 0 {
			return found
		}
		time.Sleep(500 * time.Millisecond)
	}
	return nil
}

func (a *Appliance) ReleaseTransfer() {
	unix.Sync()
	for _, mnt := range a.mounted {
		if unix.Unmount(mnt, 0) == nil {
			os.Remove(mnt)
		}
	}
	a.mounted = nil
}

// ----- keyboards -----------------------------------------------------------
//
// A USB stick with hostile firmware can also announce itself as a keyboard
// and type. It cannot see the screen, so it cannot have typed the
// passphrase. Two things give such a device away: a keyboard that appears
// after the passphrase was typed, and a keyboard that sits on the same USB
// device or hub as a storage stick. Both are heuristics, and both err
// towards asking the user for more.

// notTyping are key codes (<linux/input-event-codes.h>) that the console
// turns into no text at all: power, sleep and wake buttons, volume, and
// brightness and display keys. A device with only these is a button.
var notTyping = map[int]bool{
	113: true, 114: true, 115: true, // KEY_MUTE, KEY_VOLUMEDOWN, KEY_VOLUMEUP
	116: true, 142: true, 143: true, 205: true, // KEY_POWER, KEY_SLEEP, KEY_WAKEUP, KEY_SUSPEND
	224: true, 225: true, 227: true, // KEY_BRIGHTNESSDOWN, KEY_BRIGHTNESSUP, KEY_SWITCHVIDEOMODE
	244: true, 245: true, // KEY_BRIGHTNESS_ZERO, KEY_DISPLAY_OFF
}

// canType reads a capabilities/key bitmap, printed as hex words of 64 bits
// with the most significant first, and is true if the device has any key
// the console can turn into input other than those in notTyping. Enter
// alone would not do: keypad Enter, Ctrl+M, Ctrl+J and Alt with keypad
// digits all type a carriage return too. Codes from 256 up are mouse,
// joystick and touch buttons, which the console ignores. A bitmap that
// cannot be read counts as a keyboard.
func canType(bitmap string) bool {
	words := strings.Fields(bitmap)
	for i := 0; i < len(words) && i < 4; i++ {
		w, err := strconv.ParseUint(words[len(words)-1-i], 16, 64)
		if err != nil {
			return true
		}
		for b := 0; b < 64; b++ {
			code := i*64 + b
			if code > 0 && w>>b&1 == 1 && !notTyping[code] {
				return true
			}
		}
	}
	return false
}

// keyboards returns the sysfs device path of every input device that can
// type. Buttons such as power and sleep cannot, and are left out.
func keyboards() []string {
	var out []string
	for _, name := range list("/sys/class/input") {
		if !strings.HasPrefix(name, "input") {
			continue
		}
		dir := filepath.Join("/sys/class/input", name)
		if !canType(read(filepath.Join(dir, "capabilities/key"))) {
			continue
		}
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			out = append(out, real)
		}
	}
	return out
}

// devices lists the keyboards, and the disks other than the boot stick.
func devices() (keyboardPaths, disks []string) {
	boot := bootDisk()
	for _, disk := range list("/sys/block") {
		if notMedia.MatchString(disk) || disk == boot {
			continue
		}
		if real, err := filepath.EvalSymlinks("/sys/block/" + disk); err == nil {
			disks = append(disks, real)
		}
	}
	return keyboards(), disks
}

var (
	usbInterface = regexp.MustCompile(`^\d+-[\d.]+:\d+\.\d+$`)
	usbRootHub   = regexp.MustCompile(`^usb(\d+)$`)
	usbRootPort  = regexp.MustCompile(`^(\d+)-(\d+)$`)
)

// usbPlace finds where on the USB tree a sysfs path sits: the device it
// belongs to, and the port on the computer it is plugged into, through any
// number of hubs. Both are "" for something that is not on USB.
//
// A USB 3 port is two ports to Linux, one on a USB 2 bus and one on a
// USB 3 bus, and a USB 3 hub shows up on both: a stick behind it can be on
// one bus and a keyboard behind it on the other. sysfs links the two halves
// of a port as peers, and port names the pair, so both halves give the
// same answer.
func usbPlace(path string) (device, port string) {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for i, p := range parts {
		if !usbInterface.MatchString(p) || i == 0 {
			continue
		}
		device = strings.Join(parts[:i], "/")
		for j := 0; j+1 < i; j++ {
			hub := usbRootHub.FindStringSubmatch(parts[j])
			root := usbRootPort.FindStringSubmatch(parts[j+1])
			if hub == nil || root == nil || hub[1] != root[1] {
				continue
			}
			name := "usb" + hub[1] + "-port" + root[2]
			dir := strings.Join(parts[:j+1], "/") + "/" + hub[1] + "-0:1.0/" + name
			port = name
			if other := peerPort(dir); other != "" {
				port = min(name, other) + "+" + max(name, other)
			}
			break
		}
		return device, port
	}
	return "", ""
}

// peerPort names the other half of a root port, such as usb2-port1 for
// usb1-port1, or "" if it has none. A variable, so tests can fake sysfs.
var peerPort = func(portDir string) string {
	target, err := os.Readlink(portDir + "/peer")
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}

// TrustKeyboards also forgets any doubt found before: whoever typed the
// passphrase is at a real keyboard.
func (a *Appliance) TrustKeyboards() {
	a.mu.Lock()
	defer a.mu.Unlock()
	keyboards, _ := a.sample()
	a.trusted = map[string]bool{}
	for _, k := range keyboards {
		a.trusted[k] = true
	}
	a.doubt = ""
}

// NoticeKeys is called as keys arrive. A device that types has to be
// attached while it types, even if it is gone by the time the screen asks
// for a decision, so this is when it is caught.
func (a *Appliance) NoticeKeys() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.look()
}

// KeyboardSuspect gives the first doubt found since the passphrase was
// typed: it stays until then, though whatever raised it has gone.
func (a *Appliance) KeyboardSuspect() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.look()
	return a.doubt
}

// look records a doubt, if there is one now and none yet. Callers hold mu.
func (a *Appliance) look() {
	if a.doubt == "" {
		keyboards, disks := a.sample()
		a.doubt = suspect(keyboards, disks, a.trusted)
	}
}

func (a *Appliance) sample() (keyboards, disks []string) {
	if a.devices != nil {
		return a.devices()
	}
	return devices()
}

// suspect is the decision, apart from sysfs so it can be tested.
func suspect(keyboards, disks []string, trusted map[string]bool) string {
	for _, k := range keyboards {
		if trusted != nil && !trusted[k] {
			return "A keyboard was connected after you typed your passphrase."
		}
	}
	for _, d := range disks {
		diskDev, diskPort := usbPlace(d)
		if diskDev == "" {
			continue
		}
		for _, k := range keyboards {
			keyDev, keyPort := usbPlace(k)
			if keyDev == diskDev {
				return "A USB stick attached to this computer is also acting as a keyboard."
			}
			// The same port on the computer: one hub, a chain of hubs, or a
			// keyboard with a hub in it, which a stick could be pretending to
			// be. Computers that have a hub inside wired to several of their
			// ports will always ask for the code; that errs the safe way.
			if diskPort != "" && keyPort == diskPort {
				return "A keyboard and a USB stick are attached through the same hub, so the stick cannot be told apart from the keyboard."
			}
		}
	}
	return ""
}

const bootMount = "/run/boot"

// bootPartition finds this stick's boot partition: the partition of the
// boot disk whose FAT32 volume label is LUTE-BOOT.
func bootPartition() (string, error) {
	disk := bootDisk()
	if disk == "" {
		return "", errors.New("This stick's own drive could not be found")
	}
	return bootPartitionOn(disk)
}

// bootPartitionOn finds the boot partition among disk's partitions.
func bootPartitionOn(disk string) (string, error) {
	for _, p := range list(sysRoot + "/block/" + disk) {
		if !strings.HasPrefix(p, disk) {
			continue
		}
		f, err := os.Open(devRoot + "/" + p)
		if err != nil {
			continue
		}
		sector := make([]byte, 512)
		_, err = io.ReadFull(f, sector)
		f.Close()
		// The FAT32 boot sector keeps the volume label at offset 71 and
		// the file system type at 82.
		if err == nil && string(sector[71:82]) == "LUTE-BOOT  " && string(sector[82:90]) == "FAT32   " {
			return devRoot + "/" + p, nil
		}
	}
	return "", errors.New("This stick's boot partition could not be found")
}

// InstallSystem mounts the boot partition, which is otherwise never
// mounted, for just as long as it takes to write the new system.
func (a *Appliance) InstallSystem(image []byte) error {
	if len(image) > MaxSystemBytes {
		return errors.New("The update is too large for this stick")
	}
	dev, err := bootPartition()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(bootMount, 0o700); err != nil {
		return err
	}
	const flags = unix.MS_NOEXEC | unix.MS_NOSUID | unix.MS_NODEV | unix.MS_NOATIME
	if err := unix.Mount(dev, bootMount, "vfat", flags, "flush,utf8"); err != nil {
		return fmt.Errorf("The boot partition could not be opened: %w", err)
	}
	defer func() {
		unix.Sync()
		_ = unix.Unmount(bootMount, 0)
	}()
	// What an update that was cut short left behind is not room taken.
	_ = os.Remove(systemTemp(bootMount))
	var st unix.Statfs_t
	if unix.Statfs(bootMount, &st) == nil && uint64(st.Bavail)*uint64(st.Bsize) < uint64(len(image))+(1<<20) {
		return errors.New("There is not enough room on the boot partition for the update")
	}
	return writeSystem(bootMount, image)
}

func (a *Appliance) shutdown(cmd int) {
	a.ReleaseTransfer()
	unix.Sync()
	// The keystore is already flushed on every write; this is tidiness.
	_ = unix.Unmount(dataMount, 0)
	unix.Sync()
	_ = unix.Reboot(cmd)
}

func (a *Appliance) Poweroff() { a.shutdown(unix.LINUX_REBOOT_CMD_POWER_OFF) }

func (a *Appliance) Restart() { a.shutdown(unix.LINUX_REBOOT_CMD_RESTART) }

// Dev is a normal computer, for working on the signer. Folders stand in for
// the key partition and the transfer stick, and the airgap is reported as
// absent because it is.
type Dev struct {
	Root string
}

// NewDev uses $LUTE_AIRGAP_DEV_DIR, or .dev under the current directory.
func NewDev() *Dev {
	root := os.Getenv("LUTE_AIRGAP_DEV_DIR")
	if root == "" {
		root = ".dev"
	}
	abs, err := filepath.Abs(root)
	if err == nil {
		root = abs
	}
	return &Dev{Root: root}
}

func (*Dev) Appliance() bool { return false }

func (*Dev) Airgap() AirgapReport {
	return AirgapReport{Findings: []string{
		"Development mode on an ordinary computer: there is no airgap.",
		"Use only throwaway keys here.",
	}}
}

func (*Dev) CheckKeys() error { return nil }

func (d *Dev) DataDir() (string, error) {
	dir := filepath.Join(d.Root, "data")
	return dir, os.MkdirAll(dir, 0o700)
}

func (d *Dev) MountTransfer() []Volume {
	dir := filepath.Join(d.Root, "transfer")
	if os.MkdirAll(dir, 0o755) != nil {
		return nil
	}
	return []Volume{{Label: "Folder " + dir, Path: dir}}
}

func (*Dev) ReleaseTransfer() {}

func (*Dev) TrustKeyboards() {}

func (*Dev) KeyboardSuspect() string { return "" }

func (*Dev) NoticeKeys() {}

// InstallSystem writes to the boot folder under Root.
func (d *Dev) InstallSystem(image []byte) error {
	if len(image) > MaxSystemBytes {
		return errors.New("The update is too large for this stick")
	}
	return writeSystem(filepath.Join(d.Root, "boot"), image)
}

func (*Dev) Poweroff() {}

func (*Dev) Restart() {}
