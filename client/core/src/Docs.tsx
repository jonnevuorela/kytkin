export function Docs() {
  return (
    <div className="kt-docs">
      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Kytkin at a glance</h2>
        <p className="kt-copy">
          Kytkin is a lightweight power and service controller for a LAN machine. The <strong>Hub</strong> is the web
          API and dashboard. One <strong>Node</strong> runs on the managed machine, reports its state and executes
          power and Docker Compose commands. Services are ordinary Compose projects. Kytkin adds metadata, monitoring,
          host hooks and sleep inhibition around them.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Installing</h2>
        <p className="kt-copy">
          Installers are downloaded from the latest GitHub release and verify release checksums.
        </p>
        <p className="kt-copy">Hub on the server. Choose the listen address that fits your network.</p>
        <pre className="kt-code kt-docs__code">{`# Tailscale
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \\
  | sudo bash -s -- --listen-addr "$(tailscale ip -4):8788"

# LAN, all interfaces
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \\
  | sudo bash -s -- --listen-addr 0.0.0.0:8788

# Localhost only, behind a reverse proxy or Tailscale Serve
curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-hub.sh \\
  | sudo bash -s -- --listen-addr 127.0.0.1:8788`}</pre>
        <p className="kt-copy">
          The Hub installer prints a ready Node command with the real Hub URL and token.
        </p>
        <pre className="kt-code kt-docs__code">{`curl -fsSL https://github.com/jonnevuorela/kytkin/releases/latest/download/install-node.sh \\
  | sudo bash -s -- --hub-url http://<HUB-ADDRESS>:8788 --token <TOKEN>`}</pre>
        <p className="kt-copy">
          Placeholder values in angle brackets are rejected. Uninstall uses the same pattern with
          <code>uninstall-hub.sh</code> and <code>uninstall-node.sh</code>.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Updates</h2>
        <p className="kt-copy">
          The Hub checks GitHub releases periodically and the web panel shows a banner when a newer version exists.
          The banner lists whether the Hub, the Node or both need an update and provides copyable update commands.
          Updates are never installed automatically. Set <code>KYTKIN_UPDATE_CHECK=false</code> to disable checks.
          The Decky plugin checks for its own updates, downloads the release ZIP and opens the Decky Loader install prompt.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Clients</h2>
        <p className="kt-copy">
          The Hub hosts the web panel at the Hub URL. Open it in a desktop or mobile browser or install
          it as a PWA. The optional Decky plugin adds power controls, service start/stop/restart and a
          Moonlight shortcut button to Steam Deck Game Mode. Install it from the
          <code>kytkin-decky-v&lt;version&gt;.zip</code> release asset using Decky Loader.
          Future plugin updates can be installed from the plugin's update row.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Power</h2>
        <ul className="kt-docs__list">
          <li>
            <strong>Wake</strong> sends a Wake-on-LAN packet from the Hub. The Node reports its primary MAC on
            check-in and the Hub stores it. <code>KYTKIN_NODE_MAC</code> on the Hub overrides it and
            <code>KYTKIN_WOL_TARGET</code> sets the broadcast target.
          </li>
          <li>
            <strong>Sleep, Restart and Power off</strong> are sent to the Node as commands. On Omarchy the Node uses
            <code>omarchy-system</code> in the active desktop session. Elsewhere it falls back to
            <code>systemctl</code>. Explicit command overrides are available in <code>node.env</code>.
          </li>
          <li>
            A lost Node heartbeat marks the machine <strong>Sleep</strong> after a suspend request, otherwise
            <strong>Offline</strong>. A Node check-in brings it back to <strong>Online</strong>.
          </li>
        </ul>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Services and Store</h2>
        <p className="kt-copy">
          <strong>Stream</strong> and <strong>LLM</strong> are shipped as optional service packages and start
          disabled. Enabling a service starts its Compose project and remembers that choice across reboots. Stopping
          it disables auto-start. The Node reconciles enabled services and restarts them when they stop.
        </p>
        <p className="kt-copy">
          The Store lists the service packages bundled with Kytkin. Installing a Store entry copies it to
          <code>/etc/kytkin/services/&lt;name&gt;</code> in the disabled state. New Store entries are added by
          forking the Kytkin repository, adding a service package under <code>services/</code> and opening a pull
          request. Secrets and machine-specific paths never belong in a service package. Put them in the visual
          editor or <code>.env</code> on the Node.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Stream and Epic Games</h2>
        <p className="kt-copy">
          Open the Epic Games app in Wolf, then press <strong>Epic login link</strong> on the Stream card in the web
          panel. Sign in with the opened link, copy the address bar URL from the expected connection error page, paste
          it into the callback field and press <strong>Complete login</strong>. Use <strong>Kill Wolf apps</strong> if a
          Wolf app or game is left running.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Editing services</h2>
        <p className="kt-copy">
          The service editor is a form-based Compose builder. Choose a service and edit its image, restart policy,
          ports, volumes, devices, environment and command without typing YAML. The <strong>Environment</strong>
          tab edits the adjacent <code>.env</code> file used for Compose variable substitution. Every save is
          validated with <code>docker compose config</code> before it replaces the current files. A failed
          validation leaves the old files untouched and the previous version is kept as a <code>.bak</code> copy.
        </p>
        <p className="kt-copy">
          Fields the form does not show, such as labels or depends_on, are preserved when the Compose file is
          rewritten. Compose files have full access to the host through Docker, so only install or edit trusted
          services.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Sleep inhibition</h2>
        <p className="kt-copy">
          While an enabled service is active, the Node holds a logind sleep/idle inhibitor and asks the desktop
          session for a ScreenSaver inhibitor. On Omarchy this keeps the idle/lock cycle and suspend away while a
          stream is active. The <strong>Overview</strong> tab shows why Kytkin is keeping the machine awake. The
          policy comes from <code>x-kytkin.inhibit</code>.
        </p>
        <ul className="kt-docs__list">
          <li>
            <code>while-running</code> (default): inhibit while the service has running containers.
          </li>
          <li>
            <code>activity</code>: run <code>host/activity</code> (or <code>inhibitCheck</code>) and inhibit only
            when it exits 0. Stream uses this so the always-on Wolf server does not block sleep.
          </li>
          <li>
            <code>false</code>: never inhibit.
          </li>
        </ul>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Building a service</h2>
        <p className="kt-copy">A service is a directory with a Compose file and Kytkin metadata:</p>
        <pre className="kt-code kt-docs__code">{`services/my-service/
  compose.yaml
  .env.defaults        # optional default values
  icon.svg             # optional
  host/install         # optional setup hook, runs before start
  host/uninstall       # optional cleanup hook
  host/activity        # optional command for inhibit: activity

# compose.yaml
x-kytkin:
  apiVersion: kytkin/v1
  title: My service
  description: What it does
  icon: icon.svg
  version: 0.1.0
  inhibit: while-running
  inputs:
    - key: APP_PORT
      label: Host port
      default: "8080"
  requires:
    - command:docker

services:
  app:
    image: example/app:1.2.3
    restart: unless-stopped
    ports:
      - "\${APP_PORT:-8080}:8080"`}</pre>
        <p className="kt-copy">
          Host hooks run as root with the service directory as their working directory and the values from
          <code>.env</code> in their environment. <code>host/install</code> must be idempotent. Kytkin runs it
          before start, restart and save. A hook failure is reported on the service card. Keep hooks limited to
          what Compose cannot do, such as udev rules or generating a config file.
        </p>
        <p className="kt-copy">
          To add a service to the Store, fork the Kytkin repository, add the directory under <code>services/</code>,
          make sure <code>docker compose config</code> succeeds and open a pull request. There is no remote
          registry URL install. The official Store is the reviewed <code>services/</code> tree shipped with a
          Kytkin release.
        </p>
      </section>

      <section className="kt-panel kt-docs__section">
        <h2 className="kt-h2">Networking</h2>
        <p className="kt-copy">
          Kytkin does not require Tailscale or any overlay network. The Node connects outbound to a configurable
          Hub URL, so only the Hub needs to be reachable from clients. A typical setup is LAN HTTP or HTTPS behind
          a reverse proxy. WireGuard, Tailscale and other private networks work the same way. Keep the Hub off the
          public internet unless it is behind TLS and access control, and protect the bearer token.
        </p>
        <p className="kt-copy">
          Use <code>KYTKIN_LISTEN_ADDR</code> on the Hub to choose the bind address. For example
          <code>127.0.0.1:8788</code> behind a reverse proxy or <code>0.0.0.0:8788</code> on a trusted LAN.
          Streaming traffic (Moonlight/Wolf) connects directly to the managed machine and is independent of the
          Hub connection.
        </p>
      </section>
    </div>
  );
}
