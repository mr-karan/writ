# Install

Install `writ` with the verified install script, the container image, Nix, or from source.

Releases include static binaries for Linux and macOS (`amd64` and `arm64`), a multi-arch `writ serve` container image, an install script, `SHA256SUMS`, and its minisign signature. There is no Windows build.

| Method | Best for |
| --- | --- |
| [The install script](#the-install-script) | Local CLI on a laptop |
| [The container image](#the-container-image) | Team `writ serve` and CI jobs |
| [Nix](#nix) | Nix users |
| [Build from source](#build-from-source) | Contributors |

**Limits.** macOS binaries are cross-built on Linux. The [quick start](quick-start.md) ran to an apply with the default data directory on macOS `arm64` on 2026-12-12; macOS `amd64` hasn't been tested. On macOS, `writ serve --dev` runs OpenTofu without Linux isolation, and a team `writ serve` needs Linux. The `arm64` binary carries Go's ad hoc signature; `amd64` has none. Neither is notarized, so browser downloads trigger macOS quarantine (downloading with `curl` or the install script doesn't).

## The install script

The script downloads the binary for your OS and architecture, `SHA256SUMS`, and `SHA256SUMS.minisig`. It checks the minisign signature against the embedded release key and the binary's SHA-256, runs `writ version` to confirm the version, and installs `~/.local/bin/writ` atomically without `sudo`.

### Before you begin

The script needs `curl` and [`minisign`](https://jedisct1.github.io/minisign/). Without `minisign`, the script stops before downloading anything, because a checksum alone doesn't prove the Writ release key signed the file:

| OS / Manager | Command |
| --- | --- |
| macOS | `brew install minisign` |
| Debian, Ubuntu | `sudo apt install curl minisign` |
| Fedora | `sudo dnf install minisign` |
| Nix | `nix profile install nixpkgs#minisign` |

### Run it

```sh
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
```

It installs the latest release. To pin one, pass `--version`, such as `sh -s -- --version v0.2.0`. To read the script first, download it and run `sh install.sh`. A successful run ends with:

```
installed writ v0.1.38 to /root/.local/bin/writ (SHA-256 checked, signature checked)
/root/.local/bin is not on your PATH; add it: export PATH="/root/.local/bin:$PATH"
```

Real run in an Ubuntu 24.04 container, 2026-12-11. The second line appears only when `~/.local/bin` isn't on `PATH`. Without `minisign` it installs nothing and prints how to install it. If the checksum fails, it installs nothing and prints both hashes.

Flags such as `--version`, `--dir`, and `--from`, and the script's safety rules, are in [install.sh flags](../cli/commands.md#installsh-flags).

Pass flags through a pipe with `sh -s --`:

```sh
curl -fsSL https://writ.mrkaran.dev/install.sh | sh -s -- --dir /opt/writ/bin
```

### Check a download by hand

Verify `SHA256SUMS` against the release public key from this page (or [`release/minisign.pub`](../../release/minisign.pub), key ID `D2D9A37AF1098999`), not the copy shipped alongside the download:

```sh
minisign -Vm SHA256SUMS -P RWSZiQnxeqPZ0uwAJ6eSbsg1B0acHb5UvdJMfAWvUM+dya+188xWcOHf
sha256sum -c --ignore-missing SHA256SUMS
```

On macOS, replace `sha256sum` with `shasum -a 256`.

## The container image

`ghcr.io/mr-karan/writ:0.2.0` is a multi-architecture (`amd64`, `arm64`) image containing `writ`, OpenTofu 1.13.9 at `/bin/tofu`, CA certificates, tzdata, and user `writ` (UID 65532). It has no shell and no `git`. Each release tags the image with its version without the leading `v`, and there is no `latest` tag.

```sh
podman pull ghcr.io/mr-karan/writ:0.2.0
```

To build and load the image locally with Nix:

```sh
nix build .#image && podman load -i result
```

The container runs `writ serve --config /etc/writ/serve` in `/var/lib/writ`. To run it as a team server, see [Run in a container](../server/deploy.md#run-in-a-container). Dev mode runs on the host network:

```sh
podman run --rm --network host ghcr.io/mr-karan/writ:0.2.0 serve --dev
```

```
$ curl -sS http://127.0.0.1:7340/healthz
{"format":"writ.health/v0","ok":true,"database":true,"issuers":[],"diagnostics":[]}
```

Where the container runtime blocks Linux namespaces, as Docker's default seccomp profile does, `diagnostics` carries a warning that `--dev` runs OpenTofu without isolation ([Quick start](quick-start.md#2-start-the-dev-control-plane)). Without `git`, the image can't read local repositories under `--dev` or clone `git::https://` modules. Team servers fetch GitHub and GitLab repositories over HTTPS and need no `git`.

## Nix

Run the CLI without adding it to your profile.

```sh
nix run github:mr-karan/writ -- version
```

Install it into your profile to run `writ` directly.

```sh
nix profile install github:mr-karan/writ
```

The flake supports `x86_64-linux`, `aarch64-linux`, and `aarch64-darwin`. Use the release binary on Intel Macs. The package ships a static Writ binary and adds `gitMinimal` as a fallback when your `PATH` has no `git`.

In your own flake, add `inputs.writ.url = "github:mr-karan/writ";` and use `writ.packages.${system}.writ`. To use `pkgs.writ`, add `writ.overlays.default` to your nixpkgs overlays.

## Build from source

Requirements: Go 1.27.3+ (matching `go.mod`) and [`just`](https://github.com/casey/just).

```sh
just build
export PATH="$PWD/bin:$PATH"
writ version
```

`just build` compiles a static binary (`CGO_ENABLED=0`) to `bin/writ`. `go install github.com/mr-karan/writ/cmd/writ@COMMIT` also works and embeds the Go module version.

## Git

`git` on `PATH` is required only for:

- `writ serve --dev` reading local Git repositories,
- `writ repo add .` finding the local work tree,
- `writ plan --remote` reading the current commit from a clean work tree (a CI job can plan without a checkout), and
- `tofu.git` on a team server if stacks clone remote `git::https://` modules.

Neither the install script nor the container image bundles `git`; the Nix package does. Without `git`, `writ repo add .` exits with:

```
writ: git is not installed: writ reads local Git repositories with the git binary, and none is on PATH; install git, such as apt install git, dnf install git, brew install git, or nix profile install nixpkgs#gitMinimal
```

Output of a real run, 2026-11-10.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `install.sh: minisign is not installed` | Install `minisign` ([Before you begin](#before-you-begin)) and rerun the script. |
| `writ: command not found` | Add `~/.local/bin` to `PATH`. |
| `writ repo add .` fails in the container image | The image has no `git`. Use the release binary or the Nix package for local repositories under `--dev`. |
| Container exits with permission denied on port 443 | It runs as UID 65532. Listen above port 1024 and terminate TLS at a reverse proxy. |

## Next steps

- [Quick start](quick-start.md): run `writ serve --dev` and apply your first stack.
- [Use the CLI](../cli/using-the-cli.md): sign in and run everyday commands.
- [Deploy a server](../server/deploy.md): run a team server with Postgres.
