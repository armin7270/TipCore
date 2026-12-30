# TipCore — TipPro's fork of hiddify-core

TipCore is Armin's fork of [hiddify/hiddify-core](https://github.com/hiddify/hiddify-core)
(base 6.2.1), built for TipPro Android and Windows. GPL and upstream notices are preserved.

## Fork chain

| Repo | Fork of | Our branch | Why |
|---|---|---|---|
| `armin7270/TipCore` | `hiddify/hiddify-core` | `main` | config builder, proxy username, Windows build workflow |
| `armin7270/TipSingBox` | `hiddify/hiddify-sing-box` | `tippro/v5` (submodule `hiddify-sing-box/`) | AWG bind send semantics |
| `armin7270/TipAmneziaWG` | `hiddify/amneziawg-go` | `v5` (submodule `hiddify-sing-box/replace/amneziawg-go`) | peer timer lifecycle fix |

## What we changed

- AmneziaWG lifecycle: peer timers no longer send after the device goes down
  (lazy endpoint unload), and a bind send with no connection returns
  `net.ErrClosed` instead of `errors.ErrUnsupported`. Before this, every
  handshake/keepalive send on the closed bind logged "unsupported operation"
  and flooded the log while monitoring timed out.
- Proxy username is `tippro`; the legacy upstream username is still accepted
  with the same secret so old QR codes and saved settings keep working.
- `.github/workflows/tipcore-windows.yml` builds and tests the Windows x64
  core and publishes `hiddify-lib-windows-amd64.tar.gz` (+ `.sha256`) to a
  release. TipClient's Makefile downloads that asset for Windows.
- `.github/workflows/tipcore-android.yml` tests the DNS group, builds the
  Android core and publishes `hiddify-lib-android.tar.gz` (+ `.sha256`) to a
  release. TipClient's Makefile downloads that asset for Android.
- Balancer stickiness: the lowest group keeps a working protocol for two
  minutes, and a rival must beat it by more than 15% and 30 ms in two
  consecutive measurements before it takes the selection, so one fast ping
  on a jittery cellular network does not hop between protocols of the same
  server (in TipSingBox: `min_stay`, `switch_confirmations`). The exit IP
  info is also looked up once per server address, not once per protocol.
- DNS group: when no server's detour is ready yet (the balancer picked a
  proxy that is still connecting, such as SSH), the sequential group asks
  the servers anyway instead of failing every query at once with
  "no DNS server of dns-remote-group has a ready detour" (in TipSingBox).

Builds here have no upstream secrets: diagnostics reports are unencrypted
(TipPro's design), and configs encrypted for the upstream app / the embedded
Psiphon config cannot run. TipPro panel configs are plain, so this is fine.

## Syncing with upstream

1. In TipAmneziaWG: fetch upstream `hiddify/amneziawg-go`, rebase `v5` onto
   its `v5`, resolve, push.
2. In TipSingBox: fetch upstream `hiddify/hiddify-sing-box`, rebase
   `tippro/v5` onto the commit TipCore pins, bump `replace/amneziawg-go`,
   push.
3. In TipCore: fetch upstream `hiddify/hiddify-core`, rebase `main`, bump the
   `hiddify-sing-box` submodule pointer, run the TipCore Windows workflow,
   tag a new `v<core>-tippro.<n>` release, then pin that tag + SHA-256 in
   TipClient (Windows only) and ship a TipPro Windows version for device
   testing. Keep our diffs small and in the lowest layer that can hold them.
