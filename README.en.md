# Alfredo

[한국어](README.md) | English

A Go server that controls the Matter devices in your home through a web UI and an HTTP API.

<img src="docs/images/demo.gif" width="560" alt="The living room light is turned on, brightened, and recolored in the web UI at the top; curl commands in the terminal below then turn it off and open a virtual window sensor, and the web UI updates right away">

Recorded with virtual Matter devices. The web UI is in Korean.

- **Web UI**: turn devices on and off and set brightness, color temperature, color, and heating target from a phone or computer browser. The screen updates as soon as a device changes.
- **External connections**: create a token and control devices over HTTP from another tool. Any tool that can send an HTTP request works, such as a script or iPhone Shortcuts.
- **Shared with your other apps**: a Matter device already set up in another app can join Alfredo too, with a new pairing code from that app.
- **Runs in your home**: the server talks to devices directly on your home network. There is no Alfredo account or cloud.

[matterjs-server](https://github.com/matter-js/matterjs-server) handles Matter communication. Alfredo connects to it and adds the web UI and HTTP API. This document calls matterjs-server "the controller".

Alfredo is a proof of concept, and it only pairs, shows, and controls Matter devices. If you need automations, rooms, or devices that do not use Matter, [Home Assistant](https://www.home-assistant.io/) is a better fit.

## Status

One person develops Alfredo, and it is built for one person in their own home. The web UI and the API messages are in Korean only, and so are most of the other documents. There are no releases or prebuilt images, so you run it from source.

| Device or tool | What has been tested |
|---|---|
| `WiZ A.E26` Wi-Fi bulb | Paired and controlled as a real device |
| Lights, plugs, thermostats, contact, temperature, and humidity sensors | Tested with virtual devices |
| Door locks | State display only, tested with a virtual device. Alfredo cannot lock or unlock |
| Thread devices, devices behind a bridge | Not tested |
| iPhone Shortcuts | Tested in the simulator, not on a real iPhone |

Not available yet: door lock control, rooms and scenes, automations, pairing a new device directly over Bluetooth, Thread setup, multiple users, and scanning QR codes with a camera.

## Security: read this first

> [!WARNING]
> - **Do not expose Alfredo to the internet.** Do not forward a port on your router. Use a VPN when you are away from home. To open only the API for external tools, see [Deploy to Kubernetes](docs/kubernetes.en.md#expose-only-the-external-tool-api-to-the-internet).
> - **Choose a long password.** This one password can control and remove every device.
> - **With real devices, open the Matter controller on a Unix socket only.** The controller's API has no authentication. If it listens on TCP, even on `127.0.0.1`, a web page open in a browser on that computer can control your devices.
> - **Keep the data folder and the controller storage secret.** The controller storage holds the keys that control your devices. Do not share or commit either folder.

[SECURITY.md](SECURITY.md) lists what Alfredo protects and what it does not.

## Try it with virtual devices

You do not need a real device. You need [Go](https://go.dev/dl/) 1.27.5 or later and [Docker](https://docs.docker.com/get-started/get-docker/).

1. Clone the repository and start the Matter controller, a virtual sensor, and a virtual plug. The image is about 125 MB.

   ```bash
   git clone https://github.com/zzzinho/alfredo.git
   cd alfredo
   docker compose up -d matter sensor plug
   ```

2. Run Alfredo.

   ```bash
   ALFREDO_PASSWORD=your-password go run ./cmd/alfredo
   ```

3. Open <http://127.0.0.1:8090> and log in.
4. Open **기기 추가** (Add device), enter the plug's code `01693312333`, and press **등록 시작** (Start pairing). After a few seconds, the message "등록했습니다" (Paired) appears.
5. Open **기기** (Devices) and turn `Virtual plug` on and off. To add the sensor, use the code `04970112335`.

After you add the sensor, this command changes the contact sensor on the screen to "열림" (Open).

```bash
curl -X POST 127.0.0.1:5581/contact/booleanState/stateValue -d false
```

### Add the light, door lock, and thermostat

This step is optional. These three are example apps from the Matter standards group. The image is large: it downloads about 2.7 GB and uses about 11 GB of disk. It is arm64 only, so run it on an Apple Silicon Mac or arm64 Linux.

```bash
docker compose up -d
```

| Virtual device | Pairing code |
|---|---|
| Color light | `34970112332` |
| Door lock (state only) | `24970112330` |
| Thermostat | `14970112338` |

### Clean up

Stop the server with `Ctrl+C` and remove the virtual devices. Their pairing data is removed too.

```bash
docker compose down -v
```

## Real devices

Run the controller directly on a computer on the same network as your devices. Docker on macOS cannot see the devices in your home. [Node.js](https://nodejs.org/) 22.13 or later is required.

```bash
mkdir -p -m 700 ~/.alfredo
npx --yes matter-server@1.6.2 \
  --listen-address ~/.alfredo/matter.sock \
  --storage-path ~/.alfredo/matter \
  --primary-interface en0
```

Replace `en0` with the interface connected to your home network. **Do not remove `--listen-address` or change it to an IP address.** In another terminal, run Alfredo from the repository folder.

```bash
ALFREDO_MATTER_URL=unix://$HOME/.alfredo/matter.sock \
  ALFREDO_PASSWORD=your-password go run ./cmd/alfredo
```

Set up a new Wi-Fi device in its own app first. Then get a new pairing code from that app and enter it in Alfredo. [docs/real-devices.md](docs/real-devices.md) (Korean) covers network requirements, pairing codes, and troubleshooting.

## Control devices from other tools

Create a token under **설정** (Settings) in the web UI and send it in the `X-Alfredo-Token` header. A token can only read and control devices. For `device`, use the name shown in the web UI.

```bash
curl http://127.0.0.1:8090/api/integrations/command \
  -H "X-Alfredo-Token: YOUR_TOKEN" \
  -H "Accept: text/plain" \
  -d '{"device":"Virtual plug","action":"on"}'
```

These guides are in Korean:

- [Connecting external tools](docs/integrations.md)
- [iPhone Shortcuts](docs/shortcuts.md)
- [HTTP API](docs/API.md)

## Configuration

| Environment variable | Default | Meaning |
|---|---|---|
| `ALFREDO_PASSWORD` | none (required) | Password for the web UI |
| `ALFREDO_ADDR` | `127.0.0.1:8090` | Listen address. Use `0.0.0.0:8090` to connect from other devices |
| `ALFREDO_MATTER_URL` | `ws://127.0.0.1:5580/ws` | Matter controller address. Use `unix:///absolute/path.sock` with real devices |
| `ALFREDO_DATA_DIR` | `data` | Without Postgres, the folder for device names, token hashes, hashes of the pairing codes used, and the token signing key |
| `ALFREDO_SECURE_COOKIE` | `false` | Set to `true` if you connect over HTTPS only |
| `ALFREDO_PUBLIC_URL` | none | The address that external tools use from the internet, such as `https://alfredo-api.example.com`, without a port or path. It needs a [gateway setup](docs/kubernetes.en.md#expose-only-the-external-tool-api-to-the-internet) |
| `ALFREDO_DATABASE_URL` | none | Address of the Postgres that stores the state. If it is empty, the state goes to `ALFREDO_DATA_DIR`. A Postgres on another computer needs `sslmode=verify-full` |
| `ALFREDO_STORE_KEY` | none | Required with Postgres. The value that `alfredo keygen store` prints |
| `ALFREDO_SIGNING_KEY_FILE` | none | Required with both Postgres and `ALFREDO_PUBLIC_URL`. Path of a file with the output of `alfredo keygen signing` |

- With `0.0.0.0`, anyone on the same network can reach the login page. HTTP is not encrypted, so use it only on a home network you trust or inside a VPN.
- Tokens and device names are kept when the server restarts. Web logins are kept only with Postgres. Otherwise, you have to log in again.
- You need Postgres only to run several apps. [Deploy to Kubernetes](docs/kubernetes.en.md#run-several-apps-on-postgres) explains how to set it up.

## Deploy to Kubernetes

A Helm chart runs the controller and Alfredo in separate pods. You build the image yourself. [Deploy to Kubernetes](docs/kubernetes.en.md) covers the requirements, values, deployment steps, and backups.

## Questions and contributing

- **Bugs and questions**: [GitHub issues](https://github.com/zzzinho/alfredo/issues).
- **Security vulnerabilities**: report them privately as described in [SECURITY.md](SECURITY.md#security), not in a public issue.
- **Development**: [CONTRIBUTING.md](CONTRIBUTING.md#contributing) has the test commands and the checks that CI runs. The design and its reasons are in [docs/DESIGN.md](docs/DESIGN.md) (Korean).

## License

[Apache License 2.0](LICENSE)
