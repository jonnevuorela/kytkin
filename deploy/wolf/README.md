# Wolf container

This directory defines the headless streaming host for the gaming machine. The
container layout follows the Games on Whales quickstart.

## Before the first start

1. Install the Wolf udev rules from the upstream repository:

   ```sh
   sudo curl -fsSL https://raw.githubusercontent.com/games-on-whales/wolf/stable/85-wolf.rules \
     -o /etc/udev/rules.d/85-wolf.rules
   sudo udevadm control --reload-rules
   sudo udevadm trigger
   ```

2. Verify the host has the devices Wolf needs:

   ```sh
   ls -l /dev/dri/renderD128 /dev/uinput /dev/uhid
   ```

3. Copy `wolf.env.example` to `wolf.env` and set the container tag, render node
   and Steam library path for this machine. `wolf.env` is not committed.

4. Start the container:

   ```sh
   docker compose --env-file wolf.env up -d
   ```

5. Pair Moonlight with the machine. Wolf logs a URL for entering the PIN.
   The default ports are 47984/tcp, 47989/tcp, 47999/udp, 48010/tcp,
   48100/udp and 48200/udp. Do not expose them to the public internet; use
   Tailscale for remote access.

## Steam library

The compose file bind-mounts the existing Steam library at the same path in the
container. Configure the Steam app in the Wolf UI with the same mount so games
use the host library instead of copying it. Adjust `WOLF_STEAM_LIBRARY` to the
real path; nothing in the repository assumes a specific host layout.

## GPU notes

The RX 9070 XT (RDNA4, Navi 48) uses the `amdgpu` driver and Mesa RADV inside
the container. Before locking a Wolf image tag:

- Start the container and check that Vulkan enumerates the GPU inside it.
- Check `vainfo` for VA-API encoding support in the chosen image.
- Verify Moonlight starts a session with the monitors disconnected or idle.

The default render node is `/dev/dri/renderD128`. Multi-GPU hosts must set
`WOLF_RENDER_NODE` explicitly.
