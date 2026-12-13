# Use the phone

This page starts at the Lute Airgap welcome screen on the phone. If you
are not there yet, [set up the phone](set-up-the-phone.md) first.

Before you start, check that the phone is offline: airplane mode on, and
Wi-Fi off. Lute Airgap keeps your keys locked until airplane mode is on
and no network is connected, and it warns you while Wi-Fi is switched on.

## 1. Choose a passphrase

Tap **Get started**. You are asked for a **device passphrase**. It locks
the keys on the phone, and you will type it every time you open the app.

- Use several unrelated words, such as four or five picked at random, like
  `violin tundra pebble mosaic`. Long and typeable beats short and clever.
  It must be at least 16 characters, not counting spaces, and the most
  obvious choices are refused: repeated patterns, keyboard runs such as
  `qwerty`, a few very common words, and well-known phrases.
- Make it new. It is not your recovery phrase, and should not be a
  password you use anywhere else.
- It protects you if the phone is lost or stolen.
- It is **not** your backup. If you forget it, you recover each account from
  its recovery phrase (next step).

You type it on Lute Airgap's own keyboard, not the phone's, so no other
keyboard app ever sees it. Unlocking takes a few seconds, on purpose: it
makes guessing the passphrase slow.

## 2. Create an account

On **Accounts**, tap **New account**.

1. **Pick the kind of key**, named as Lute names it. _Falcon25_ is a
   Falcon-1024 key, designed to stay secure against quantum computers.
   _Algo25_ is the standard Algorand account (Ed25519) with the lowest
   fees. _HD_ is the same kind of key as Algo25, but one 24-word phrase holds
   many accounts.
2. **Write down the words** (25, or 24 for HD), in order, with their
   numbers, and note the kind of key next to them. This paper is the
   account. Anyone who reads it can take the funds; if you lose both it
   and the phone, the funds are gone.
   - Do not photograph it, with this phone or any other.
   - Do not type it into a phone or computer that goes online.
   - Keep it somewhere safe from fire, water and other people.
3. Tap **I have written them down**, and **check your copy**: you are
   asked for three of the words.
4. **Name the account**, for example _Savings_, and tap **Save**.

## 3. Tell Lute about the account

Lute needs the account's public address to show its balance and prepare
transactions. The address is not secret.

1. On the phone, on **Accounts**, tap **Send accounts to Lute**. The phone
   shows a moving QR code.
2. On your everyday computer, in Lute, choose **Add account**, then
   **Airgap account**, then **Scan from phone**.
3. Hold the phone up to the computer's camera until Lute has read the
   code.
4. Compare each address Lute shows with the one on the phone, then choose
   **Add**.

The account now appears in Lute, marked _Airgap_. You can receive funds
to it straight away.

## 4. Sign a transaction

This animation plays the whole trip, made from the real screens. The steps
below say the same in words.

<AirgapDemo flow="phone" />

**In Lute**, on your everyday computer:

1. Start the transaction as usual from your Airgap account and review it.
2. When you choose **Sign**, Lute asks how to reach your airgapped
   device. Choose **Phone**; Lute remembers the choice. It then takes you
   through three steps, starting with the request as a moving QR code.

**On the phone:**

1. Unlock Lute Airgap and tap **Sign**. The first time, allow the camera.
2. Point the camera at the code on Lute's screen until it has read it.
3. **Read every page.** There is one per transaction, and the first also
   sums up the request. This screen, not the online one, shows what you
   are really signing: who receives what, on which network, for what fee.
   Anything that moves funds or control in a way that is easy to miss is
   marked with a red warning; things worth knowing that are usually
   intended, such as a smart contract call, with a yellow one. **Show
   raw** shows every field as it will be signed.
4. Scroll to the end of each transaction to go on to the next. A red
   warning must be acknowledged: tap **I understand this warning** if you
   understand and intend it. If a warning surprises you, tap **Reject**.
5. On the last page, **slide to sign**: drag the handle all the way
   across. Letting go before the end signs nothing, and tapping does
   nothing; only a full slide signs.

   **Reject**, at the bottom left, is always there, and rejects the
   request without signing anything.

6. The phone shows **Signed** and a moving QR code of its own.

**Back in Lute:**

1. Click **Next** until you reach the last step, **Scan the signed code**.
   Lute turns on the computer's camera.
2. Hold the phone up to the camera until Lute has read the code.
3. Lute sends the transaction.

A request is only valid for a limited time, about 45 minutes; Lute shows
how long. If it runs out, cancel and start again. Nothing is lost.

If Lute was closed or reloaded before you scanned the signed code, open
your Airgap account in Lute and choose its **Pending** tab, which shows
how many requests are waiting. Click **Scan the code** and hold the
phone up to the camera. Lute shows the transactions it matched; check
them, then click **Send**. A request Lute already holds signed, as when
sending failed, is marked **Signed, not yet sent**: click it to check and
send it. To drop a request you will not send, click the trash can beside
it, then **Discard**.

This works for transactions you started in Lute and signed entirely on
the device. Lute keeps them only in that browser, until they are sent,
discarded or run out of time. One that a site asked for is gone when
Lute closes: start it again from the site.

If a code will not read, tap **Slower** under it (on the phone or in
Lute), and check that the screen is bright and not reflecting a light.
Both remember the speed you choose.

### Signing in to a site

Some sites ask you to prove you hold an account by signing a short message
("Sign in with Algorand"). With an Airgap account, Lute shows the sign-in
request as a moving QR code, just as it does a transaction, and you scan
it with **Sign**.

The phone shows the sign-in on one page: the site's name (its domain), the
account signing in, the message the site wrote and the network it names.
Signing moves no funds and is not a transaction, but it does let the site
treat you as the owner of the account, so:

- **Check the domain.** The phone cannot see which site asked. Sign only if
  the domain shown is the site you are signing in to.
- **Check the times**, if any are shown. The phone is kept offline and does
  not check them for you.

Scroll to the end, then slide to sign, or tap **Reject**. Lute reads the
signed code back as it does for a transaction. A request the phone cannot
sign safely, such as one whose message is not for the domain it names, is
refused before it is shown. Very rarely, a sign-in is refused because its
bytes happen to read as permission to spend from the account. Ask the site
to sign in again: a new sign-in is different.

## 5. Locking

The keys lock, and the passphrase is needed again:

- when you leave the app, or turn the screen off;
- after 5 minutes without a touch. To change that to 2 or 10 minutes,
  open **Device**, then the cog at the top right. The screen stays on
  until then;
- as soon as airplane mode is turned off or the phone connects to a
  network;
- when you tap the lock at the top right of **Accounts**.

If the phone is not offline, the Unlock screen says why, and offers
**Turn on airplane mode** or **Turn off Wi-Fi and mobile data**, which
open Android's network settings.

## Your recovery phrase again

If you lose the paper but still have the phone, open the account on
**Accounts**, tap **Show recovery phrase**, type your passphrase, and
write the words down again. Make sure no one is watching.

## Restoring an account

Restoring is for a recovery phrase that Lute Airgap made, on this phone
or another device: to replace a lost phone, or to have an account on both
the phone and the [stick](user-guide.md#restoring-an-account). Do not
restore a phrase made by an online wallet, such as Lute or Pera. Moving it
here does not make it safe, because it has already been on a device that
goes online. Create a new account here and move the funds, or rekey the
old account, to it instead. Ledger recovery phrases are not supported.
See
[Staying safe](safety.md#what-it-cannot-protect-you-from).

If the phone is lost, broken or reset, or you forget the passphrase, set
up a phone again, then on **Accounts** tap **Restore**. It asks first for
the kind of key, then for the 24 or 25 words. A few letters of each are
usually enough; to fix a word, tap it.
Pick the same kind of key the account was created with: the same words
give a different address for each kind, and the phone shows the address
so you can check.

The keys are locked to the phone's own security chip, so they work only on
that phone: copying the app's files to another phone, or to a computer,
does not take them along. The recovery phrases are the only backup. The
**Device** page says which chip holds them.

After a 24-word phrase, the phone shows the address of the phrase's first
account, account 0. For another account of the phrase, tap the arrows
beside the account number until its address shows, then tap **Continue**
and save. To add
more accounts of the same phrase later, open the saved account and tap
**Add an account from this phrase**, which starts at the next account.
Lute shows each HD account's path, such as `44'/283'/2'/0/0`: the account
number is the third number (here 2).

## Removing an account

Open the account under **Accounts** and tap **Remove from this phone**,
then type your passphrase. Make sure you have the account's recovery phrase first: without it,
the account and its funds are gone.

An HD account shares its 24 words with the other accounts made from the
same phrase. While any of them is still on the phone, so is the phrase; the
screen names them. To erase the phrase from the phone, remove them all.

## Updating

Lute Airgap updates itself from a USB stick, and keeps your accounts and
passphrase.

1. On your everyday computer, from the
   [releases page](https://github.com/GalaxyPay/lute-airgap/releases),
   download `lute-airgap-android-update-<version>.tar` and copy it to a USB
   stick as it is. Do not open or unpack it.
2. On the phone, open **Device** and tap **Update from a USB stick**.
3. Tap **Choose the update file** first, and only then plug the stick
   into the phone. A locked-down phone only reads a stick plugged in after
   that.
4. Choose the file on the stick. The phone checks its signature, and
   shows the version and the release key. The key must be
   `40FBC83D9EDBD382`. Tap **Install**.
5. A locked-down phone installs the update without asking. On a plain
   install, Android asks you to confirm, and the first time, to allow Lute
   Airgap to install apps.
6. Lute Airgap restarts into the new version, locked. Unlock as usual, and
   unplug the stick.

Lute Airgap installs only updates signed by the Lute Airgap release key,
and only newer versions, so a file changed on your everyday computer is
refused.

**Never uninstall Lute Airgap to update it:** uninstalling deletes the
keys on the phone.

## Releasing a locked-down phone

To give the phone back its normal use, open **Device** and tap **Release
this phone**, then type your passphrase. If the keys will not unlock,
tap **?** at the top right of the Unlock screen instead: it explains the
lockdown, and offers **Release this phone** at the bottom. Once your
passphrase is accepted, the lockdown is lifted: other apps, settings, Wi-Fi, USB
debugging and Android's lock screen work again, and Lute Airgap can be uninstalled like any app.
Your keys stay on the phone until you uninstall it.

To make it a locked-down phone again, it must be reset and set up from
the start.

## When you are done with the phone

Before you give away, sell or recycle the phone, make sure you have the
recovery phrase of every account on it, then reset it to factory
settings. The reset erases the keys. It always works, even on a
locked-down phone: from **Settings** if you have released it, otherwise
from the phone's recovery mode (see its maker's instructions).

A Pixel can be put back to Google's own Android with Google's
[Android Flash Tool](https://flash.android.com/); GrapheneOS
[explains how](https://grapheneos.org/install/web).
