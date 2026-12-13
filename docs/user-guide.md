# Use the stick

This page starts at the Lute Airgap welcome screen. If you are not there
yet, [make the stick](make-the-stick.md) first.

## 1. Choose a passphrase

The first time, you are asked for a **device passphrase**. It locks the
keys on the stick, and you will type it at every start.

- Use several unrelated words, such as four or five picked at random, like
  `violin tundra pebble mosaic`. Long and typeable beats short and clever.
  It must be at least 16 characters, not counting spaces, and the most
  obvious choices are refused: repeated patterns, keyboard runs such as
  `qwerty`, a few very common words, and well-known phrases.
- Make it new. It is not your recovery phrase, and should not be a
  password you use anywhere else.
- It protects you if the stick is lost or stolen.
- It is **not** your backup. If you forget it, you recover each account from
  its recovery phrase (next step).

## 2. Create an account

Choose **Create a new account**.

1. **Pick the kind of key**, named as Lute names it. _Falcon25_ is the
   post-quantum option (Falcon-1024). _Algo25_ is the classic Algorand
   account (Ed25519) with the lowest fees. _HD_ is the same kind of key
   as Algo25, but one 24-word phrase holds many accounts.
2. **Write down the words** (25, or 24 for HD), in order, with their
   numbers, and note the kind of key next to them. This paper is the
   account. Anyone who reads it can take the funds; if you lose both it
   and the stick, the funds are gone.
   - Do not photograph it.
   - Do not type it into a phone or computer that goes online.
   - Keep it somewhere safe from fire, water and other people.
3. **Check your copy.** You are asked for three of the words.
4. **Name the account**, for example _Savings_.

## 3. Tell Lute about the account

Lute needs the account's public address to show its balance and prepare
transactions. The address is not secret.

On the offline computer:

1. Plug in the **transfer stick**.
2. Choose **Accounts**, then **Send accounts to Lute**.
3. Wait for the message that the stick is safely ejected, then unplug it.

On your everyday computer:

1. Plug in the transfer stick.
2. In Lute, choose **Add account**, then **Airgap account**.
3. Choose the file `accounts.json` in the `lute-airgap` folder on the stick.
4. Compare each address with the one on the offline screen: choose
   **Accounts** in the main menu and open the account to see its whole
   address. Then choose **Add**.

The account now appears in Lute, marked _Airgap_. You can receive funds
to it straight away.

## 4. Sign a transaction

This animation plays the whole trip, made from the real screens. The steps
below say the same in words.

<AirgapDemo flow="stick" />

**In Lute**, on your everyday computer:

1. Start the transaction as usual from your Airgap account and review it.
2. When you choose **Sign**, Lute shows three steps. Plug in the transfer
   stick, click **Save request** and choose the `lute-airgap` folder on it.
   Lute saves the request there, named like `lute-k3m9x2pq7h.json`. (Where
   the browser cannot save to a folder, the button reads **Download
   request** instead: move the downloaded file into that folder yourself.
   Brave can save to a folder once it is turned on; see
   [If something goes wrong](troubleshooting.md#the-transfer-stick).)
3. Click **Next**, leave Lute open on that screen and eject the stick.

**On the offline computer** (start it from the key stick and unlock it if
it is not already running):

1. Plug in the transfer stick and choose **Sign a request**. The
   request opens straight away; if the stick holds more than one waiting
   to be signed, choose which.
2. **Read every screen.** There is one per transaction, and the first also
   sums up the request. This screen, not the online one, shows what you
   are really signing: who receives what, on which network, for what fee.
   Anything that moves funds or control in a way that is easy to miss is
   marked with a red warning; things worth knowing that are usually
   intended, such as a smart contract call, with a yellow one. If a
   warning surprises you, press Esc. Tab shows the transaction raw, every
   field as it will be signed, and Tab again goes back to the summary.
3. Give your decision on the last transaction's screen. What it asks for
   depends on the request:

   - **Enter to sign**: nothing is unusual about the request. Press Enter
     on the last transaction.
   - **Type yes to sign**: the request raised a red warning. Press Enter
     on the last transaction, and on the next screen, if you understand and
     intend the warning, type `yes` and press Enter. Yellow warnings alone
     do not ask for this.
   - **To sign, type this code**: Lute Airgap cannot be sure the typing
     comes from you, and asks for the six digits shown on the screen.
     [Staying safe](safety.md#on-the-stick-the-code) explains when and why.

   Esc always rejects, and nothing is signed. The Right arrow moves on to
   the next transaction like Enter, but never signs.

4. The signatures are added to the request, which is renamed to end in
   `.signed.json`, as in `lute-k3m9x2pq7h.signed.json`. Wait for the
   message that the stick is safely ejected, then unplug it.

**Back in Lute:**

1. Plug in the transfer stick.
2. Click **Next** to reach the last step, then **Load signed file**. Lute
   reads it from the folder you saved the request to, and deletes it from
   the stick. If it cannot find it there, it asks you to pick the file
   ending in `.signed.json`.
3. Lute sends the transaction.

A request is only valid for a limited time, about 45 minutes; Lute shows
how long. If it runs out, cancel and start again. Nothing is lost.

If Lute was closed or reloaded before you loaded the signed file, open
your Airgap account in Lute and choose its **Pending** tab, which shows
how many requests are waiting. Click **Load signed file** and pick the
file ending in `.signed.json` from the transfer stick. Lute shows the
transactions it matched; check them, then click **Send**. A request Lute
already holds signed, as when sending failed, is marked **Signed, not yet
sent**: click it to check and send it. To drop a request you will not
send, click the trash can beside it, then **Discard**.

This works for transactions you started in Lute and signed entirely on
the device. Lute keeps them only in that browser, until they are sent,
discarded or run out of time. One that a site asked for is gone when
Lute closes: start it again from the site.

### Signing in to a site

Some sites ask you to prove you hold an account by signing a short message
("Sign in with Algorand"). With an Airgap account, Lute carries the
sign-in request over the transfer stick just as it does a transaction:
save the request, sign it on the offline computer, and load the signed
file back.

On the offline computer, the sign-in has one screen of its own. It shows
the site's name (its domain), the account signing in, the message the site
wrote and the network it names. Signing moves no funds and is not a
transaction, but it does let the site treat you as the owner of the
account, so:

- **Check the domain.** The offline computer cannot see which site asked.
  Sign only if the domain shown is the site you are signing in to.
- **Check the times**, if any are shown. The offline computer has no clock
  it can trust, so it does not check them for you.

Enter signs and Esc rejects, as for a transaction; Tab shows the message
raw. A request the device cannot sign safely, such as one whose message is
not for the domain it names, is refused before it is shown. Very rarely, a
sign-in is refused because its bytes happen to read as permission to spend
from the account. Ask the site to sign in again: a new sign-in is
different.

### Clearing old requests

Once the transaction is sent, its file on the transfer stick is of no
further use. Lute deletes it when it reads it from the folder you saved
the request to. If you picked the file yourself, delete it on the
everyday computer, or on the offline one under **Device** > **Signed
requests**, which can also review and sign a request again.
[Staying safe](safety.md) explains why it matters.

## 5. When you are done

Press **F10** to power off, then unplug the key stick and store it.
Nothing is left behind on the offline computer. F10 works on any screen
and does not ask first: anything unfinished on that screen is lost, but
your keys stay encrypted on the stick.

If you leave it for 5 minutes without pressing a key, Lute Airgap locks
itself and asks for the passphrase again. To wait longer (10 or 30
minutes), or never lock by itself, open **Device**, then **Auto-lock**,
and type your passphrase to confirm.
Press **F9** to lock it straight away, from any screen.

The bottom row of every screen lists the keys that work there. The arrows
move around: Right opens the highlighted screen and Left goes back, like
Esc. Anything that changes a setting, answers a question or writes a file
needs Enter; Right does not do it, and the bottom row then shows Enter on
its own instead of Right/Enter. The arrows do nothing where typing is
expected.

## Restoring an account

Restoring is for a recovery phrase that Lute Airgap made, on this stick
or another device: to replace a lost stick, or to have an account on both
the stick and the [phone app](use-the-phone.md#restoring-an-account). Do
not restore a phrase made by an online wallet, such as Lute or Pera.
Moving it here does not make it safe, because it has already been on a
device that goes online. Create a new account here and move the funds, or
rekey the old account, to it instead. Ledger recovery phrases are not
supported. See
[Staying safe](safety.md#what-it-cannot-protect-you-from).

If the key stick is lost, damaged or you forget the passphrase, make a new
key stick, then choose **Restore an account**. It asks first for the kind
of key, then for the 24 or 25 words.
Pick the same kind of key the account was created with: the same words
give a different address for each kind, and the screen shows the address
so you can check. Before the account is saved, you type your passphrase
again.

After a 24-word phrase, the stick shows the address of the phrase's first
account, account 0. For another account of the phrase, choose **Next
account** or **Previous account** until its address shows, then **Use
this account** and name it. To add more accounts of the same phrase later, choose the
saved account under **Accounts**, then **Add an account from this
phrase**, which starts at the next account. Lute shows each HD account's
path, such as `44'/283'/2'/0/0`: the account number is the third number
(here 2).

A recovery phrase also works in Lute itself (Add account, then _Falcon25
account_, _Algo25 account_ or an HD wallet, Import). Doing that puts the
key on an online computer, which is exactly what Lute Airgap exists to
avoid; treat it as a last resort.

## Renaming an account

Choose the account under **Accounts**, then **Rename**, and type your
passphrase. A name has at most 40 characters, and no two accounts on the
stick can share one.

## Removing an account

Choose the account under **Accounts**, then **Remove from this device**.
Type `REMOVE`, then your passphrase. Make sure you have the account's recovery phrase first: without it,
the account and its funds are gone.

An HD account shares its 24 words with the other accounts made from the
same phrase. While any of them is still on the stick, so is the phrase; the
screen names them. To erase the phrase from the stick, remove them all.

## Updating

Lute Airgap updates itself from the transfer stick, and keeps your accounts
and passphrase.

1. From the [releases page](https://github.com/GalaxyPay/lute-airgap/releases),
   download the update for the new version:
   `lute-airgap-stick-update-<version>.tar`. Take the one with `stick` in
   its name: the phone's update ends in the same way.
2. Save it into the `lute-airgap` folder on the transfer stick as it is. Do
   not open or unpack it.
3. On the offline computer, choose **Device**, then **Update Lute Airgap**.
4. It checks the signature. If the update is genuine and newer, it shows
   the version; choose **Install update**. Do not unplug either stick until
   it says it is done.
5. It restarts into the new version. Unlock as usual.

Lute Airgap installs only updates signed by the Lute Airgap release key, so
a file changed on your everyday computer is refused. Once the update is
installed, it deletes the update file from the transfer stick.

Do not write a new image over your key stick to update it: that erases the
keys on it.

## Text size

Press **F2** on any screen to change the text size. The choice is
remembered on the stick.
