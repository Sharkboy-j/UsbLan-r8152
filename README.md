# USB LAN for Synology DSM

The **USB LAN** app lets DSM administrators configure the adapter and monitor traffic. Open it from the DSM main menu or select the **USB LAN** tab when editing the network interface. The app uses English by default and switches to Russian only when DSM is set to Russian. Service logs and API responses always use English.

USB LAN discovers the network interfaces managed by the `r8152` driver. The same SPK works across adapter models and USB vendors. If several adapters are connected, use the selector in the app header. The DSM network settings tab follows the interface being edited. Refresh the app to detect newly connected adapters.

If the adapter remains disabled after USB reconnection, refresh the window and select **Enable** next to the link status. In the DSM network settings tab, the button appears in the footer. USB LAN reconnects the selected adapter to its existing dedicated Open vSwitch bridge if needed, brings the interface up and renews DHCP where configured. It leaves the saved profile unchanged. An enabled port without an Ethernet signal shows **Disconnected**.

## Install on DSM 7.4

1. Install the [official r8152 driver](https://github.com/bb-qq/r8152) and confirm that DSM sees the adapter. USB LAN contains no driver.
2. Download the [latest USB LAN release](https://github.com/Sharkboy-j/UsbLan-r8152/releases/latest) for your platform. In Package Center, select **Manual Install** and choose the USB LAN SPK for your NAS platform.
3. After each manual installation or manual update, run `sudo /var/packages/USBLan/scripts/activate` over SSH. This installs the verified settings service and links its lifecycle to the USB LAN package.
4. Open **USB LAN** from the DSM main menu as an administrator.

Before uninstalling, run `sudo /var/packages/USBLan/scripts/activate remove`. This removes the service and leaves saved settings and the driver in place.

### Moving from a combined package

Use a built-in Ethernet connection for the entire migration. Back up `/usr/local/etc/usblan/`. If your package is **USB LAN (r8152)**, uninstall it before installing the official driver. If you have the older **USBLan** package with its own driver service, run its `activate remove` command before uninstalling it. Replacing the driver disconnects USB networking. Confirm connectivity with the official driver before installing this app.

### MAC restoration

The service reapplies saved profiles when it detects the adapter or a recreated Open vSwitch bridge. It cannot guarantee that the MAC changes before the first DHCP request. On DHCP interfaces it restarts the DHCP client after changing the MAC. A temporary lease under the factory MAC and a brief disconnect are possible.
### Adapter settings

Use **Connection** to change or restore the MAC address, set the MTU and choose which link modes to advertise. After applying changes, check connectivity and confirm within 90 seconds. Otherwise, the service attempts to restore the previous settings.

Available link modes, Wake-on-LAN and energy-saving options depend on what the adapter and kernel report. USB LAN keeps a separate traffic history for each interface. It uses the permanent MAC address reported at runtime to restore each adapter's settings after reconnecting. If that address is unavailable or shared by multiple connected adapters, settings are temporary and MAC editing is disabled.

![USB LAN connection settings, including the MAC address, MTU and link modes](docs/screenshots/connection.png)

| Power | Performance |
| --- | --- |
| [![Wake-on-LAN, USB power and Energy Efficient Ethernet](docs/screenshots/power.png)](docs/screenshots/power.png) | [![Receive buffers, flow control and hardware offloading](docs/screenshots/performance.png)](docs/screenshots/performance.png) |
| **Statistics** | **Diagnostics** |
| [![Live traffic rates, adapter temperature and Realtek counters](docs/screenshots/statistics.png)](docs/screenshots/statistics.png) | [![Driver version, USB bus, link modes and ethtool output](docs/screenshots/diagnostics.png)](docs/screenshots/diagnostics.png) |

The **Statistics** tab shows traffic rates and, when the driver reports a sensor reading, a separate adapter temperature chart in °C. The NAS samples each interface every 500 ms and keeps the last minute in memory, even when you switch tabs. Hover over either chart to see a timestamp and the recorded values. The readings above the charts stay live. The **Bytes** row shows exact totals and rounded sizes in decimal units (1 KB = 1,000 bytes).

The screenshots show real traffic measurements with example IP and MAC addresses.

If a request fails, select **Collect diagnostics** under the error, then **Copy report** or **Save report** (.txt). You can also collect a report on the **Diagnostics** tab even if the adapter did not load. The app reads the current status and recent request history without reapplying settings.

The report includes the package version, HTTP details, timings and byte counts from the service, CGI and browser. It excludes addresses, cookies, settings and response contents. DSM administrators can retrieve up to eight recent requests from the in-memory log at `/run/usblan-control/requests.log`. Successful background polls are skipped. Restarting the service clears the log.

### Monitoring and event history

**Monitoring** runs on the NAS every two seconds, even with the window closed. It records link changes, adapter removal, increases in Linux and Realtek error counters, and USB resets and TX timeouts reported by the kernel. The last 200 events across all adapters are saved in `/usr/local/etc/usblan/events.json`. Filter the log by adapter or select **All adapters** to review disconnected devices. Monitoring starts with the service and does not import old kernel messages. If the kernel log is unavailable, the app displays a warning.

A possible TX stall is logged after ten seconds of outstanding USB transfers without completions, Linux TX activity without an increase in the Realtek TX packet counter, or failed IPv4 gateway ARP resolution following TX activity. These are local indicators. They cannot prove that frames reached the switch. Monitoring sends no probes and never resets an interface. The **Statistics** tab shows hardware RX and TX errors separately from Linux counters.

## Signed updates

**Moving from 2.0.0-19 or earlier?** Install 2.0.0-20 or later manually from [this repository](https://github.com/Sharkboy-j/UsbLan-r8152/releases/latest) and run `sudo /var/packages/USBLan/scripts/activate` once. This replaces the old installer and switches signature verification to the new repository. Leave the separate r8152 driver installed.

Open the standalone USB LAN window to check GitHub Releases. Checks repeat every six hours while the window is open. Click the version in the footer to check immediately. Select **Install update** to confirm a specific version. Only USB LAN restarts. Save or revert pending changes first.

The updater accepts newer stable releases for the installed DSM platform only. It verifies the Sigstore signature on `SHA256SUMS`, the SPK digest and the package metadata. The signature is external to the SPK. Unsigned releases cannot be installed by the updater. If the installer is disabled, run `sudo /var/packages/USBLan/scripts/enable-updates`. To disable it, append `--disable`. Manual installation and activation are required to replace the trusted installer itself.

## Build

Use Go 1.25.8 or newer, Bash and Python 3.9+ with LZMA support. Run `python3 package.py` for all 29 DSM 7.4 platforms or `python3 package.py r1000 geminilake` for selected platforms. The build compiles one static executable per CPU architecture in parallel and writes platform-specific packages to `dist/<version>/`. No Synology kernel SDK is required.

### Publishing

Set a higher build number in `package/INFO` and push a matching tag such as `v2.0.0-21`. The release workflow builds all 29 packages, signs the checksum manifest with Sigstore using GitHub Actions OIDC, verifies it with the packaged updater and publishes the SPKs, `SHA256SUMS` and `SHA256SUMS.sigstore.json`. Local builds are unsigned.
