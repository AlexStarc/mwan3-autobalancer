# mwan3-autobalancer

An adaptive N-WAN policy controller for OpenWrt/mwan3, with a minimal authenticated LuCI interface.

## Screenshots

Actual LuCI captures from router validation. The displayed speeds and shares are example measurements. English and Russian follow the normal LuCI language preference.

![English LuCI interface showing WAN speeds, proposed and applied shares, budgets and settings](docs/screenshots/luci-en.jpg)

<details>
<summary>Russian interface</summary>

![Russian LuCI interface](docs/screenshots/luci-ru.jpg)

</details>

<details>
<summary>Mobile interface</summary>

<img src="docs/screenshots/luci-en-mobile.jpg" alt="English LuCI interface with responsive WAN cards at a 390-pixel viewport" width="360">

</details>

## Project status

The controller and LuCI interface are implemented. Router validation has covered bounded measurements, controlled runtime changes, independent crash recovery and startup failure. See the [device validation report](docs/DEVICE-VALIDATION.ru.md) for evidence and limits. This is an experimental controller; installation starts in observation mode. No source code from KIT BusRouter has been copied into this repository.

The tested integration target is OpenWrt 24.10.8, mwan3 2.11.16 and the IPv4 iptables-legacy backend on an ARM64 router. Support for additional versions and firewall backends requires separate verification.

## Behavior

- Discover any supported number of WAN members from a selected mwan3 policy.
- Measure per-WAN throughput with explicit time, payload and persistent budget limits.
- Preserve curl transport errors when a measurement fails, including transfers without an HTTP response.
- Optionally discover Yandex CDN download servers separately through each WAN, with cached addresses and automatic refresh after target failures.
- Smooth valid measurements and calculate proportional weights, retaining configured priorities and safe behavior when measurements are missing or stale.
- Update only the selected runtime policy without restarting mwan3 or flushing conntrack.
- Provide one LuCI page for WAN status, measured speeds, proposed/applied shares, probe budgets and essential settings.
- Start in observation mode, with automatic policy changes disabled until the adapter and integration tests pass.

This is connection-based load balancing. It does not combine several WANs within one TCP stream.

## Measurement source

Choose **Yandex (automatic server selection)** in LuCI to obtain download addresses from Yandex Internetometer through each online WAN. Yandex describes its server selection in its [measurement methodology](https://yandex.ru/support2/internet/en/methodology). A manual download URL is not required in this mode. **Manual URL** remains the default for existing and new installations; an empty manual URL disables measurements in that mode.

Yandex addresses are cached privately in `/var/run/mwan3-autobalancer` for each WAN device/source address. The controller refreshes them after 24 hours or three download transport/HTTP failures. Discovery attempts are at least ten minutes apart. If refresh fails, an existing valid cached address remains usable. Changing a discovered address does not erase speed history. Status polling does not trigger discovery or downloads.

The controller prefers the validated service `fallbackUrl` supplied by the API: native router checks found dedicated `cloudcdn-*` test hosts unreachable on a mobile WAN while the service fallback supported bounded downloads. If no valid fallback is supplied, a validated primary download URL can be used. The address is obtained from the API rather than hardcoded.

Discovery reserves at most 64 KiB from the same persistent per-WAN daily allowance before making its bounded HTTPS request. Payload measurements retain the configured byte/time limits and confidence requirements. The returned 50 MiB file can be too short for a confident measurement on a very fast link; such samples remain rejected.

The Internetometer API is undocumented and can change. Automatic discovery handles CDN URL changes while the API remains compatible; it does not repair USB disconnects, operator outages or changes to the API contract. Manual URL mode remains available as a fallback.

## Probe scheduling

Automatic measurements wait for at least five minutes of continuously observed online state after a WAN reconnects. The controller checks availability about every 20 seconds; an offline WAN leaves the proposed routing policy immediately on that check, without waiting for a speed test. A short disconnect entirely between checks may go undetected.

For each enabled WAN, the controller retains calibration for up to five minutes after it observes a disconnect. Stock mwan3 still handles failover immediately. If the same WAN returns before the deadline with unchanged device, source and configuration, the controller can restore the previous weights without recalibration. A longer outage starts a new calibration on return. Overlapping outages have independent deadlines. Configuration changes and foreign rules still undergo normal validation during the grace period.

Actual measurement attempts on each logical WAN are at least 15 minutes apart, including after reconnects, source/device changes and daemon restarts. Consecutive failed measurements retry after 15, 30 and then 60 minutes, capped at 60; success resets the failure streak. Calibration needs two valid samples and permits at most five actual attempts. Its finite window expands to fit these pauses and serial measurements; waiting for Yandex discovery does not count as a measurement failure or consume an attempt. Quota and confidence limits still apply, including the existing single bounded larger-payload retry within one attempt.

After successful calibration, hybrid mode uses the configured maintenance interval: six hours by default, or the existing four-hour setting if configured. Failed maintenance measurements use the same failure backoff. On-change mode stops active measurements after calibration completes or is exhausted. An exhausted hybrid calibration returns to its configured maintenance interval.

The private `/var/run/mwan3-autobalancer/state.json` stores the per-WAN throttle independently of samples, before payload transfer starts. Keep this file through daemon/service restarts; deleting runtime state or rebooting the router clears it. On startup the controller waits for five fresh online minutes because continuity during downtime is unknown. Migrating older state adds a conservative 15-minute wait; existing samples remain usable only for the same channel epoch. Daily reservations stay in their separate persistent budget file.

**Measure** in LuCI, `probe`, and explicit `once` commands bypass automatic timing guards. They still require an online WAN and enforce transport and quota checks; their actual measurement outcomes update the automatic throttle. LuCI **Measure** and `probe` remain observation-only. The displayed next measurement includes settling, discovery deferrals and retry guards; status polling itself never starts a probe.

## Documents

- [Design](docs/specs/2026-10-06-design.md)
- [Python versus Go comparison](docs/research/2026-10-06-python-vs-go.md)
- [Emergency recovery and removal commands](docs/RECOVERY.ru.md)
- [Calibration, maintenance and probe budgets (Russian)](docs/SCHEDULING.ru.md)
- [Router validation and its limits (Russian)](docs/DEVICE-VALIDATION.ru.md)
- [v0.1.2 retry fix and router upgrade validation (Russian)](docs/DEVICE-VALIDATION-0.1.2.ru.md)
- [v0.1.3 watchdog readiness and LuCI validation (Russian)](docs/DEVICE-VALIDATION-0.1.3.ru.md)
- [v0.1.4 curl diagnostics and router validation (Russian)](docs/DEVICE-VALIDATION-0.1.4.ru.md)
- [v0.1.5 Yandex discovery and router validation (Russian)](docs/DEVICE-VALIDATION-0.1.5.ru.md)
- [v0.1.6 reconnect-safe scheduling and router validation (Russian)](docs/DEVICE-VALIDATION-0.1.6.ru.md)

The implementation language is Go with a pure-Go release profile. LuCI remains a small authenticated JS frontend, without a separate public web server. The initial schedule uses a finite calibration phase followed by the configured maintenance probes (six hours by default); an optional on-change mode stops periodic active probes after calibration while keeping supervision running.

The LuCI page supports English and Russian using the normal LuCI language preference. English is the source language; the Russian catalog is included in the UI package. Changing the display language does not alter WAN settings or the controller mode.

The module supports Go 1.23 and later. CI checks the SDK's Go 1.23.12 baseline alongside Go 1.27.1; the router needs neither a compiler nor a Python runtime.

Automatic applying fails closed when the independent recovery watchdog is unavailable. The controller does not flash firmware, change bootloader/LAN/Wi-Fi settings, or persist measured weights to the base mwan3 configuration. Controlled device tests verified refusal without watchdog readiness and restoration after a controller crash; this is not a guarantee against arbitrary defects in a root process.

If configuration or WAN generation changes before an update is armed, the controller leaves the rules unchanged and tries again on the next normal cycle using a fresh snapshot. Policy conflicts, unavailable recovery and uncertain writes remain blocked until verified recovery; a safe refusal does not permanently disable automatic updates. Controller 0.1.2-r1 also retires the two legacy generation-change blockers while preserving measurements, schedules, budgets and settings. Controller 0.1.3-r1 retries verified watchdog unavailability before arming an update, and LuCI 0.1.3-r1 clears stale mode validation when readiness returns. Controller 0.1.4-r1 fixes curl failure diagnostics; the unchanged LuCI package remains 0.1.3-r1.

Controller and LuCI 0.1.5-r1 add optional Yandex discovery. Existing configurations continue using the manual URL provider until Yandex is selected.

Backend 0.1.6-r3 waits when the complete stock rule set matches a different set of online WANs during hotplug. Each normal cycle checks again without changing the configured mode or forcing a speed test. Application resumes only after the current stock policy or the controller's recorded rules pass validation. Restoring a rebuilt policy respects the configured weight hysteresis. Foreign rules still pause automatic mode. A previous hard pause requires verified rollback and explicit re-enabling.

Backend 0.1.6-r2 repairs a fast reconnect race on tracked IPv4 members of the selected policy in automatic mode. A late `disconnected` event can leave mwan3 offline even after the tracker reports its first connection. The hotplug helper waits up to 30 seconds for a successful tracking round in the same session, checks the live device and route under the mwan3 lock, and rebuilds the selected stock policy. Traffic can resume before the next speed measurement. It does not change UCI weights, measurement budgets or the configured failover order. Remove any older per-interface workaround when upgrading.

Controller and LuCI 0.1.6-r1 add reconnect-safe measurement scheduling with persisted per-WAN attempt spacing and failure backoff. Existing probe budgets, URLs, maintenance intervals and routing settings are retained.

## Reference project

[KIT BusRouter](https://git.keylinkit.net/allen/kit-busrouter) was studied as an example of a measure/smooth/decide/apply control loop. No redistribution license was located in its repository root or the examined WAN-controller package. This project will contain independently written code and will not include upstream fleet configurations, credentials or deployment assets.

## License

MIT for this project's own files. See [LICENSE](LICENSE).
