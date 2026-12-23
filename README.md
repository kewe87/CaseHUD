<p align="center"><img src="docs/banner.png" alt="CaseHUD" width="760"></p>

<p align="center">
  <b>Das Head-up-Display für dein Gehäuse.</b><br>
  Kostenlose Software mit offenem Quellcode für die LCDs in deinem PC – Lüfter, Pumpenköpfe, Case-Screens.<br>
  CPU-/GPU-Last, Temperaturen, Kühlmittel (falls vorhanden), eigene Designs, Bilder, GIFs und Videos – lokal, ohne Cloud und ohne Konto.
</p>

<p align="center">
  <a href="#deutsch">Deutsch</a> · <a href="#english">English</a> ·
  <a href="docs/handbuch/README.md">Handbuch</a> · <a href="docs/manual/README.md">Manual</a>
</p>

> **Version 1.3** – auf echter Hardware getestet mit **UNI FAN TL LCD** (Lüfter) und **Universal Screen 8.8"**.
> Die Treiber für weitere Geräte (z. B. **HydroShift / Galahad II LCD**) sind umgesetzt, aber experimentell – Tester sind willkommen.
>
> _CaseHUD ist kein offizielles Produkt von Lian Li oder anderen Herstellern und nicht mit ihnen verbunden. Markennamen dienen nur zur Beschreibung der Kompatibilität._

<p align="center"><img src="docs/demo.gif" alt="CaseHUD Designs: Neon, Clean und Retro" width="800"></p>

<p align="center"><img src="docs/screenshot-displays.png" alt="Displays" width="820"></p>

---

## Deutsch

CaseHUD ist aus Frust entstanden: Die Originalsoftware der Hersteller war mir für meine LCD-Lüfter zu unflexibel, und andere Lösungen boten die Ansteuerung der Displays nur gegen ein Abo an. Ich wollte sehen, was in meinem PC passiert – Last, Temperaturen, Kühlmittel, beim Zocken die FPS. Also hab ich es selbst gebaut: **kostenlos, offen und mehr können**, mit mehr Designs, mehr Sensoren und voller Kontrolle, ohne Cloud und ohne Konto.

### Funktionen

Die Bedienung steht im **[Handbuch](docs/handbuch/README.md)**.

- **[Displays](docs/handbuch/displays.md):** alle LCDs mit Live-Vorschau; Sensor-Design, Bild, GIF oder Video pro Display, dunkel oder hell. Über 30 Designs in vier Sets (Clean, Neon, Retro, Cyberpunk), Editor für eigene Designs, Teilen per JSON, Community-Galerie, Aufteilung breiter Displays, AWTRIX-Pixeluhren
- **[Beleuchtung](docs/handbuch/beleuchtung.md)** (optional, standardmäßig aus): TL Controller, ASUS-ARGB, RAM (SMBus-Brücke), 8.8"-Rahmen. Aufgeklapptes Gehäuse mit laufendem Effekt, Gehäuse-Skizze und LED-Layout-Editor, Bildschirm-Ambilight und Audio-Visualizer (nur nach Zustimmung)
- **[Kühlung](docs/handbuch/kuehlung.md)** (neu in 1.2): eigene Steuerung der TL-Lüfter am Lüfter-Controller und einer Pumpe (falls vorhanden) als Schaltplan aus Sensoren, Kurven und Ausgängen, manueller Modus, Kalibrierung, Presets. Pumpe nie unter 30 % und nie aus, Alarm, Wächterprozess bei Absturz
- **[Szenen und Automatik](docs/handbuch/szenen.md):** Szenen, Rotation, Szenenwechsel beim Spielen (Spielerkennung per FPS-Messung)
- **[Sensoren](docs/handbuch/sensoren.md):** alles, was LibreHardwareMonitor kennt, mit Rechnen (z. B. `Powers/Package + Powers/GPU Package`)
- **[API und MCP](docs/handbuch/api-mcp.md):** lokale API und MCP-Server (standardmäßig aus), Rechte je Programm, KI-Verbindung per Klick, Game-Faces für Spiele und Launcher
- Ohne Streit mit Herstellersoftware (Beenden nur auf Klick), Display, Beleuchtung und Kühlung einzeln abschaltbar, Tray und Autostart

<p align="center"><img src="docs/lighting.gif" alt="Beleuchtung: Effekt „Umlauf“ auf dem aufgeklappten Gehäuse" width="820"></p>

<p align="center"><img src="docs/cooling.gif" alt="Kühlung: Schaltplan aus Sensoren, Kurven, Lüftern und Pumpe" width="820"></p>

<p align="center">
  <img src="docs/screenshot-designs.png" alt="Designs" width="410">
  <img src="docs/screenshot-editor.png" alt="Design-Editor" width="410">
</p>

Jedes Design gibt es pro Display **dunkel** oder **hell** – ideal für weiße Builds:

<p align="center"><img src="docs/designs-dark.png" alt="Designs dunkel" width="820"></p>
<p align="center"><img src="docs/designs-light.png" alt="Designs hell" width="820"></p>
<p align="center"><img src="docs/designs-sets.png" alt="Design-Sets Neon, Retro und Cyberpunk" width="820"></p>

### Schnellstart

1. Unter [Releases](../../releases) **`CaseHUD-Setup-x.y.z.exe`** herunterladen und ausführen. Das Setup installiert CaseHUD, den **Sensor-Dienst** (LibreHardwareMonitor ist eingebaut), den Treiber PawnIO und die Berechtigung für die FPS-Messung.
2. **Herstellersoftware für die Displays beenden**; CaseHUD erkennt solche Programme und fragt, ob es sie schließen soll.
3. CaseHUD startet automatisch und zeigt alle gefundenen LCDs. Schließt du das Fenster, läuft die Anzeige im Tray weiter.

Alternativ die **Portable-ZIP** (Sensoren von einem laufenden LibreHardwareMonitor). Voraussetzungen: Windows 10/11 x64 und WebView2; Videos brauchen **ffmpeg**. Die Programme sind noch nicht code-signiert, SmartScreen kann warnen ([SECURITY.md](SECURITY.md)). Weiter im Handbuch: [Erste Schritte](docs/handbuch/erste-schritte.md), [Kommandozeile](docs/handbuch/kommandozeile.md), [Fehlerbehebung](docs/handbuch/fehlerbehebung.md), [Selbst bauen und Roadmap](docs/handbuch/selbst-bauen.md).

### Unterstützte Geräte

- ✅ **getestet:** UNI FAN TL LCD (400×400, HID), Universal Screen 8.8" (1920×480, WinUSB)
- **experimentell, Tester gesucht:** HydroShift LCD / Galahad II LCD / Galahad II LCD V2 (480×480), Vision-M 9.2", Lancool 207 Digital, SL V3 LCD / TL V2 LCD (USB), TL Flex LCD / SL INF Flex LCD, EdgeHub Advanced (nur Temperatursensoren). **Geplant:** HydroShift II LCD

Experimentelle Geräte spricht CaseHUD erst nach Freigabe unter Einstellungen → Geräte an ([DRIVERS.md](docs/DRIVERS.md)). Du hast eins? Eröffne ein Issue mit Gerätename und USB-VID:PID über das Formular „Hardware-Testbericht“.

### Getestete Hardware

Die Liste wächst mit der Community (Meldung per Issue). Alle bisher vom Entwickler getestet:

- **Lüfter/Controller:** Lian Li UNI FAN TL LCD 120 (TLC12), TL LCD Reverse 120 (TLFC12), TL Reverse 120 (TLF12), UNI FAN TL Controller (2. Generation)
- **Displays:** Lian Li Universal Screen 8.8", Ulanzi TC002 mit AWTRIX NG
- **Mainboard:** ASUS ROG STRIX X870E-E GAMING WIFI (Sensoren inkl. T_Sensor, Beleuchtung)
- **RAM:** G.Skill Trident Z5 RGB DDR5-8000 CL40 (Beleuchtung über die SMBus-Brücke)
- **Wasserkühlung:** Alphacool Core Distro Plate (O11 Dynamic EVO), Core GeForce RTX 5080 (Zotac), Apex 1 CPU Block ARGB AM5 (Beleuchtung in Arbeit)
- **Gehäuse/System:** Lian Li O11 Dynamic EVO, Windows 11

### Für Entwickler: eigene Faces

Ein Face ist ein vorübergehendes Design, das ein Spiel oder Launcher über die lokale API auf den Displays zeigt, zusammen mit den Werten, die es dazu schickt. Die vollständige Beschreibung steht in [docs/API.md](docs/API.md#faces), ein [Beispiel](#faces-beispiel--faces-example) weiter unten.

**Nutzung der Schnittstelle:** Jedes Programm, auch ein kommerzielles Spiel oder ein kommerzieller Launcher, darf kostenlos und ohne Rückfrage beim Autor Faces über die API an CaseHUD senden. Das gilt nur dafür: CaseHUD selbst bleibt unter der [PolyForm Noncommercial License 1.0.0](LICENSE).

**Voraussetzung:** In CaseHUD ist die API unter **Einstellungen → Schnittstellen** (Expertenmodus) eingeschaltet. Sie ist standardmäßig aus und nur auf `127.0.0.1` erreichbar. Den Port liest das Programm aus `api.json`.

**Ablauf:**

1. Mit `POST /api/v1/pair` und dem Recht `faces` koppeln; der Nutzer bestätigt im CaseHUD-Fenster.
2. Das Face mit `PUT /api/v1/faces/{id}` anmelden.
3. Werte mit `POST /api/v1/faces/{id}/values` rund einmal pro Sekunde schicken, auch während das Face ausgeblendet ist.
4. Mit `DELETE /api/v1/faces/{id}` beenden.

**Regeln:**

- Der Nutzer entscheidet über die Zustimmung und die Displays und kann ein Face jederzeit ausblenden.
- Ein Face je Programm, höchstens 8 insgesamt.
- Die Lease gilt 2 bis 30 s (Vorgabe 5 s); ohne neue Werte endet das Face.
- Neu gezeichnet wird alle 250 bis 10000 ms (Vorgabe 1000), während eines Spiels höchstens 4 Bilder pro Sekunde.
- Grenzen: `PUT` 1 pro Sekunde und Programm, Werte 4 Aufrufe pro Sekunde und Face; bei `429 too_fast` nach 1 s wiederholen.
- Ein Kühlungsalarm geht vor: Das Face macht Platz und kommt danach von selbst zurück.
- Das Recht `faces` gibt keinen Zugriff auf Kühlung und Beleuchtung. Über MCP gibt es keine Faces.
- Das Token sicher aufbewahren und wiederverwenden, statt bei jedem Start neu zu koppeln.
- Ein älteres CaseHUD kennt keine Faces (`400`, `404` oder `405`): dann nicht wiederholen und ohne Face weitermachen.

### Netzwerk und Datenschutz

Keine Cloud, kein Konto, keine Telemetrie. Das ist alles, was CaseHUD im Netz tut:

- **Update-Hinweis:** `api.github.com`, beim Start und täglich, abschaltbar. **Update installieren:** nur auf Klick, von `github.com/kewe87/CaseHUD/releases` (signierte Prüfsummen)
- **Community-Galerie/Library:** `raw.githubusercontent.com/kewe87/CaseHUD-Library`, nur auf Abruf
- **Firmware-Prüfung:** Download-Seite auf `lian-li.com`, standardmäßig aus; der Hersteller sieht dabei deine IP-Adresse
- **AWTRIX-Suche:** UDP 4210/4211 und HTTP im lokalen Netz, nur auf Abruf
- **Lokale API und MCP:** nur `127.0.0.1`, mit Token, standardmäßig aus

Mehr dazu in [SECURITY.md](SECURITY.md).

---

## English

**CaseHUD – the head-up display for your PC case.** Free software with open source code for the LCD screens in your PC (fans, pump heads, case screens): CPU/GPU load, temperatures, coolant and pump data (if present), custom designs, images, GIFs and videos – local, no cloud, no account. It started out of frustration with inflexible vendor software and paid subscriptions; the goal is **free, open and more capable**. Version 1.3 is tested on real **UNI FAN TL LCD** fans and the **Universal Screen 8.8"**.

### Features

Usage is described in the **[Manual](docs/manual/README.md)**.

- **[Displays](docs/manual/displays.md):** live preview of all LCDs; sensor design, image, GIF or video per display, dark or light. 30+ designs in four sets (Clean, Neon, Retro, Cyberpunk), design editor, sharing as JSON, community gallery, split wide displays, AWTRIX pixel clocks
- **[Lighting](docs/manual/lighting.md)** (optional, off by default): TL controller, ASUS ARGB, RAM (SMBus bridge), 8.8" frame. Unfolded case with the running effect, case sketch and LED layout editor, screen ambilight and audio visualizer (only after consent; pictures and sound stay in memory)
- **[Cooling](docs/manual/cooling.md)** (new in 1.2): own control of the TL fans on the fan controller and of a pump (if present) as a wiring plan of sensors, curves and outputs, manual mode, calibration, presets. The pump never runs below 30 % and is never switched off; alarm, guard process on crash
- **[Scenes and automation](docs/manual/scenes.md):** scenes, rotation, scene switch while gaming (game detection by FPS measurement)
- **[Sensors](docs/manual/sensors.md)** and **[API and MCP](docs/manual/api-mcp.md):** everything LibreHardwareMonitor knows; local API and MCP server (both off by default), rights per program, AI connection with one click, game faces for games and launchers
- Permanent writes to devices (start image, serial number) are optional and off by default; CaseHUD never installs firmware. Display, lighting and cooling can be switched off individually

### Quick start

1. Download `CaseHUD-Setup-x.y.z.exe` from the [releases](../../releases) and run it (CaseHUD, sensor service, PawnIO driver, FPS capture permission).
2. Close any vendor software that controls the displays (CaseHUD detects it and offers to close it).
3. CaseHUD starts after the setup and shows all LCDs it found. Closing the window keeps it running in the tray.

Requires Windows 10/11 x64 and WebView2; videos need ffmpeg. A portable ZIP works with sensors from a running LibreHardwareMonitor. Not code-signed yet, SmartScreen may warn ([SECURITY.md](SECURITY.md)). More: [Getting started](docs/manual/getting-started.md), [Command line](docs/manual/command-line.md), [Troubleshooting](docs/manual/troubleshooting.md), [Building from source and roadmap](docs/manual/building.md).

### Supported devices

Tested: UNI FAN TL LCD, Universal Screen 8.8". Experimental, testers wanted: HydroShift LCD / Galahad II LCD (V2), Vision-M 9.2", Lancool 207 Digital, SL V3 / TL V2 LCD (USB), TL Flex / SL INF Flex LCD, EdgeHub Advanced (temperature sensors only). Planned: HydroShift II LCD. Experimental devices are only addressed after release under Settings → Devices (see [DRIVERS.md](docs/DRIVERS.md)). Own one? Open an issue with the device name and USB VID:PID ("Hardware test report" form).

**Tested hardware:** see [Getestete Hardware](#getestete-hardware) above. Report your own tests in an issue; issues and pull requests in English are welcome.

### For developers: your own faces

A face is a temporary design a game or launcher shows on the displays through the local API, together with the values it sends for it. The full reference is in [docs/API.md](docs/API.md#faces), an [example](#faces-beispiel--faces-example) is below.

**Use of the interface:** any program, commercial games and launchers included, may send faces to CaseHUD through the API free of charge and without asking the author. This covers that only: CaseHUD itself stays under the [PolyForm Noncommercial License 1.0.0](LICENSE).

**Requirement:** the API is switched on in CaseHUD under **Settings → Interfaces** (Expert mode). It is off by default and reachable on `127.0.0.1` only. The program reads the port from `api.json`.

**Flow:**

1. Pair with `POST /api/v1/pair` and the right `faces`; the user confirms in the CaseHUD window.
2. Register the face with `PUT /api/v1/faces/{id}`.
3. Send values with `POST /api/v1/faces/{id}/values` about once a second, also while the face is hidden.
4. End it with `DELETE /api/v1/faces/{id}`.

**Rules:**

- The user decides on consent and displays and can hide a face at any time.
- One face per program, 8 in all.
- The lease is 2 to 30 s (default 5 s); without new values the face ends.
- A face is redrawn every 250 to 10000 ms (default 1000), while a game runs at most 4 pictures per second.
- Limits: `PUT` 1 per second and program, values 4 calls per second and face; on `429 too_fast` try again after 1 s.
- A cooling alarm comes first: the face makes way and returns by itself afterwards.
- The right `faces` gives no access to cooling or lighting. There are no faces through MCP.
- Store the token safely and reuse it instead of pairing at every start.
- An older CaseHUD has no faces (`400`, `404` or `405`): do not retry then, go on without a face.

### Network and privacy

No cloud, no account, no telemetry. Network use: update notice (`api.github.com`, daily, can be switched off) and update install (on click only, signed checksums); community gallery/library (`raw.githubusercontent.com/kewe87/CaseHUD-Library`, on demand); firmware check (`lian-li.com`, off by default, the manufacturer sees your IP address); AWTRIX search (UDP 4210/4211, local network, on demand); local API and MCP (`127.0.0.1` only, token protected, off by default). See [SECURITY.md](SECURITY.md).

---

## Faces-Beispiel / Faces example

PowerShell mit `curl.exe`, aus / from [docs/API.md](docs/API.md#faces). `ID` und/and `TOKEN` sind Platzhalter / are placeholders.

`pair.json`:

```json
{ "name": "Demo Launcher", "scopes": ["faces"] }
```

`face.json`:

```json
{
  "name": "Demo Launcher",
  "game": "Example Game",
  "leaseSeconds": 10,
  "layouts": {
    "bar": {
      "width": 1920,
      "height": 480,
      "widgets": [
        { "type": "value", "x": 0, "y": 0, "w": 640, "h": 480, "label": "FPS", "source": "Face/real_fps" },
        { "type": "text", "x": 640, "y": 0, "w": 640, "h": 480, "source": "Face/upscaling", "text": "-", "size": 96 },
        { "type": "value", "x": 1280, "y": 0, "w": 640, "h": 480, "label": "GPU", "source": "Temperatures/GPU Core" }
      ]
    }
  }
}
```

`values.json`:

```json
{ "values": [
  { "id": "real_fps", "value": 38.8, "unit": "fps" },
  { "id": "upscaling", "text": "Balanced" }
] }
```

```powershell
$port = (Get-Content "$env:APPDATA\casehud\api.json" -Raw | ConvertFrom-Json).port
curl.exe -s -i -X POST "http://127.0.0.1:$port/api/v1/pair" -H "Content-Type: application/json" --data-binary "@pair.json"
curl.exe -s "http://127.0.0.1:$port/api/v1/pair/ID"
$token = "TOKEN"
curl.exe -s -i -X PUT "http://127.0.0.1:$port/api/v1/faces/game" -H "X-Token: $token" --data-binary "@face.json"
curl.exe -s -i -X POST "http://127.0.0.1:$port/api/v1/faces/game/values" -H "X-Token: $token" --data-binary "@values.json"
curl.exe -s -i -X DELETE "http://127.0.0.1:$port/api/v1/faces/game" -H "X-Token: $token"
```

---

## Credits

Drittanbieter-Komponenten und ihre Lizenzen: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Gefällt dir CaseHUD? / Like CaseHUD?

Dann freue ich mich über einen ⭐ auf [GitHub](https://github.com/kewe87/CaseHUD). Das hilft anderen, das Projekt zu finden. Fehler und Ideen gerne als [Issue](https://github.com/kewe87/CaseHUD/issues).

Then I'd be happy about a ⭐ on [GitHub](https://github.com/kewe87/CaseHUD). It helps others find the project. Bugs and ideas are welcome as [issues](https://github.com/kewe87/CaseHUD/issues).

## Lizenz / License

Copyright © 2026 **kewe87**. CaseHUD steht ab Version 1.2.1 unter der **[PolyForm Noncommercial License 1.0.0](LICENSE)**, der Quellcode ist offen. **Erlaubt:** private Nutzung, Hobby, Vereine, Schulen und andere gemeinnützige Zwecke, dazu Ändern und Weitergeben für diese Zwecke, mit Copyright-Hinweis „kewe87“ und Lizenz. **Nicht erlaubt:** kommerzielle Nutzung (z. B. in Firmen, von PC-Händlern und Systembauern, als Teil eines Produkts oder einer bezahlten Dienstleistung) und der **Verkauf** von CaseHUD oder davon abgeleiteter Software. Für eine kommerzielle Lizenz gern ein [Issue](https://github.com/kewe87/CaseHUD/issues) aufmachen. Versionen bis einschließlich 1.2.0 wurden unter der GPL-3.0 veröffentlicht und bleiben für diese Versionen unter der GPL-3.0.

From version 1.2.1 on, CaseHUD is licensed under the **PolyForm Noncommercial License 1.0.0**; the source code is open. **Allowed:** personal, hobby and non-profit use (clubs, schools and the like), plus modifying and sharing for those purposes, keeping the copyright notice "kewe87" and the license. **Not allowed:** commercial use (e.g. in companies, by PC shops and system builders, as part of a product or a paid service) and **selling** CaseHUD or software derived from it. For a commercial license, please open an [issue](https://github.com/kewe87/CaseHUD/issues). Versions up to and including 1.2.0 were released under the GPL-3.0 and stay under it.

## Haftungsausschluss / Disclaimer

**Deutsch:** CaseHUD ist kostenlose Software unter der PolyForm Noncommercial License 1.0.0 (nicht kommerziell) und wird ohne jegliche Gewährleistung bereitgestellt (siehe LICENSE, „No Liability“). Geräte werden über inoffizielle, unabhängig entwickelte Protokolle angesteuert. Die Nutzung erfolgt auf eigenes Risiko. Soweit gesetzlich zulässig, wird keine Haftung für Schäden an Hardware oder für Datenverlust übernommen. Die Haftung für Vorsatz, grobe Fahrlässigkeit sowie für die Verletzung von Leben, Körper oder Gesundheit bleibt unberührt. CaseHUD ist kein offizielles Produkt von Lian Li oder anderen Herstellern und steht in keiner Verbindung zu ihnen. Marken und Produktnamen gehören ihren jeweiligen Inhabern. CaseHUD installiert einen Sensor-Dienst, der mit Systemrechten läuft, und den Treiber PawnIO zum Auslesen von Sensoren. Beleuchtung und experimentelle Geräte sind optional und standardmäßig ausgeschaltet. Auf Wunsch (standardmäßig aus) schreibt CaseHUD sein Logo einmalig als Start- und Ruhebild in Lüfter-Displays und vergibt an Lüfter-Displays ohne Seriennummer eine Seriennummer. Beides sind dauerhafte Schreibvorgänge auf dem Gerät und lassen sich unter Einstellungen → Geräte ein- und ausschalten.

**English:** CaseHUD is free software under the PolyForm Noncommercial License 1.0.0 (non-commercial) and is provided without any warranty (see LICENSE, “No Liability”). Devices are driven through unofficial, independently developed protocols. Use is at your own risk. To the extent permitted by law, no liability is accepted for hardware damage or data loss. Liability for intent, gross negligence and injury to life, body or health remains unaffected. CaseHUD is not an official product of Lian Li or any other manufacturer and is not affiliated with them. Trademarks and product names belong to their respective owners. CaseHUD installs a sensor service that runs with system rights and the PawnIO driver for reading sensors. Lighting and experimental devices are optional and off by default. On request (off by default), CaseHUD writes its logo once as the start and idle image of fan displays and assigns a serial number to fan displays that have none. Both are permanent writes to the device and can be switched on and off under Settings → Devices.
