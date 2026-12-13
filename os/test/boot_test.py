#!/usr/bin/env python3
"""Boots the test image in QEMU and uses the signer the way a person would.

The machine is given a working network card on purpose: the system must
still report that it has no network. Five boots are made, to cover:

  1. first run: passphrase, a new Falcon account (recovery phrase
     check), and the accounts file written to a second USB stick;
  2. a later run: unlocking the stored keys, signing a request, and
     installing a signed update from the transfer stick;
  3. the updated stick: it starts, and the keys still unlock;
  4. a transfer stick whose FAT volume is labeled LUTEKEYS: ignored, the
     keys still unlock;
  5. a second stick with an ext4 partition labeled LUTEKEYS: the signer
     refuses to choose between them, and mounts neither.

Run through ./build.sh test, which builds the image this needs: the test
image also shows the signer on the serial port, which release images do not.
"""
import base64
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time

import pexpect

PASSPHRASE = "violin tundra pebble mosaic"
MIB = 1024 * 1024
BOOT_PART = 1 * MIB
KEYS_PART = 65 * MIB  # after the 1 MiB gap and the 64 MiB boot partition
TRANSFER_PART = 1 * MIB
ENTER = "\r"
DOWN = "\x1b[B"
END = "\x1b[F"
F10 = "\x1b[21~"
# A screen that decides (the last review page, a confirmation) ignores keys
# for 300 ms after it appears, so keys typed ahead are not taken as the
# answer (tui.settle). A person never answers that fast; this test must wait
# too, or its key is dropped and the signer waits for another.
SETTLE = 1.0


def sh(*cmd, **kw):
    return subprocess.run(cmd, check=True, **kw)


def make_transfer_stick(path, label="TRANSFER"):
    """A stick as sold: one FAT32 partition in an MBR table."""
    sh("truncate", "-s", "64M", path)
    sh("sfdisk", "--quiet", path, input=b"start=2048, type=c\n")
    part = path + ".part"
    sh("truncate", "-s", "63M", part)
    sh("mkfs.vfat", "-F", "32", "-n", label, part, stdout=subprocess.DEVNULL)
    sh("dd", f"if={part}", f"of={path}", "bs=1M", "seek=1", "conv=notrunc",
       stderr=subprocess.DEVNULL)
    os.remove(part)


def mtools(path):
    return f"{path}@@{TRANSFER_PART}"


def read_transfer(path, name):
    out = sh("mcopy", "-i", mtools(path), f"::lute-airgap/{name}", "-",
             stdout=subprocess.PIPE)
    return out.stdout.decode()


def copy_to_transfer(path, src):
    sh("mcopy", "-o", "-i", mtools(path), src, "::lute-airgap/")


def read_boot_file(stick):
    out = sh("mcopy", "-i", f"{stick}@@{BOOT_PART}", "::EFI/BOOT/BOOTX64.EFI", "-",
             stdout=subprocess.PIPE)
    return out.stdout


def write_transfer(path, name, text):
    with tempfile.NamedTemporaryFile("w", suffix=".json", delete=False) as f:
        f.write(text)
    sh("mcopy", "-o", "-i", mtools(path), f.name, f"::lute-airgap/{name}")
    os.remove(f.name)


def qemu(stick, transfer):
    ovmf = next(p for p in ("/usr/share/ovmf/OVMF.fd", "/usr/share/OVMF/OVMF_CODE.fd")
                if os.path.exists(p))
    kvm = os.access("/dev/kvm", os.W_OK)
    args = [
        "-machine", "q35" + (",accel=kvm" if kvm else ""),
        "-cpu", "host" if kvm else "max",
        "-m", "2048", "-smp", "2", "-bios", ovmf,
        "-display", "none", "-serial", "stdio", "-monitor", "none", "-no-reboot",
        # A real, connected network card the system must be unable to use.
        "-netdev", "user,id=net0", "-device", "e1000,netdev=net0",
        "-device", "qemu-xhci,id=xhci",
        "-drive", f"if=none,id=boot,format=raw,file={stick}",
        "-device", "usb-storage,bus=xhci.0,drive=boot,bootindex=1",
        "-drive", f"if=none,id=xfer,format=raw,file={transfer}",
        "-device", "usb-storage,bus=xhci.0,drive=xfer",
    ]
    print(f">> qemu ({'kvm' if kvm else 'emulated, slow'})", flush=True)
    child = pexpect.spawn("qemu-system-x86_64", args, encoding="utf-8",
                          codec_errors="replace", timeout=900)
    child.logfile_read = open(os.environ.get("BOOT_LOG", "/tmp/boot.log"), "a")
    return child


def step(text):
    print(f"   {text}", flush=True)


def power_off(child, at_menu=False):
    """Powers off with F10 from the main menu. at_menu says the menu has
    already been matched: it is drawn once, so waiting for it again would
    hang."""
    if not at_menu:
        child.expect("Main menu")
    child.send(F10)  # powers off at once, without asking
    child.expect(pexpect.EOF)
    child.close()


def first_boot(stick, transfer):
    child = qemu(stick, transfer)
    child.expect("Welcome")
    step("booted to the welcome screen")
    child.send(ENTER)
    child.expect("Before you start")
    # The page must be read to the end; End gets there whatever the size.
    child.send(END + ENTER)
    child.expect("Choose a passphrase")
    child.send(PASSPHRASE + ENTER)
    child.expect("Type it again")
    child.send(PASSPHRASE + ENTER)
    child.expect("Key storage created")
    step("keystore created on the key partition")
    child.send(ENTER)
    child.expect("Main menu")
    if "AIRGAP VERIFIED" not in child.before:
        raise SystemExit("FAIL: the system did not report a verified airgap")
    step("airgap verified with a network card attached")

    child.send(ENTER)  # Create a new account
    child.expect("What kind of key")
    child.send(ENTER)  # Falcon-1024
    child.expect("Write these 25 words")
    child.expect("Written down")  # the legend, drawn after the words
    words = [w for _, w in sorted(
        {(int(n), w) for n, w in re.findall(r"(\d+)\. ([a-z]+)", child.before)})]
    if len(words) != 25:
        raise SystemExit(f"FAIL: read {len(words)} recovery words, expected 25")
    child.send(ENTER)
    answered = set()
    # The colon matters: output arrives in pieces, and "1" may be half of "12".
    while child.expect([r"Word number (\d+):", "Account name"]) == 0:
        n = int(child.match.group(1))
        if n not in answered:
            answered.add(n)
            child.send(words[n - 1] + ENTER)
    step("recovery phrase shown and checked")
    child.send(ENTER)  # keep the suggested name
    child.expect("Account ready")
    child.send(ENTER)

    child.expect("Main menu")
    child.send("2")  # Accounts
    child.send(ENTER)
    child.expect("Send accounts to Lute")
    child.send(END)  # the last entry
    child.send(ENTER)
    child.expect("Accounts written")
    child.expect("safely ejected")
    child.send(ENTER)
    step("accounts file written to the transfer stick")
    power_off(child)
    step("powered off cleanly")
    return words


def minimal_payment(sender, receiver):
    """Canonical msgpack of a 1 ALGO TestNet payment, built by hand."""
    def b32(addr):
        return base64.b32decode(addr + "======")[:32]

    def s(text):
        raw = text.encode()
        return bytes([0xA0 | len(raw)]) + raw

    def bin8(raw):
        return bytes([0xC4, len(raw)]) + raw

    def u(n):
        if n < 0x80:
            return bytes([n])
        if n < 0x10000:
            return b"\xcd" + n.to_bytes(2, "big")
        return b"\xce" + n.to_bytes(4, "big")

    genesis_hash = base64.b64decode("SGO1GKSzyE7IEPItTxCByw9x8FmnrCDexi9/cOUJOiI=")
    fields = [  # keys in sorted order, zero values omitted
        ("amt", u(1_000_000)), ("fee", u(1000)), ("fv", u(1000)),
        ("gen", s("testnet-v1.0")), ("gh", bin8(genesis_hash)), ("lv", u(2000)),
        ("rcv", bin8(b32(receiver))), ("snd", bin8(b32(sender))), ("type", s("pay")),
    ]
    return bytes([0x80 | len(fields)]) + b"".join(s(k) + v for k, v in fields)


def second_boot(stick, transfer, addr, update):
    receiver = "7ZUECA7HFLZTXENRV24SHLU4AVPUTMTTDUFUBNBD64C73F3UHRTHAIOF6Q"
    txn = base64.b64encode(minimal_payment(addr, receiver)).decode()
    request = {
        "format": "lute-airgap/txns", "v": 1, "id": "boottest01",
        "origin": "boot test", "txns": [{"txn": txn, "signer": addr}],
    }
    write_transfer(transfer, "lute-boottest01.json", json.dumps(request))
    copy_to_transfer(transfer, update)

    child = qemu(stick, transfer)
    child.expect("Unlock")
    child.send(PASSPHRASE + ENTER)
    child.expect("Main menu")
    step("stored keys unlocked after a reboot")
    child.send(ENTER)  # Sign a request
    # One transaction, so one screen: the request overview on top, then the
    # transaction. Enter pages down ("Read on") until the end has been on
    # screen, where an ordinary payment from an ordinary keyboard is signed
    # by Enter itself. Every frame is drawn whole and its legend ends with
    # Esc's "Reject", so each match of it is one complete frame. This is the
    # last screen, which decides, so each key waits out SETTLE.
    child.expect("Transaction 1 of 1")
    seen = ""
    while True:
        child.expect("Reject")
        seen += child.before
        time.sleep(SETTLE)
        if "Read on" not in child.before:
            break
        child.send(ENTER)
    for want in ("Algorand TestNet", "Send 1 ALGO to", "Enter signs 1 transaction"):
        if want not in seen:
            raise SystemExit(f"FAIL: the review never showed {want!r}")
    if "type this code" in seen or "Type yes" in seen:
        raise SystemExit("FAIL: a plain request asked for more than Enter")
    child.send(ENTER)
    # The signing is reported in a toast on the main menu, which is drawn
    # before it in the same frame; no key is needed to get back there.
    child.expect("1 transaction signed")
    step("request reviewed and signed")

    child.send("3")  # Device
    child.send(ENTER)
    child.expect("Update Lute Airgap")
    child.send(ENTER)
    child.expect("Install update")
    child.expect("Version 99.0.0 is ready to install")
    child.expect("Power off")  # the legend, the last thing drawn
    child.send(DOWN)  # Cancel is first
    child.send(ENTER)
    child.expect("Update installed")
    step("signed update checked and installed")
    child.send(ENTER)
    # The test machine is told not to reboot, so restarting ends it.
    child.expect(pexpect.EOF)
    child.close()

    signed = json.loads(read_transfer(transfer, "lute-boottest01.signed.json"))
    assert signed["format"] == "lute-airgap/txns" and signed["id"] == "boottest01"
    assert signed["txns"][0]["txn"] == txn, "the signed file changed the transaction"
    blob = base64.b64decode(signed["txns"][0]["stxn"])
    # A Falcon signature travels as a pqsig map holding the scheme id "f1".
    assert b"pqsig" in blob and b"sch\xc4\x02f1" in blob, "no Falcon signature in the output"
    assert base64.b64decode(txn)[1:] in blob, "signed a different transaction"
    step(f"signed file holds a Falcon signature ({len(blob)} bytes)")

    with tarfile.open(update) as tar:
        (member,) = [m for m in tar.getmembers() if m.name.endswith(".efi")]
        system = tar.extractfile(member).read()
    assert read_boot_file(stick) == system, "the update is not what the stick now starts"
    names = sh("mdir", "-b", "-i", mtools(transfer), "::lute-airgap/", stdout=subprocess.PIPE).stdout
    assert os.path.basename(update).encode() not in names, "the update file was left on the transfer stick"
    step("the stick's system file is the update, and the update file is deleted")


def make_lookalike_keys_stick(path):
    """A stick an online computer could prepare: one ext4 partition with
    the label of this stick's key partition."""
    sh("truncate", "-s", "64M", path)
    sh("sfdisk", "--quiet", path, input=b"start=2048, type=83\n")
    part = path + ".part"
    sh("truncate", "-s", "63M", part)
    sh("mkfs.ext4", "-q", "-F", "-L", "LUTEKEYS", part)
    sh("dd", f"if={part}", f"of={path}", "bs=1M", "seek=1", "conv=notrunc",
       stderr=subprocess.DEVNULL)
    os.remove(part)


def fourth_boot(stick, work):
    transfer = os.path.join(work, "fat-lutekeys.img")
    make_transfer_stick(transfer, label="LUTEKEYS")
    child = qemu(stick, transfer)
    child.expect("Unlock")
    child.send(PASSPHRASE + ENTER)
    child.expect("Main menu")
    step("a FAT volume labeled LUTEKEYS is not taken for the key partition")
    power_off(child, at_menu=True)


def file_digest(path):
    digest = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def fifth_boot(stick, work):
    other = os.path.join(work, "ext4-lutekeys.img")
    make_lookalike_keys_stick(other)
    before = [file_digest(stick), file_digest(other)]
    child = qemu(stick, other)
    child.expect("More than one stick with a Lute Airgap key partition")
    child.close(force=True)
    # Mounting an ext4 file system writes its superblock (the mount count
    # and time), so images that are byte for byte as they were show that
    # neither key partition was mounted at /data, or anywhere.
    assert [file_digest(stick), file_digest(other)] == before, "a key partition was mounted"
    step("two ext4 LUTEKEYS partitions: refused, and neither was mounted")


def third_boot(stick, transfer):
    child = qemu(stick, transfer)
    child.expect("Unlock")
    child.send(PASSPHRASE + ENTER)
    child.expect("Main menu")
    step("the updated stick starts and unlocks the same keys")
    power_off(child, at_menu=True)
    step("powered off cleanly")


def main():
    image, update = sys.argv[1], sys.argv[2]
    work = tempfile.mkdtemp(prefix="lute-airgap-test-")
    try:
        stick = os.path.join(work, "stick.img")
        transfer = os.path.join(work, "transfer.img")
        shutil.copy(image, stick)
        make_transfer_stick(transfer)

        print(">> First boot", flush=True)
        words = first_boot(stick, transfer)

        accounts = json.loads(read_transfer(transfer, "accounts.json"))
        assert accounts["format"] == "lute-airgap/accounts", accounts
        (account,) = accounts["accounts"]
        assert account["type"] == "falcon25" and len(account["addr"]) == 58
        assert len(base64.b64decode(account["falconPk"])) == 1793
        step(f"exported account {account['addr'][:8]}...")

        keystore = sh("debugfs", "-R", "cat /keystore.json", f"{stick}?offset={KEYS_PART}",
                      stdout=subprocess.PIPE, stderr=subprocess.DEVNULL).stdout.decode()
        assert json.loads(keystore)["format"] == "lute-airgap/keystore"
        leaked = [w for w in words if len(w) > 5 and w in keystore]
        assert not leaked, f"recovery words in the keystore file: {leaked}"
        assert account["addr"] not in keystore, "the address is in the keystore file"
        step("keystore on the stick is encrypted, addresses included")

        print(">> Second boot", flush=True)
        second_boot(stick, transfer, account["addr"], update)

        print(">> Third boot", flush=True)
        third_boot(stick, transfer)

        print(">> Fourth boot", flush=True)
        fourth_boot(stick, work)

        print(">> Fifth boot", flush=True)
        fifth_boot(stick, work)
        print("PASS")
    finally:
        shutil.rmtree(work, ignore_errors=True)


if __name__ == "__main__":
    main()
