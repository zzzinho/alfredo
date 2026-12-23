# Alfredo

[한국어](README.md) | English

A Go server that controls the Matter devices in your home through a web UI and an HTTP API.

<img src="docs/images/demo.gif" width="560" alt="The living room light is turned on, brightened, and recolored in the web UI at the top; curl commands in the terminal below then turn it off and open a virtual window sensor, and the web UI updates right away">

Recorded with virtual Matter devices. The web UI is in Korean.

- **Web UI**: turn devices on and off and set brightness, color temperature, color, and heating target from a phone or computer browser. The screen updates as soon as a device changes.
- **External connections**: create a token and control devices over HTTP from another tool. Any tool that can send an HTTP request works, such as a script or iPhone Shortcuts.
- **Shared with your other apps**: a Matter device already set up in another app can join Alfredo too, with a new pairing code from that app.
- **Runs in your home**: the server talks to devices directly on your home network. There is no Alfredo account or cloud.

<p>
  <img src="docs/images/phone-devices.png" width="280" alt="Phone screen: device list">
  <img src="docs/images/phone-light.png" width="280" alt="Phone screen: brightness, color temperature, and color controls for a light">
</p>

## Status

Alfredo is a proof of concept, built for one person in their own home. The web UI, the API messages, and the other documents are in Korean only.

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
> - **Do not expose Alfredo to the internet.** Do not forward a port on your router. Use a VPN when you are away from home.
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

When you are done, stop the server with `Ctrl+C` and remove the virtual devices. Their pairing data is removed too.

```bash
docker compose down -v
```

### Add the light, door lock, and thermostat

These three are example apps from the Matter standards group. The image is large: it downloads about 2.7 GB and uses about 11 GB of disk. It is arm64 only, so run it on an Apple Silicon Mac or arm64 Linux.

```bash
docker compose up -d
```

| Virtual device | Pairing code |
|---|---|
| Color light | `34970112332` |
| Door lock (state only) | `24970112330` |
| Thermostat | `14970112338` |

## Real devices

Run the controller directly on a computer on the same network as your devices. Docker on macOS cannot see the devices in your home. Node.js 22.13 or later is required.

```bash
mkdir -p -m 700 ~/.alfredo
npx --yes matter-server@1.6.2 \
  --listen-address ~/.alfredo/matter.sock \
  --storage-path ~/.alfredo/matter \
  --primary-interface en0
```

Replace `en0` with the interface connected to your home network. **Do not remove `--listen-address` or change it to an IP address.** In another terminal, run Alfredo.

```bash
ALFREDO_MATTER_URL=unix://$HOME/.alfredo/matter.sock ALFREDO_PASSWORD=your-password go run ./cmd/alfredo
```

Set up a new Wi-Fi device in its own app first. Then get a new pairing code from that app and enter it in Alfredo. [docs/real-devices.md](docs/real-devices.md) (Korean) covers network requirements, pairing codes, and troubleshooting.

## Control devices from other tools

Create a token under **설정** (Settings) in the web UI and send it in the `Authorization` header. A token can only read and control devices.

```bash
curl http://127.0.0.1:8090/api/integrations/command \
  -H "Authorization: Bearer YOUR_TOKEN" \
  -H "Accept: text/plain" \
  -d '{"device":"Living room light","action":"on"}'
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
| `ALFREDO_DATA_DIR` | `data` | Folder for device names and token hashes |
| `ALFREDO_SECURE_COOKIE` | `false` | Set to `true` if you connect over HTTPS only |

- With `0.0.0.0`, anyone on the same network can reach the login page. HTTP is not encrypted, so use it only on a home network you trust or inside a VPN.
- You have to log in again after the server restarts. Tokens and device names are kept.

## Deploy to Kubernetes

[deploy/alfredo](deploy/alfredo) is a Helm chart that runs the controller and Alfredo in one pod. It contains values for the repository owner's cluster, so it does not work on another cluster as is.

### Values to change for your cluster

| File | Value | Change it to |
|---|---|---|
| [values.yaml](deploy/alfredo/values.yaml) | `image` | The address and digest of the image you build and push |
| | `host` | The HTTPS host name for the web UI |
| | `primaryInterface` | The node's network interface on the same network as your devices |
| [deployment.yaml](deploy/alfredo/templates/deployment.yaml) | `nodeSelector` | The name of a node on the same network as your devices |
| [httproute.yaml](deploy/alfredo/templates/httproute.yaml) | `parentRefs` | The name and namespace of the Gateway that handles HTTPS. Use a Gateway that is not exposed to the internet |
| [pvc.yaml](deploy/alfredo/templates/pvc.yaml) | `storageClassName` | A StorageClass in your cluster |

The chart does not include the following, so prepare them yourself:

- A Gateway that supports the Gateway API, and a DNS record for `host`
- A namespace that allows `hostNetwork` pods. The commands below use `alfredo`
- A Secret named `alfredo-secret` with the password under the key `ALFREDO_PASSWORD`

### Deploy or upgrade

Push the image before you apply the chart. Otherwise the pod cannot start because the image does not exist.

1. Build and push the image, then read its digest. Change `linux/amd64` to match your node.

   ```bash
   docker buildx build --platform linux/amd64 --push -t <registry>/alfredo:<version> .
   docker buildx imagetools inspect <registry>/alfredo:<version> | grep -m1 Digest
   ```

2. Set `image` in `values.yaml` to `<registry>/alfredo:<version>@<digest>`.
3. Apply the chart. If you use a GitOps tool such as Argo CD, commit the change instead of running this command.

   ```bash
   helm upgrade --install alfredo deploy/alfredo --namespace alfredo
   ```

To change the controller version, update both `matterImage` in `values.yaml` and [compose.yml](compose.yml). Back up first, because you cannot go back if the new version changes the storage format.

### Operating notes

- **Back up the volume yourself.** The chart has no backup. If you lose the `alfredo-matter` volume, you have to pair every device again. Save a copy after you add or remove a device. Anyone with this copy can control your devices, so keep it secret.

  ```bash
  (umask 077; kubectl -n alfredo exec deploy/alfredo -c matter -- \
    tar -C /data --exclude=matter.lock --exclude=matter.pid -cf - certificates config ota server-1-fff1 vendors > alfredo-matter.tar)
  ```

- **Do not run two controllers on the same storage.** If you move the controller from another computer, stop it there first.
- **Use the HTTPS address only.** The pod uses the node's network, so devices on the same network can also reach `http://<node IP>:18090`. That address is not encrypted, and the web login does not persist there because `ALFREDO_SECURE_COOKIE` is `true`.

## Architecture and development

Alfredo leaves Matter communication to [matterjs-server](https://github.com/matter-js/matterjs-server), which this document calls the controller. The design and its reasons are in [docs/DESIGN.md](docs/DESIGN.md) (Korean).

```bash
go test -race ./...
```

To test against the controller as well, start all the virtual devices fresh and do not pair any of them. The test changes their pairing state.

```bash
ALFREDO_LIVE_MATTER_URL=ws://127.0.0.1:5580/ws ALFREDO_LIVE_SENSOR_URL=http://127.0.0.1:5581 go test -run TestLive ./internal/matterjs/
```

## License

[Apache License 2.0](LICENSE)
