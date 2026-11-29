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
# release image must trust a release key, and never the test key, whose
# secret half is published in the repository.
KEYS=$("$SIGNER" --release-keys | tr '\n' ' ')
if [ "${LUTE_AIRGAP_TEST:-0}" != "1" ]; then
	[ -n "$KEYS" ] || fail "the signer trusts no release key (add release/lute-airgap.pub)"
	for id in $KEYS; do
		[ "$id" != "${LUTE_AIRGAP_TEST_KEY_ID:-}" ] || fail "the signer trusts the test key; refusing to build a release image"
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
fi

# --- The kernel is the one promised ---------------------------------------
KCONFIG=$(ls "$BUILD_DIR"/linux-[0-9c]*/.config 2>/dev/null | head -n 1)
[ -n "$KCONFIG" ] || fail "kernel .config not found"

# Any of these would give the system a way to reach a network, load code
# after the build, touch internal disks, or spill memory to storage.
FORBIDDEN="NET UNIX INET IPV6 PACKET NETDEVICES ETHERNET WLAN WIRELESS CFG80211 MAC80211
BT NFC RFKILL CAN WWAN ATM HAMRADIO INFINIBAND USB_NET_DRIVERS USB_USBNET
USB_GADGET USB_SERIAL USB_ACM USB4 THUNDERBOLT FIREWIRE NETWORK_FILESYSTEMS
NFS_FS CIFS MODULES KEXEC KEXEC_FILE BPF_SYSCALL DEVMEM DEVPORT ATA
BLK_DEV_NVME MMC MD BLK_DEV_LOOP BLK_DEV_NBD SWAP HIBERNATION COREDUMP
MAGIC_SYSRQ USER_NS NET_NS TUN PPP SLIP ISDN IEEE802154 6LOWPAN PHONET TIPC
NET_9P CAIF QRTR MCTP VSOCKETS"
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
