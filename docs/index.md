---
layout: home

hero:
  name: Lute Airgap
  text: Cold storage for your Algorand keys
  tagline: Keep the keys to your Algorand accounts on a computer that cannot go online.
  image:
    src: /icon.svg
    alt: Lute's triskelion, drawn in asterisks as on the stick's lock screen
  actions:
    - theme: brand
      text: Make the stick
      link: /make-the-stick
    - theme: alt
      text: Use it
      link: /user-guide

features:
  - title: Keys that have never been online
    details: They are created on the offline computer and stay there, locked with a passphrase you choose.
  - title: A second look at every transaction
    details: The offline screen shows exactly what you are signing, where an online attacker cannot change it.
  - title: Post-quantum cold storage
    details: Falcon-1024 accounts as well as classic ones, which hardware wallets do not yet support.
---

![The Lute Airgap unlock screen](/lockscreen.svg)

Lute Airgap is a USB stick that turns an ordinary PC into a safe for the
keys to your Algorand accounts. It works together with
[Lute](https://lute.app), the Algorand wallet.

## The idea

Whoever holds an account's key controls its funds. A key kept in a wallet
on your everyday computer is only as safe as that computer, and that
computer is online all day.

With Lute Airgap, the key lives on a second computer that **cannot go
online at all**. That gap between the two computers is the "airgap". Your
everyday computer prepares a transaction; the offline computer shows you
exactly what it says and signs it; only the signature travels back.

```text
  Everyday computer                          Offline computer
  running Lute                               started from the Lute Airgap stick

  prepare a transaction  ── USB stick ──▶   read it on screen, sign it
  send it to the network ◀── USB stick ──   the key never leaves
```

Even if your everyday computer is taken over completely, the worst it can
do is ask. The offline computer shows you what is being asked, and nothing
is signed unless you agree.

## What it gives you

- **Keys that have never been online.** They are created on the offline
  computer and stay there, locked with a passphrase you choose.
- **Post-quantum accounts in cold storage.** Lute Airgap supports
  Algorand's Falcon-1024 accounts, which hardware wallets do not yet, as
  well as classic accounts.
- **A second look at every transaction**, on a screen an online attacker
  cannot change.
- **Nothing to buy** beyond two USB sticks, if you have an old PC or laptop
  to use as the offline computer. That computer is not changed in any way.

## What it asks of you

- A few extra seconds for each transaction, carrying a USB stick between
  two computers.
- Writing down a 25-word recovery phrase for each account and keeping the
  paper safe. That paper is your backup.
- Keeping the key stick under your control. It is not a hardware wallet:
  an ordinary USB stick can be tampered with. If you think it has been,
  stop using it and restore your accounts onto a fresh stick
  ([why](safety.md#keep-the-stick-under-your-control)).

It suits savings you move rarely. For everyday spending, an ordinary
account in Lute is more convenient.

## Start here

1. [Make the stick](make-the-stick.md): what you need, and how to prepare
   it.
2. [Use it](user-guide.md): create an account, add it to Lute, sign your
   first transaction.
3. [Staying safe](safety.md): what Lute Airgap protects you from, what it
   cannot, and the few habits that matter.
4. [If something goes wrong](troubleshooting.md).

Lute Airgap is new and has not yet been reviewed by independent security
experts. Please read [Staying safe](safety.md) before trusting it with
anything valuable.

Developers will find the source code, build instructions and technical
security model in the
[project repository](https://github.com/GalaxyPay/lute-airgap).
