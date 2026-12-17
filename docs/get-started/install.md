# Install

Releases ship static Linux and macOS (`amd64`, `arm64`) binaries, a multi-arch `writ serve` image, `install.sh`, `SHA256SUMS`, and its minisign signature (no Windows build).

| Method | Best for |
| --- | --- |
| [The install script](#the-install-script) | Local CLI |
| [The container image](#the-container-image) | Team server and CI |
| [Nix](#nix) | Nix users |
| [Build from source](#build-from-source) | Contributors |

Team `writ serve` requires Linux, while `writ serve --dev` also runs on macOS without Linux isolation. macOS binaries are cross-built (`arm64` tested 2026-12-12; `amd64` untested) and unnotarized, so install with `curl` or `install.sh` to avoid quarantine.

## The install script

Verifies the minisign signature and SHA-256, checks `writ version`, and installs `~/.local/bin/writ` without `sudo`. Needs `curl` and [`minisign`](https://jedisct1.github.io/minisign/) (`brew install minisign`, `apt install curl minisign`, `dnf install minisign`, or `nix profile install nixpkgs#minisign`).

```sh
curl -fsSL https://writ.mrkaran.dev/install.sh | sh
# Pin a version or directory (see install.sh flags in cli/commands.md):
curl -fsSL https://writ.mrkaran.dev/install.sh | sh -s -- --version v0.2.4 --dir /opt/writ/bin
```

See [install.sh flags](../cli/commands.md#installsh-flags) for `--version`, `--dir`, and `--from`. To verify a download manually against [`release/minisign.pub`](../../release/minisign.pub) (key ID `D2D9A37AF1098999`; use `shasum -a 256` on macOS):

```sh
minisign -Vm SHA256SUMS -P RWSZiQnxeqPZ0uwAJ6eSbsg1B0acHb5UvdJMfAWvUM+dya+188xWcOHf
sha256sum -c --ignore-missing SHA256SUMS
```

## The container image

`ghcr.io/mr-karan/writ:0.2.4` (`amd64`, `arm64`) includes `writ`, OpenTofu 1.13.9 (`/bin/tofu`), CA certs, tzdata, and user `writ` (UID 65532), with no shell, `git`, or `latest` tag.

```sh
podman pull ghcr.io/mr-karan/writ:0.2.4
nix build .#image && podman load -i result   # local Nix build
```

It defaults to `writ serve --config /etc/writ/serve` in `/var/lib/writ` ([Run in a container](../server/deploy.md#run-in-a-container)). To run `--dev`:

```sh
podman run --rm --network host ghcr.io/mr-karan/writ:0.2.4 serve --dev
```

```
$ curl -sS http://127.0.0.1:7340/healthz
{"format":"writ.health/v0","ok":true,"database":true,"issuers":[],"diagnostics":[]}
```

Rootless Podman, 2026-12-12. If your runtime blocks namespaces (such as Docker's default seccomp), `diagnostics` warns that `--dev` runs without isolation ([Quick start](quick-start.md#2-start-the-dev-control-plane)). Without `git`, the image can't read local `--dev` repos or clone `git::https://` modules, though team servers fetch GitHub and GitLab over HTTPS without `git`.

## Nix

Supports `x86_64-linux`, `aarch64-linux`, and `aarch64-darwin` (use the release binary on Intel Macs) and bundles `gitMinimal` as a fallback.

```sh
nix run github:mr-karan/writ -- version
nix profile install github:mr-karan/writ
```

In a flake, use `inputs.writ.url = "github:mr-karan/writ"` with `writ.packages.${system}.writ` or `writ.overlays.default`.

## Build from source

Requires Go 1.27.3+ and [`just`](https://github.com/casey/just). `just build` writes a static (`CGO_ENABLED=0`) binary to `bin/writ`, or run `go install github.com/mr-karan/writ/cmd/writ@COMMIT`.

```sh
just build
export PATH="$PWD/bin:$PATH"
writ version
```

## Git

`git` on `PATH` is only needed for local worktrees (`writ serve --dev`, `writ repo add .`, `writ plan --remote`) or `tofu.git` with remote `git::https://` modules. Only the Nix package bundles `git`; without it, local repo commands exit with `writ: git is not installed`.

## Troubleshooting

| Problem | Fix |
| --- | --- |
| `minisign is not installed` | Install `minisign` ([The install script](#the-install-script)) and rerun. |
| `writ: command not found` | Add `~/.local/bin` to `PATH`. |
| `writ repo add .` fails in container | Image omits `git`; use the binary or Nix for local `--dev` repos. |
| Permission denied on port 443 | Runs as UID 65532; listen above 1024 behind a TLS proxy. |

## Next steps

- [Quick start](quick-start.md)
- [Use the CLI](../cli/using-the-cli.md)
- [Deploy a server](../server/deploy.md)
