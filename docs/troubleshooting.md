# If something goes wrong

## Starting up

**The computer starts normally instead of from the stick.**
Switch it off fully, plug in the key stick, and press the boot menu key
repeatedly from the moment you switch on. The key is listed in
[Make the stick](make-the-stick.md#2-start-the-offline-computer-from-the-key-stick).
If the stick is not in the list, try another USB port, or make the stick
again.

**It shows a "security violation", or the stick is refused.**
The computer has _Secure Boot_ turned on. Open its firmware settings
(usually F2 or Del at power-on), find **Secure Boot**, turn it off, save and
try again. This does not harm the computer's normal system. Windows with
BitLocker may ask for its recovery key afterwards; have it at hand, or turn
Secure Boot back on when you are done.

**The screen stays black, or the keyboard does nothing.**
Try a plain USB keyboard and a different USB port. Very new laptops, and
Apple computers from 2016 on with built-in keyboards, may not be supported
yet. Very old PCs (before about 2012) cannot start the stick.

**It says "This computer is not airgapped" and will not continue.**
Lute Airgap found a way onto a network, which should be impossible. The
stick may have been changed. Do not use it. Make a new one from the
official image on a computer you trust.

**It says the key storage is unavailable.**
The stick was not written completely, or is damaged. Make it again. If it
held accounts, restore them from their recovery phrases.

## Reading the screen

**The text is too small or too large.**
Press **F2** to change the size. It works on every screen, including the
one asking for your passphrase.

## The transfer stick

**The transfer stick is not found.**
It must be formatted as FAT32 or exFAT, which is how sticks are sold.
Unplug it, plug it in again, wait a few seconds and choose **Look again**.

**"No requests found".**
The request file must be on the transfer stick, in the `lute-airgap`
folder, with a name like `lute-k3m9x2pq7h.json`. In Lute, choose **Save
request** again and choose that folder.

**Lute shows "Download request" instead of "Save request".**
The browser does not let websites save into a folder, so Lute downloads
the request and you move it to the stick yourself. Lute also cannot then
delete the signed file afterwards; delete it yourself, or on the offline
computer under **Device** > **Signed requests**.

Lute works best in Chrome. In Brave, this is turned off by default: type
`brave://flags/#file-system-access-api` in the address bar, set **File
System Access API** to _Enabled_, and restart Brave when asked.

**Lute says the request has not been signed yet.**
The file Lute found still has its original name, without `.signed`. Take
the transfer stick to the offline computer and sign it there first.

**Lute says the file is for a different request.**
Each file belongs to one request. Choose the one whose name matches the
request Lute shows, ending in `.signed.json`. If you canceled in Lute in
the meantime, start the transaction again.

**Lute says the request has expired.**
A request is valid for about 45 minutes. Start the transaction again in
Lute. Nothing is lost.

## Signing

**I am asked for a six-digit code.**
Lute Airgap saw a keyboard it cannot tell apart from a USB stick. Type the
code shown on the screen. [Staying safe](safety.md#the-code) explains why,
and how to avoid being asked.

**It says a transaction will not be signed.**
The request asks for a signature from an account whose key is not on this
stick. Check that you chose the right account in Lute.

## Updating

**"No update found".**
The file `lute-airgap-update-<version>.tar` must be in the `lute-airgap`
folder of the transfer stick, as downloaded. If your computer unpacked it
into a folder or into files ending in `.efi` and `.minisig`, those are not
used: delete them and copy the `.tar` file itself.

**It says the file is not a Lute Airgap update file.**
The download is incomplete or is not the update. Delete it and download
`lute-airgap-update-<version>.tar` again.

**It says the signature does not match, or the update was not signed with
a Lute Airgap release key.**
Do not use that file. It was changed after it was published, damaged, or
did not come from Lute Airgap. Delete it and download the update again,
from another computer if you can.

**It says this stick already runs that version.**
There is nothing to do: the stick is up to date. Lute Airgap does not go
back to older versions.

**The computer does not start after an update.**
Choose the stick from the boot menu again. If it still does not start,
make a new key stick from the latest image and restore your accounts from
their recovery phrases.

## Passphrase and recovery

**I forgot my passphrase.**
There is no way to reset it. Make a new key stick and choose **Restore an
account** for each account, using its 25-word recovery phrase.

**I lost the key stick.**
Your funds are still on the blockchain. Make a new key stick and restore
each account from its recovery phrase. If you think someone else may have
the stick and could guess your passphrase, move the funds to a newly
created account.

**Restoring shows a different address from the one I expect.**
The same 25 words give a different address for each kind of key. Cancel,
and restore again as the other kind (Falcon-1024 or Ed25519).

**I lost my recovery phrase but still have the stick.**
While you can still unlock the stick, open **Accounts**, choose the
account, then **Show recovery phrase**, and write it down again.

## Other questions

**Can I keep using the offline computer for other things?**
Yes. Lute Airgap runs from the stick and from memory and cannot access the
computer's own disk. A computer used for nothing else is still the safer
choice.

**The offline computer has Wi-Fi. Is that a problem?**
No. Lute Airgap contains no software able to operate network hardware of
any kind, and checks at every start that none is active.

**Is the transfer stick dangerous?**
It only ever holds public information and signatures. Whatever is on it,
Lute Airgap shows you each transaction itself and signs nothing you have
not agreed to on its own screen.
