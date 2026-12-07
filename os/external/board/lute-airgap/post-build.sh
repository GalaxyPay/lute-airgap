#!/bin/sh
# Runs after every package is installed and before the rootfs is packed.
# Installs the signer, then refuses to continue if the system that was
# actually built is not the one this project promises.
set -eu

TARGET_DIR=$1
BOARD_DIR=$(dirname "$0")
SIGNER=${LUTE_AIRGAP_SIGNER_BIN:-$BOARD_DIR/../../../../signer/dist/lute-airgap-signer}

fail() {
	echo "lute-airgap post-build: $*" >&2
	exit 1
}

# --- The signer -----------------------------------------------------------
[ -f "$SIGNER" ] || fail "signer not found at $SIGNER (run signer/build.sh)"
# It must bring everything it needs: nothing on this system is there for it.
READELF=$(ls "$HOST_DIR"/bin/*-readelf | head -n 1)
if "$READELF" -d "$SIGNER" | grep -q NEEDED; then
	fail "the signer is not statically linked"
fi
install -D -m 0755 "$SIGNER" "$TARGET_DIR/usr/bin/lute-airgap-signer"

# Updates are installed only if signed with a key built into the signer. A
# release image must trust a release key, only keys from release/*.pub, and
# never the test key, whose secret half is published in the repository.
# Keys are compared whole (the signer prints each as a .pub's key line).
KEYS=$("$SIGNER" --release-keys | tr '\n' ' ')
if [ "${LUTE_AIRGAP_TEST:-0}" != "1" ]; then
	[ -n "${LUTE_AIRGAP_TEST_KEY:-}" ] || fail "the test key was not given, so it cannot be refused"
	[ -n "${LUTE_AIRGAP_ALLOWED_KEYS:-}" ] || fail "no release key in release/ (see README, Releasing)"
	[ -n "$KEYS" ] || fail "the signer trusts no release key (add release/lute-airgap.pub)"
	for key in $KEYS; do
		[ "$key" != "$LUTE_AIRGAP_TEST_KEY" ] || fail "the signer trusts the test key; refusing to build a release image"
		case " $LUTE_AIRGAP_ALLOWED_KEYS " in
		*" $key "*) ;;
		*) fail "the signer trusts $key, which is not in release/; refusing to build a release image" ;;
		esac
	done
fi
echo "lute-airgap post-build: signer trusts release keys: ${KEYS:-none}"
chmod 0755 "$TARGET_DIR/usr/bin/lute-airgap-session" "$TARGET_DIR/usr/sbin/lute-airgap-init"
mkdir -p "$TARGET_DIR/data" "$TARGET_DIR/root"

# The test image also runs the signer on the first serial port, so QEMU can
# drive it. Release images never do.
if [ "${LUTE_AIRGAP_TEST:-0}" = "1" ]; then
	echo "ttyS0::respawn:/usr/bin/lute-airgap-session" >>"$TARGET_DIR/etc/inittab"
	echo "lute-airgap post-build: TEST image (signer also on ttyS0)"
elif grep -q ttyS0 "$TARGET_DIR/etc/inittab"; then
	# A release image built on top of a test build's tree must not keep
	# the test's serial session.
	fail "inittab runs a session on ttyS0; refusing to build a release image"
fi

# --- The kernel is the one promised ---------------------------------------
# Exactly one: an old kernel's directory left in a reused build tree must
# not be the one checked.
KCONFIG=$(ls "$BUILD_DIR"/linux-[0-9c]*/.config 2>/dev/null || true)
[ -n "$KCONFIG" ] || fail "kernel .config not found"
[ "$(echo "$KCONFIG" | wc -l)" -eq 1 ] || fail "more than one kernel build in the tree ($(echo $KCONFIG)); clean it first"

# Any of these would give the system a way to reach a network, load code
# after the build, touch internal disks, or spill memory to storage.
FORBIDDEN="NET UNIX INET IPV6 PACKET NETDEVICES ETHERNET WLAN WIRELESS CFG80211 MAC80211
BT NFC RFKILL CAN WWAN ATM HAMRADIO INFINIBAND USB_NET_DRIVERS USB_USBNET
USB_GADGET USB_SERIAL USB_ACM USB4 THUNDERBOLT FIREWIRE NETWORK_FILESYSTEMS
NFS_FS CIFS MODULES KEXEC KEXEC_FILE BPF_SYSCALL DEVMEM DEVPORT ATA
BLK_DEV_NVME MMC MD BLK_DEV_LOOP BLK_DEV_NBD SWAP HIBERNATION COREDUMP
MAGIC_SYSRQ USER_NS NET_NS TUN PPP SLIP ISDN IEEE802154 6LOWPAN PHONET TIPC
NET_9P CAIF QRTR MCTP VSOCKETS SUSPEND DEBUG_FS KPROBES FTRACE KGDB PSTORE
PROC_KCORE SCSI_UFSHCD VIRTIO_BLK BLK_DEV_SR"
for opt in $FORBIDDEN; do
	if grep -q "^CONFIG_$opt=[ym]" "$KCONFIG"; then
		fail "kernel has CONFIG_$opt enabled; refusing to build an image"
	fi
done

# And these are what make it usable at all.
REQUIRED="EFI_STUB USB_STORAGE USB_UAS USB_XHCI_HCD USB_EHCI_HCD
BLK_DEV_SD VFAT_FS EXFAT_FS EXT4_FS USB_HID KEYBOARD_ATKBD VT TTY
FRAMEBUFFER_CONSOLE FB_EFI DEVTMPFS RD_GZIP ACPI HW_RANDOM
FUTEX EPOLL EVENTFD SIGNALFD TIMERFD SHMEM POSIX_TIMERS MULTIUSER PRINTK
INIT_ON_FREE_DEFAULT_ON INIT_ON_ALLOC_DEFAULT_ON RANDOMIZE_BASE
HARDENED_USERCOPY FORTIFY_SOURCE STACKPROTECTOR_STRONG"
for opt in $REQUIRED; do
	grep -q "^CONFIG_$opt=y" "$KCONFIG" || fail "kernel is missing CONFIG_$opt"
done

echo "lute-airgap post-build: kernel checks passed ($(basename "$(dirname "$KCONFIG")"))"
