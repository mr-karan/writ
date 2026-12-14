# Run isolation and egress

Isolate every `tofu` step on a team's `writ serve` with Linux namespaces, per-run UIDs, seccomp, cgroup v2 limits, and an egress proxy. Runs fail closed: if namespace, filesystem, or network setup fails, `tofu` doesn't start.

## Prerequisites

- **Linux host** with unused `provider_uids` >= `limits.plans` (no `/etc/passwd` entries needed) and `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL` on the service.
- **`nftables`** (or equivalent) on hosts with cloud metadata.
- **Seccomp:** Linux 4.14+ on amd64 or arm64 (elsewhere runs proceed without it, logged at startup and `--check`).
- **Cgroups:** cgroup v2, Linux 5.14+, and `writ serve` alone in a delegated cgroup (`Delegate=yes`).
- **Egress proxy (`report`/`enforce`):** `tofu` block, unit allowing `net` in `RestrictNamespaces`, and no `http://` loopback `env.s3_endpoints`.

## Set up run isolation

### 1. Reserve `provider_uids` and separate directories

Keep `tofu.plugin_cache` and `tofu.scratch_dir` outside `data`:

```hcl
data          = "/var/lib/writ"
provider_uids = "61000-61063"

tofu {
  binary       = "tofu"
  plugin_cache = "/var/lib/writ-tofu/plugins"
  scratch_dir  = "/var/lib/writ-tofu/runs"
  git          = "git" # optional; needed only for git::https:// or github.com/ modules
}
```

Restrict host files so provider UIDs can't read them: `data` (`0700`, owned by `writ`), all key/secret/token/`provider_env` files (`0600` or `0400`, owned by `writ`), and Postgres via Unix-socket peer auth or `0600` passfile. With `provider_uids`, `writ serve` marks itself non-dumpable (no same-UID `ptrace` or core dumps).

### 2. Block the instance metadata service for `provider_uids`

```nft
table inet writ {
  chain out {
    type filter hook output priority 0;
    meta skuid 61000-61063 ip daddr 169.254.169.254 drop
    meta skuid 61000-61063 ip6 daddr fd00:ec2::254 drop
  }
}
```

Writ also sets `AWS_EC2_METADATA_DISABLED=true` in every run.

### 3. Verify with `writ serve --check`

```sh
writ serve --config /etc/writ/serve --check
```

Run with the service's capabilities. A probe under the first UID in `provider_uids` (empty env) fails `--check` if it can read `data`, keys, TLS/notifier/`provider_env` files, or reach `169.254.169.254:80` or `[fd00:ec2::254]:80`.

## Configure per-step resource limits

Delegate the cgroup in systemd and size `MemoryMax` and `TasksMax` for `limits.plans + limits.applies`:

```ini
[Service]
Delegate=yes
# Leave ProtectControlGroups unset so /sys/fs/cgroup stays writable.
```

Under Nomad's exec driver, run a `root` task with `writ` as sole process (`writ serve` mounts cgroup v2 at an empty `/sys/fs/cgroup` if `/sys` is read-only; untested on live Nomad).

At startup, `writ serve` moves into child cgroup `serve`, enables `memory`, `pids`, and `cpu`, and creates `runs` capped at parent limits minus 128 PIDs and 512MiB for `writ serve`. Each step gets `runs/run-*` and ends via `cgroup.kill`. Missing cgroup v2, Linux 5.14+, delegation, controllers, or headroom logs a warning and skips cgroup limits (`run_scratch` and seccomp still apply).

| Limit | Default | When reached |
| --- | --- | --- |
| `run_memory` | `4GiB` | OOM-killed (no swap if cgroup swap accounting is on; page cache counts). |
| `run_pids` | `1024` | Fork fails (`hashicorp/random` 3.9.1 idle uses 9 threads on 16 CPUs). |
| `run_cpus` | `2` | Throttled, not killed. |
| `run_scratch` | `8GiB` | Stopped when run dir + unlinked open/mapped `/proc` files exceed limit (4KiB min/entry). |

`run_scratch` walks every 500ms (or 4x last walk) and after exit, prorating hard links and counting unlinked open/mapped files in the step's cgroup (excluding `memfd`, SysV shm, anonymous maps), stopping past `run_scratch`, 10s, 256 levels, 16MiB of `/proc/PID/maps`, or 65,536 unlinked files. Run `--check` inside the unit (`ExecStartPre` or `systemd-run --scope -p Delegate=yes`) to catch missing `MemoryMax`, low `TasksMax`, `cgroup.memory=noswap`, or shared cgroups.

## Configure egress filtering

With a `tofu` block, `egress_mode` defaults to `"report"`. Collect `unlisted` destinations (UI Network cards, API `network`, `run egress` logs), list required targets in `env.egress`, switch to `"enforce"`, and run `--check`:

```hcl
egress_mode = "enforce"

env "prod" {
  key    = "/var/lib/writ/keys/prod.key"
  egress = ["*.amazonaws.com", "registry.opentofu.org", "nomad.example.internal:80"]
}
```

List direct run targets only: cloud/provider APIs (exact names for VPC interface endpoints), S3 state endpoints, and module registries/Git hosts. Provider installs use a separate public-only proxy limited to `provider_registries` (`registry.opentofu.org`, `registry.terraform.io`).

| `egress_mode` | Listed | Unlisted | Loopback, link-local, metadata, multicast, unspecified, NAT64 |
| --- | --- | --- | --- |
| `off` | Host net | Host net | Reachable (metadata dropped by `nftables`) |
| `report` (default with `tofu`) | Allowed, logged | Allowed, logged `unlisted` | Refused |
| `enforce` | Allowed, logged | Refused before DNS | Refused |

> **Warning:** under `egress_mode = "off"`, runs share the host network (including loopback services like Postgres) and provider installs run as `writ`'s UID outside the metadata firewall. Use only for host-loopback `s3_endpoints`.

Under `report`/`enforce`, each step runs in a loopback-only netns with `NO_PROXY=127.0.0.1,localhost,::1` and three loopback listeners (256 conn cap, 10s header timeout each):

- `127.0.0.1:3128`: egress proxy (`HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`, `https_proxy`; 128 conns/run, 10m idle, 1h max; records `host:port` only).
- `127.0.0.1:3129`: loopback STS credential endpoint (`AWS_CONTAINER_CREDENTIALS_FULL_URI`).
- `127.0.0.1:3130`: HTTP state backend (`/v1/tfstate/` only, per-run rate bucket; `TF_HTTP_ADDRESS`).

**Host and IP rules:** entries are `HOST`, `*.DOMAIN` (subdomains only), or IP with optional `:PORT` (default `443`). DNS resolves on the host and dials the checked IP. NAT64 maps to embedded IPv4 (`64:ff9b::a9fe:a9fe` blocked; `64:ff9b:1::/48` private). Private IPs (RFC 1918, ULA, CGNAT) require an exact host or IP, never a wildcard.

**Always active (any mode):** `nftables` metadata drop; module source allow-list (relative paths, registries, remote HTTPS with `ref`/`depth` only; no `file://`, `~`, `oci://`, `#`, `checksum`, `sshkey`); `tofu.git` with `GIT_ALLOW_PROTOCOL=https:ssh` and no `ssh` or global config; no cloud creds in non-S3 `init`; trusted plugin cache fills from synthetic config.

## Filesystem view and seccomp

Every `tofu` step runs in fresh user, mount, PID, and IPC namespaces on read-only `tmpfs`, with `no_new_privs`, empty capability bounding set, no supplementary groups, and seccomp. All UID processes are killed before returning the UID.

| Mounted path | Access |
| --- | --- |
| Run scratch dir (`HOME`) and `/writ-tmp` (bind of `HOME` for `TMPDIR`) | read-write |
| `tofu.plugin_cache` | read-only (read-write on cache fills) |
| `tofu`, loader, shared libs, `tofu.git` (`git-remote-http`/`https`) | read-only |
| `/etc/resolv.conf`, `/etc/hosts`, `/etc/ld.so.cache`, `/etc/ssl/certs/ca-certificates.crt`, `/etc/nsswitch.conf` | read-only |
| `/dev/null`, `/dev/zero`, `/dev/random`, `/dev/urandom`, `/dev/fd`, PID-scoped `/proc` | read-only / standard |
| Saved plan for `show`/`apply` ([sealed](../concepts/glossary.md) in-memory file) | read-only |

Omitted: `/home`, `data`, `/tmp`, `/bin/sh`, `ssh`, `hg`.

Seccomp (Linux 4.14+, amd64/arm64, inherited):

| Result | System calls |
| --- | --- |
| `EPERM` | `kexec_load`, `kexec_file_load`, `init_module`, `finit_module`, `delete_module`; `mount`, `umount2`, `pivot_root`, `mount_setattr`, `open_tree`, `move_mount`, `fsopen`, `fsconfig`, `fsmount`, `fspick`, `open_by_handle_at`; `unshare`, `setns`, namespace-creating `clone`; `ptrace`, `process_vm_readv`, `process_vm_writev`, `pidfd_getfd`; `keyctl`, `add_key`, `request_key`; `bpf`, `perf_event_open`, `userfaultfd`, `io_uring_setup` |
| `ENOSYS` | `clone3` (glibc falls back to `clone`), x32 ABI |
| Killed | Foreign-architecture syscalls (e.g. i386 `int 0x80`) |

## Limits

- **Polled scratch:** a hostile step can exceed `run_scratch` between 500ms walks or hide usage via Unix-socket FDs, single-page maps of removed files, external hard links, or `inotify` timing. Use ext4/XFS project or per-user quotas on `tofu.scratch_dir` for hard caps.
- **No disk I/O cap:** `io` cgroups need stable device numbers absent on device-mapper/btrfs.
- **Additive and shared cgroups:** concurrent steps sum and share `runs` caps (before Linux 6.15, or with `pids_localevents`, shared refusals report `run_pids` only if the step hit its count). No limits in `--dev`.
- **Host-level egress only:** `*.amazonaws.com` allows any S3 bucket or AWS API accepting the creds; `CONNECT` TLS is opaque. `report` isn't a security boundary.
- **Proxy constraints:** proxy-unaware clients fail; raw IPs must be listed; host DNS; no upstream proxy; private registries blocked; `--dev` and `writ import bulk` bypass the proxy. Add VPC firewalls or `nftables` `meta skuid` for stricter rules.

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `isolation not checked: operation not permitted` | Run `--check` with `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL`, or `ExecStartPre`. |
| `/proc` mount fails under systemd | Unset `ProtectKernelTunables` on kernels < Linux 7.2. |
| `local-exec` / `external` misses `/bin/sh` | Shells are omitted; use declarative resources or static binaries. |
| `provider_uids` UID withheld | Stuck provider kept its UID; restart `writ serve` in a quiet window. |
| `egress proxy refused HOST:PORT` | Add `HOST:PORT` to `env.egress` or use `report` briefly. |
| `which provider_registries does not list` | Add registry to `provider_registries`. |
| `network is unreachable` | Client ignored `HTTPS_PROXY`. |
| SSH module fails | Use HTTPS (`git::https://...`). |
| `limits not enforced` / `not delegated` | Run `writ serve` alone with `Delegate=yes` and no `ProtectControlGroups`. |
| `stopped at a limit` | Raise `run_memory`/`run_pids`/`run_scratch`, or split the stack. |

## Next steps

[AWS credentials](aws-credentials.md) · [Secrets and the mask](secrets.md) · [Deploy](deploy.md) · [Server config](config.md)
