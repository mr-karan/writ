# Run isolation and egress

Isolate every `tofu` step on a team's `writ serve` from its OS user, keys, database, and host identity, bound each step's memory, PIDs, CPU, and scratch usage, and optionally restrict outbound network traffic through Writ's egress proxy.

## Before you begin

- A Linux host. Namespaces and `provider_uids` require Linux.
- An unused numeric UID range at least as large as `limits.plans` (for example `61000-61063`). It needs no `/etc/passwd` entries.
- `CAP_SETUID`, `CAP_SETGID`, and `CAP_KILL` on the `writ serve` service. The [NixOS module](deploy.md#run-on-nixos) sets them.
- `nftables` (or an equivalent firewall) on hosts with a cloud metadata service.
- For Writ's seccomp filter: Linux 4.14+ on amd64 or arm64. Elsewhere runs proceed without it, and `writ serve --check` and the startup log say so.
- For per-step memory, PID, and CPU limits: cgroup v2, Linux 5.14+, and `writ serve` alone in a delegated cgroup (`Delegate=yes`).
- For `egress_mode` `report` (the default with a `tofu` block) or `enforce`: a `tofu` block, a unit that allows network namespaces (`RestrictNamespaces` must include `net`), and no `http://` loopback URLs in `env.s3_endpoints`. `writ serve --check` fails if the unit refuses network namespaces.

> **Warning:** runs fail closed. If Writ can't build a step's namespaces, filesystem view, or network namespace, the step fails with the reason and `tofu` doesn't run.

## Set up run isolation

### 1. Reserve `provider_uids` and separate directories

Set `provider_uids` and keep `tofu.plugin_cache` and `tofu.scratch_dir` outside `data`:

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

Lock down host files so no provider UID can read them:

| Path | Mode |
| --- | --- |
| `data` (`/var/lib/writ`) | `0700`, owned by `writ` |
| State keys (`keys/*.key`), TLS private key, OIDC client secrets, forge read tokens, webhook secrets, notifier secrets, `provider_env` files | `0600` or `0400`, owned by `writ` |
| Postgres | Unix-socket peer auth or a `0600` passfile |

With `provider_uids` set, `writ serve` marks itself non-dumpable at startup so no same-UID process can trace it or read its memory, and crashes write no core dump (only the Go traceback on stderr).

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

The [NixOS module](deploy.md#run-on-nixos) installs this rule when `providerUids` is set. Writ also sets `AWS_EC2_METADATA_DISABLED=true` in every run.

### 3. Verify isolation with `writ serve --check`

Run `--check` with the service's capabilities:

```sh
writ serve --config /etc/writ/serve --check
```

`--check` starts a probe under the first UID in `provider_uids` with an empty environment. It fails if the probe can read `data`, state keys, TLS keys, notifier files, or `provider_env` files, or connect to `169.254.169.254:80` or `[fd00:ec2::254]:80`:

```
isolation: uid 61000 cannot read data, /var/lib/writ: ok
isolation: uid 61000 cannot read the state key of env prod, /var/lib/writ/keys/prod.key: ok
isolation: uid 61000 cannot reach 169.254.169.254:80: not checked: writ cannot reach it either, so this host has no metadata service there to protect
```

Excerpt of a real run, 2026-11-16. On EC2 with the `nftables` rule loaded, both metadata checks report `ok`.

## Configure per-step resource limits

1. Under systemd, delegate the cgroup:

   ```ini
   [Service]
   Delegate=yes
   # Leave ProtectControlGroups unset so /sys/fs/cgroup stays writable.
   ```

   Under Nomad's exec driver, run the task as `root` with `writ` as the task command so it is the only process in the task cgroup (a root task gets Nomad's legacy capability set including `CAP_SYS_ADMIN`; if Nomad mounts read-only `/sys` without cgroupfs, `writ serve` mounts cgroup v2 at an empty `/sys/fs/cgroup`; not yet verified under a live Nomad agent).

2. Set the unit's `MemoryMax` and `TasksMax` for the worst case of `limits.plans + limits.applies`, because limits are per step and add up.
3. Run `writ serve --check` inside the target unit (`ExecStartPre`, or `systemd-run --scope -p Delegate=yes`):

   ```
   limits: each OpenTofu step runs in a cgroup of its own under /sys/fs/cgroup/user.slice/user-1000.slice/user@1000.service/app.slice/run-p595929-i597350.scope/runs: memory 2GiB with no swap, 512 processes and threads, 2 CPUs
   limits: writ measures each run's directory, and stops a step past 4GiB
   seccomp: each OpenTofu process runs under writ's seccomp filter
   ```

   Outputs of `writ serve --check`, 2026-11-20, with `run_memory = "2GiB"`, `run_pids = 512`, `run_cpus = 2`, `run_scratch = "4GiB"`. Where the kernel keeps no cgroup swap account (such as `cgroup.memory=noswap`), `--check` and the start log warn that a step may swap past `run_memory`.

`--check` prints sizing and delegation issues under `warning[usage]`:

| Cause | Warning starts with | Fix |
| --- | --- | --- |
| Unit sets no `MemoryMax` | `limits.run_memory, 2GiB, times 12 plans and applies at once is 24GiB, and writ's cgroup sets no memory.max` | Set the unit's `MemoryMax`. |
| `TasksMax` too low | `limits.run_pids, 512, times 12 plans and applies at once is 6144, more than the 1920 processes and threads that writ's cgroup leaves every step together` | Raise `TasksMax`, or lower `limits.run_pids`, `plans`, or `applies`. |
| Other processes share the cgroup | `limits not enforced: writ's cgroup ... holds processes other than writ serve` | Run `writ serve` alone in its cgroup (`Delegate=yes` or a dedicated Nomad task). |

## Configure egress filtering

With a `tofu` block, `egress_mode` defaults to `"report"`: each run gets its own network namespace, and the egress proxy lets every public and private destination through and records it. Loopback, link-local, and metadata addresses are refused, and provider installs reach only `provider_registries`.

> **Warning:** under `egress_mode = "off"`, runs and provider installs share the host's network. Commit code can reach anything the host reaches. Set it only for a stack that must reach a host loopback service, such as an `http://` loopback `s3_endpoints` entry.

1. Leave `egress_mode` at `"report"` (or set it) and restart `writ serve` to observe real traffic before enforcing.
2. Run normal plans, applies, and drift checks for a few days, and collect `unlisted` destinations from UI Network cards, API `network`, or `run egress` logs.
3. Add narrow host and port entries to each `env.egress` and switch to `egress_mode = "enforce"`:

   ```hcl
   egress_mode = "enforce"

   env "prod" {
     key    = "/var/lib/writ/keys/prod.key"
     egress = ["*.amazonaws.com", "registry.opentofu.org", "nomad.example.internal:80"]
   }
   ```

   List only what the run contacts directly (provider downloads use a separate install proxy limited to `provider_registries`):
   - cloud and provider APIs (`*.amazonaws.com`, exact names and ports for internal APIs, exact names for AWS VPC interface endpoints resolving to private IPs);
   - S3 state endpoints for `backend "s3"` stacks;
   - remote module registries (`registry.opentofu.org`), module download hosts, and Git hosts.

4. Verify with `writ serve --check` and restart `writ serve`:

   ```
   egress: enforce; each OpenTofu run reaches the network only through writ's egress proxy, which refuses a destination its env's egress does not list
   egress: env prod allows *.amazonaws.com, registry.opentofu.org, nomad.example.internal:80
   egress: providers install only from registry.opentofu.org, registry.terraform.io
   ```

A refused destination fails the step:

```
error: writ's egress proxy refused 192.0.2.11:8080 (an IP address the list does not have); env prod's egress is [192.0.2.10:8080], under egress_mode enforce: add what the stack needs to the env's egress list
```

## How it works

### Filesystem view and namespaces

Every `tofu` step (`init`, `plan`, `show`, `apply`, plugin cache fill) runs in fresh user, mount, PID, and IPC namespaces, pivoted onto a read-only `tmpfs`, with `no_new_privs`, an empty capability bounding set, no supplementary groups, and Writ's seccomp filter:

| Mounted path | Access |
| --- | --- |
| Run scratch directory (stack files and `HOME`) | read-write |
| `/writ-tmp` (bind of the run's `HOME`, set as `TMPDIR` for short Unix socket paths) | read-write |
| `tofu.plugin_cache` | read-only during runs; read-write only during cache fills |
| `tofu` binary, dynamic loader, shared libraries, and `tofu.git` with `git-remote-http`/`https` if configured | read-only |
| `/etc/resolv.conf`, `/etc/hosts`, `/etc/ld.so.cache`, `/etc/ssl/certs/ca-certificates.crt`, minimal `/etc/nsswitch.conf` | read-only |
| `/dev/null`, `/dev/zero`, `/dev/random`, `/dev/urandom`, `/dev/fd`, PID-scoped `/proc` | standard, read-only |
| Saved plan for `show` and `apply` (a [sealed](../concepts/glossary.md) in-memory file) | read-only |

- The view has no `/home`, `data`, `/tmp`, `/bin/sh`, `ssh`, or `hg`.
- System V IPC objects end with the step's IPC namespace. Writ kills every process owned by the run's UID before returning the UID to the pool.

### System calls a run can't make

Before execing `tofu`, Writ installs a seccomp filter (Linux 4.14+ on amd64 or arm64) that every process in the run inherits, blocking kernel attack surface and nested user namespaces:

| Result | System calls |
| --- | --- |
| `EPERM` | `kexec_load`, `kexec_file_load`, `init_module`, `finit_module`, `delete_module`; `mount`, `umount2`, `pivot_root`, `mount_setattr`, `open_tree`, `move_mount`, `fsopen`, `fsconfig`, `fsmount`, `fspick`, `open_by_handle_at`; `unshare`, `setns`, namespace-creating `clone`; `ptrace`, `process_vm_readv`, `process_vm_writev`, `pidfd_getfd`; `keyctl`, `add_key`, `request_key`; `bpf`, `perf_event_open`, `userfaultfd`, `io_uring_setup` |
| `ENOSYS` | `clone3` (glibc falls back to `clone`), the x32 ABI |
| Process killed | Foreign-architecture system calls, such as i386 `int 0x80` |

### Per-step cgroups and scratch measurement

At startup, `writ serve` moves itself into child cgroup `serve`, enables `memory`, `pids`, and `cpu` controllers on its parent, and creates child cgroup `runs` capped at the parent's limits minus 128 PIDs and 512MiB reserved for `writ serve`. Each step gets a `runs/run-*` cgroup before any user code runs. If unified cgroup v2, Linux 5.14+ (`cgroup.kill`), delegated writes, controllers, single-process cgroup, or ancestor headroom above 128 PIDs / 512MiB is missing, `writ serve` logs a warning and runs without `run_memory`, `run_pids`, and `run_cpus` (`run_scratch` and seccomp still apply).

| Limit | Default | When reached |
| --- | --- | --- |
| `run_memory` | `4GiB` | Kernel OOM-kills the step (no swap where cgroup swap accounting is enabled; file page cache counts). |
| `run_pids` | `1024` | New processes and threads fail (an idle `hashicorp/random` 3.9.1 provider uses 9 threads on 16 CPUs). |
| `run_cpus` | `2` | Step is throttled, not failed. |
| `run_scratch` | `8GiB` | Writ stops the step once measured directory usage plus unlinked open/mapped files exceed the limit (minimum 4KiB per file or directory). |

Diagnostics identify the hit limit (if a host-level OOM kills a step first, the diagnostic says so instead of naming `run_memory`):

```
tofu init stopped at a limit: the run used all of limits.run_memory, 64MiB, and the kernel killed it
tofu init stopped at a limit: the run reached limits.run_pids, 64 processes and threads, and could start no more
tofu init stopped at a limit: the run's directory held more than limits.run_scratch, 16MiB, on disk
```

Real run, 2026-11-20. When a step exits, Writ ends remaining processes with `cgroup.kill` and deletes the cgroup.

For `run_scratch`, Writ walks the run directory every 500ms (or 4x the last walk's duration, if longer) and once after exit, prorating hard links and adding unlinked open or mapped files from `/proc` for threads in the step's cgroup (excluding `memfd`, SysV shared memory, and anonymous mappings, which `run_memory` bounds). A walk stops the step past `run_scratch`, 10 seconds, 256 directory levels, 16MiB of `/proc/PID/maps`, or 65,536 unlinked files. Without a cgroup, removed files escape `run_scratch` until the step ends.

### Outbound traffic and the egress proxy

Always active regardless of `egress_mode`:

- **Metadata firewall:** `nftables` drop on `provider_uids`.
- **Module source allow-list:** in-repo relative paths (`./`, `../`), registry addresses, and HTTPS/remote addresses with at most `ref` and `depth` parameters. Refused: `file://`, absolute paths, `~`, `oci://`, `#` fragments, and `go-getter` parameters such as `checksum` and `sshkey`.
- **HTTPS-only Git:** `tofu.git` runs with `GIT_ALLOW_PROTOCOL=https:ssh`, no system or global Git config, and no `ssh` binary in the view. HTTPS submodules work without `/bin/sh`.
- **No cloud credentials in `init`:** only `plan`, `apply`, and S3 backend init receive role credentials.
- **Trusted plugin cache fills:** `writ serve` installs lock-file providers from a synthetic config so stack code never gets write access to `tofu.plugin_cache` (the lock file still chooses each provider's registry, and the registry chooses download hosts).

Under `egress_mode = "off"`, runs share the host's network (including host loopback services such as Postgres) while holding role credentials and `provider_env`, and provider installs run on the host's network under `writ`'s own UID (outside the metadata firewall), so a lock file's registry can reach host destinations and return error text in diagnostics.

Under `egress_mode = "report"` or `"enforce"`, each step runs in a loopback-only network namespace with no external route or DNS, with `NO_PROXY=127.0.0.1,localhost,::1`, reaching services only through three loopback ports (each capped at 256 connections and a 10s header timeout):

| Run loopback port | Service | Environment variable |
| --- | --- | --- |
| `127.0.0.1:3128` | Egress proxy (`CONNECT` and HTTP) | `HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`, `https_proxy` |
| `127.0.0.1:3129` | Loopback STS credential endpoint | `AWS_CONTAINER_CREDENTIALS_FULL_URI` |
| `127.0.0.1:3130` | HTTP state backend (`/v1/tfstate/` only, per-run rate bucket) | `TF_HTTP_ADDRESS` |

- The egress proxy caps at 128 connections per run (10m idle, 1h max), closes all sockets on step exit, and records only `host:port` (never paths, headers, or bodies), shown on UI Network cards, API `network`, and `run egress` logs.
- An entry is `HOST`, `*.DOMAIN` (subdomains only), or an IP address, with optional `:PORT` (default `443`).
- The proxy resolves listed names on the host and dials only the checked IP. NAT64 addresses count as their embedded IPv4 (`64:ff9b::a9fe:a9fe` is blocked as metadata; `64:ff9b:1::/48` is private). Private IPs (RFC 1918, ULA, CGNAT) are allowed only by exact host or IP entry, never a wildcard.
- Provider installs run in their own namespace behind a public-only proxy limited to `provider_registries` (default `registry.opentofu.org`, `registry.terraform.io`); install destinations appear first in `network` with `step: "install"`.

| `egress_mode` | Listed destination | Unlisted destination | Loopback, link-local, metadata, multicast, unspecified, or NAT64 of one |
| --- | --- | --- | --- |
| `off` | Direct host network | Direct host network | Reachable, except metadata blocked by `nftables` |
| `report` (default with `tofu`) | Allowed and recorded | Allowed and recorded as `unlisted` | Refused |
| `enforce` | Allowed and recorded | Refused before DNS lookup | Refused |

## Limits

**Resource limits:**

- **Scratch is polled, not kernel-enforced.** It bounds a runaway run, not a hostile one: a step can exceed `run_scratch` between 500ms walks or hide usage via an in-flight Unix-socket FD, a one-page mapping of a large removed file, a hard link outside its directory, or `inotify` timing. For a hard bound, place `tofu.scratch_dir` on its own filesystem with ext4/XFS project quotas or per-user quotas for `provider_uids` (`writ serve` sets no quotas itself).
- **No disk I/O bandwidth cap.** `io` cgroup limits require stable device numbers that device-mapper and btrfs don't reliably provide.
- **Limits are per step and add up.** `init` and `plan` each get `run_memory`, and concurrent runs sum.
- **Steps share the `runs` cgroup limits.** A step can be refused a process or killed before hitting its own limit, naming `TasksMax` or `MemoryMax` in its first diagnostic. Before Linux 6.15 (and from 6.15 with `pids_localevents`), the kernel counts shared-limit refusals as the step's own, so a step names `run_pids` only when it actually reached that count.
- **No limits in `writ serve --dev`.**

**Egress proxy:**

- **`off` covers nothing** beyond the always-on controls above.
- **An allowed host can carry data out.** `*.amazonaws.com` permits any S3 bucket (including an attacker's) and any AWS API accepting the run's credentials. The proxy filters only by host and port and tunnels `CONNECT` TLS untouched.
- **`report` isn't a security boundary.** Unlisted destinations (including private addresses) and DNS lookups still succeed.
- **Proxy-unaware clients fail** because they have no route or DNS. Clients sending raw IPs need each IP listed.
- **DNS runs on the host** through `writ serve`'s resolver for listed names.
- **No upstream proxy:** the egress proxy connects directly.
- **Exempt paths:** `writ serve --dev` and `writ import bulk` don't use the egress proxy.
- **Private provider registries are blocked** by the install proxy's private-IP refusal.

For stricter network control, add VPC firewalls or `nftables` `meta skuid` rules.

## Troubleshooting

| Symptom | Fix |
| --- | --- |
| `isolation not checked: operation not permitted` | Run `--check` with `CAP_SETUID`, `CAP_SETGID`, `CAP_KILL`, or from systemd `ExecStartPre`. |
| `/proc` mount fails under systemd | Unset `ProtectKernelTunables` on kernels older than Linux 7.2. |
| `local-exec` or `external` can't find `/bin/sh` | Shells are omitted from the view by design. Use declarative resources or static binaries. |
| A `provider_uids` UID is withheld | A stuck provider process keeps its UID until restart. Restart `writ serve` in a quiet window. |
| `writ's egress proxy refused HOST:PORT` | Add the host and port to `env.egress`, or switch temporarily to `egress_mode = "report"`. |
| `which provider_registries does not list` | Add the trusted registry to `provider_registries`. |
| `network is unreachable` under `report` or `enforce` | The client ignored `HTTPS_PROXY`. |
| SSH module source fails | Use HTTPS (`git::https://...`). |
| `limits not enforced: ... holds processes other than writ serve`, or `not delegated` | Run `writ serve` alone in a systemd unit with `Delegate=yes` and without `ProtectControlGroups`. |
| `stopped at a limit: ... limits.run_memory` | Raise `limits.run_memory` (or `run_pids`, `run_scratch`), or split the stack. |

## Next steps

- [AWS roles, credentials, and S3 state](aws-credentials.md): pair isolation with short-lived STS roles.
- [Deploy and operate writ serve](deploy.md): systemd and NixOS deployment.
- [Secrets and the mask](secrets.md): how run outputs are masked.
- [Server config](config.md): `provider_uids`, `limits`, `tofu`, and `egress_mode` keys.
