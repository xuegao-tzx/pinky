# Reaching a phone on the local network

Pinky reaches an Android phone on the same Wi-Fi as this computer, and over a cable. It does not connect through Tailscale, and it does not keep a phone reachable from another network.

An Android 10 phone, which has no Wireless debugging, can still move to Wi-Fi on the computer's own network. See [Wi-Fi without Wireless debugging](#wi-fi-without-wireless-debugging).

## Wi-Fi without Wireless debugging

Android 10 has no Wireless debugging, so the phone pairs with no computer over Wi-Fi. Pinky moves it to Wi-Fi the older way, with adb listening on the network:

1. Plug the phone in and choose **Use Wi-Fi instead…**: in the ⋯ menu under its picture, in **Settings › Phones**, or at the end of **Add phone › Android**. The phone must be on the same Wi-Fi as the computer.
2. Pinky asks first and says what it opens: while it is on, any computer on the same network can try to connect to the phone. If the phone asks **Allow USB debugging?** when you are not connecting it yourself, tap **Cancel**, never **Allow**. The connection is not encrypted; use it only on Wi-Fi you trust.
3. Pinky has the phone's adb listen on the network (`adb tcpip 5555`), connects at the phone's Wi-Fi address and says when you can unplug it. If the phone cannot be reached there (another network, or one that keeps devices apart), Pinky stops the listening again and says so.

Pinky keeps the address and connects again whenever the phone is back on the network: after it slept, after the Wi-Fi dropped, and at a new address, which it finds by asking the network for the phone's adb (mDNS, `_adb._tcp`). It keeps a connection over Wi-Fi while the cable is in too, so pulling the cable does not cut the phone off.

When the phone restarts, its adb stops listening: the phone's page says so, instead of only "offline". Plug it in once and choose **Use Wi-Fi again**. **Stop the Wi-Fi connection** (the same menu, or Settings › Phones) turns it off for good: the phone's adb stops listening (`adb usb`), and Pinky reaches the phone only by cable.

Checked on a Pixel (2016, Android 10) on 2026-11-08: moved to Wi-Fi in 1.4 s, with no prompt on the phone (it trusted the computer over USB already); a dropped connection came back in 134 ms; unplugged, it went on over Wi-Fi at once; restarted, it was offline at once and said "plug it in once" as soon as it refused the connection (about 40 s later, once it was up); plugged in, **Use Wi-Fi again** took 1.6 s; **Stop the Wi-Fi connection** left nothing listening. On the Mi 10 Pro (Android 17, which takes the same switch), a phone at a new address was found with mDNS and connected again in 4.9 s.

## How the Wi-Fi switch works

For developers; the code is in `internal/driver/android/network.go` and `wifi.go`.

- The Android driver keeps phones whose adb Pinky had listen on the network in `network-phones.json`: the phone's id, its port and its Wi-Fi address (`driver.WiFiSwitch`). A record that only had a Tailscale address is dropped on load, and nothing dials one.
- `List` starts a reconnect pass now and then. For each kept Wi-Fi address without a connection, a short TCP probe goes first; then `adb connect`. An address that does not answer is looked up again with mDNS.
- Turning Wi-Fi on runs `tcpip:5555` over a connection the phone already has and connects at the phone's Wi-Fi address. Turning it off runs `usb:`. Removing the phone turns it off too.
- An address already in Tailscale's ranges (100.64.0.0/10 or fd7a:115c:a1e0::/48) is only classified, so an old serial is not treated as ordinary Wi-Fi. Pinky does not look up Tailscale and does not connect to those addresses.
