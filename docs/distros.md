# Distribution notes (Arch / CachyOS / Omarchy)

Kytkin's primary documented host for the slave is the Arch family. The master
only needs systemd and a network; it runs on any Linux with Go or a prebuilt
binary. This page lists what differs between Arch, CachyOS and Omarchy.

## Packages

```sh
sudo pacman -S --needed docker docker-compose ethtool cryptsetup
sudo systemctl enable --now docker
# optional: inspect Docker as a normal user
sudo usermod -aG docker "$USER"    # re-login or reboot to take effect
```

`sudo scripts/doctor.sh` reports missing commands and Docker permissions.
`scripts/install-slave.sh` and `install-wolf.sh` write
`/etc/modules-load.d/kytkin.conf` for `uinput` and `uhid`; the udev rules are
installed to `/etc/udev/rules.d/70-kytkin.rules` and `85-wolf.rules`.

## Desktop session stop/start

Kytkin's slave runs as root and calls `loginctl` and the configured commands.
There is no universal desktop manager command; choose per installation:

### Omarchy (greetd + Hyprland/Wayland)

```sh
sudo scripts/install-wolf.sh --greetd
```

This installs `/usr/local/sbin/kytkin-stop-desktop` (stops `greetd` and
terminates Wayland/X11 sessions). In `/etc/kytkin/slave.env`:

```sh
KYTKIN_DESKTOP_STOP_CMD=/usr/local/sbin/kytkin-stop-desktop
KYTKIN_DESKTOP_START_CMD=systemctl start greetd
```

### CachyOS with GDM, SDDM or LightDM

Install `/usr/local/sbin/kytkin-stop-desktop` yourself or set explicit commands.
Examples (use the one for your display manager):

```sh
# GDM
KYTKIN_DESKTOP_STOP_CMD=systemctl stop gdm
KYTKIN_DESKTOP_START_CMD=systemctl start gdm
# SDDM
KYTKIN_DESKTOP_STOP_CMD=systemctl stop sddm
KYTKIN_DESKTOP_START_CMD=systemctl start sddm
# LightDM
KYTKIN_DESKTOP_STOP_CMD=systemctl stop lightdm
KYTKIN_DESKTOP_START_CMD=systemctl start lightdm
```

After the display manager stops, make sure the user session actually exits
(`loginctl list-sessions`, `loginctl terminate-session`). A custom script should
stop the display manager and terminate `wayland`/`x11` sessions, then sleep
briefly, like `deploy/scripts/kytkin-stop-desktop-greetd.sh`.

## Boot image and TPM unlock

Both Omarchy and CachyOS commonly use `mkinitcpio`, but CachyOS installs may be
configured for dracut and may use systemd-boot, GRUB or Limine.

`scripts/enable-tpm-unlock.sh` detects the available tool:

- Omarchy: writes `/etc/mkinitcpio.conf.d/99-kytkin-tpm.conf` and runs
  `omarchy-boot-rebuild`
- Arch/CachyOS mkinitcpio: writes the same drop-in and runs `mkinitcpio -P`
- dracut: writes `/etc/dracut.conf.d/99-kytkin-tpm.conf` and runs
  `dracut --force --regenerate-all`

Enroll tokens first with `sudo scripts/tpm-enroll.sh --apply` (PCR 7). Secure
Boot state and firmware updates can change PCR measurements; the LUKS
passphrase stays enrolled as fallback. If TPM unlock breaks, remove the drop-in:

```sh
sudo scripts/enable-tpm-unlock.sh --remove
```

Wake-on-LAN from **suspend** does not use the boot image and works without TPM
unlock. Wake from **poweroff** needs TPM2 (or a keyfile/network unlock) to get
past LUKS.

## Wake-on-LAN

Interface names vary (`enp4s0`, `eno1`, `enp*`). Do not hardcode a name in the
repository; let the script detect the default route interface or pass
`--iface`:

```sh
sudo scripts/enable-wol.sh
sudo scripts/enable-wol.sh --iface enp4s0
```

It installs `kytkin-wol@<iface>.service` from
`deploy/systemd/kytkin-wol@.service` (uses `/usr/bin/ethtool`) and prints the
MAC for `/etc/kytkin/master.env`. Set `KYTKIN_WOL_TARGET` to the subnet directed
broadcast (for example `192.168.1.255:9`), because the server may have Docker
bridges and multiple interfaces. Also enable Wake-on-LAN/ErP settings in
BIOS/UEFI.

## Steam library paths

Steam on Arch is usually at one of:

- `~/.local/share/Steam/steamapps` (native Steam)
- `~/.steam/steam/steamapps` (older/symlinked layouts)
- Flatpak: `~/.var/app/com.valvesoftware.Steam/.local/share/Steam/steamapps`

`scripts/wolf-configure-steam.sh` reads `WOLF_STEAM_LIBRARY` from
`/etc/kytkin/wolf.env` or takes `--steam-library PATH`, mounts `steamapps` at
`/home/retro/.local/share/Steam/steamapps`, mounts the host library root at the
same absolute path (so `libraryfolders.vdf` paths resolve), and shares the
host `config/` and `userdata/` so the container uses the same Steam account and
installed games. It also mounts the bar-less `/etc/wolf/sway-steam.conf` as
`/cfg/sway/config` and runs Steam with `RUN_SWAY=true`. The container runs as
uid/gid `1000:1000`. Do not mount under `/home/retro/.steam/steam`: the current
Fedora Steam image exits during init if it sees a real legacy `~/.steam/steam`
folder.

## GPU / render node

Arch/CachyOS AMD and Intel GPUs use Mesa; the default render node is
`/dev/dri/renderD128`. Multi-GPU hosts should set `WOLF_RENDER_NODE` in
`/etc/kytkin/wolf.env`. On AMD RDNA4/RX 9000 series, Wolf's embedded
GStreamer/VA-API pipeline was verified with `WOLF_RENDER_NODE=/dev/dri/renderD128`.
NVIDIA hosts require the NVIDIA Container Toolkit and may need `--gpus` style
configuration; Gamescope has known issues on some NVIDIA driver versions.

## Optional compatibility notes

CachyOS may ship different kernel/initramfs defaults than Omarchy, but the
scripts only rely on standard systemd, udev, Docker and (for TPM) mkinitcpio or
dracut. Fedora/Debian are not the primary target but the Go binaries and
Docker/Wolf parts are distribution-agnostic; adapt package names, display
manager commands and initramfs steps accordingly.
