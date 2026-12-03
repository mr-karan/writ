{ pkgs, writModule }:

let
  issuer =
    pkgs.runCommand "writ-test-issuer"
      {
        nativeBuildInputs = [ pkgs.go ];
        src = pkgs.lib.fileset.toSource {
          root = ../..;
          fileset = pkgs.lib.fileset.unions [
            ../../go.mod
            ./issuer_test.go
            ../../internal/oidc/oidctest
          ];
        };
        env = {
          CGO_ENABLED = "0";
          GOPROXY = "off";
          GOTOOLCHAIN = "local";
        };
      }
      ''
        export GOCACHE="$TMPDIR/go-cache"
        cd "$src"
        go test -tags nixos -c -o "$out" ./deploy/nixos
      '';
in
pkgs.testers.runNixOSTest {
  name = "writ-serve";

  nodes.machine = { config, lib, ... }: {
    imports = [ writModule ];
    virtualisation = {
      memorySize = 2048;
      vlans = [ ];
      qemu.networkingOptions = lib.mkForce [ "-nic none" ];
    };
    networking.useDHCP = false;
    environment.systemPackages = [
      config.services.writ.package
      pkgs.curl
      pkgs.jq
      pkgs.socat
    ];

    # Start Writ after the test has provisioned the runtime files.
    systemd.services.writ-serve.wantedBy = lib.mkForce [ ];
    systemd.targets.postgresql.wantedBy = lib.mkForce [ ];
    services.writ = {
      enable = true;
      scratchDir = "/var/lib/writ-runs";
      settings = {
        url = "http://127.0.0.1:7340";
        trusted_proxies = [ "127.0.0.1/32" ];
        issuer.ci = {
          kind = "gitlab-ci";
          identity = "ci";
          url = "https://127.0.0.1:7443";
          ca_file = "/run/writ-test/issuer.pem";
        };
        team.readers = {
          issuer = "ci";
          match.project_id = [ "4242" ];
        };
        env.test.key = "/var/lib/writ/test.key";
        grant = [
          {
            teams = [ "readers" ];
            stacks = [ "*" ];
            envs = [ "test" ];
            can = [ "read" ];
          }
        ];
      };
    };
  };

  testScript = ''
    machine.wait_for_unit("multi-user.target")
    machine.succeed("test -z \"$(ip -brief link show | grep -v '^lo ')\"")
    machine.succeed("install -d /run/writ-test")
    machine.succeed("head -c 32 /dev/urandom | install -m 600 -o writ -g writ /dev/stdin /var/lib/writ/test.key")
    machine.succeed("systemd-run --unit=writ-test-issuer ${issuer}")
    machine.wait_until_succeeds("test -s /run/writ-test/issuer-address")
    machine.succeed(
        "systemd-run --unit=writ-test-issuer-proxy "
        "socat TCP-LISTEN:7443,bind=127.0.0.1,reuseaddr,fork "
        "TCP:$(cat /run/writ-test/issuer-address)"
    )
    machine.wait_until_succeeds(
        "curl -fsS --cacert /run/writ-test/issuer.pem "
        "https://127.0.0.1:7443/.well-known/openid-configuration"
    )

    # These addresses exist only on the VM's loopback. Writ can reach
    # them, so its probe must prove the firewall blocks the provider UID.
    machine.succeed("ip address add 169.254.169.254/32 dev lo")
    machine.succeed("ip -6 address add fd00:ec2::254/128 dev lo nodad")
    machine.succeed("systemd-run --unit=writ-test-metadata4 socat TCP4-LISTEN:80,bind=169.254.169.254,reuseaddr,fork OPEN:/dev/null")
    machine.succeed("systemd-run --unit=writ-test-metadata6 socat TCP6-LISTEN:80,bind='[fd00:ec2::254]',reuseaddr,fork OPEN:/dev/null")
    machine.wait_until_succeeds("ss -ltn | grep -F '169.254.169.254:80'")
    machine.wait_until_succeeds("ss -ltn | grep -F '[fd00:ec2::254]:80'")

    machine.succeed("! systemctl is-active --quiet postgresql.service")
    machine.succeed("systemctl start writ-serve.service")
    machine.wait_for_unit("writ-serve.service")
    check = machine.succeed("journalctl -b -u writ-serve.service -o cat")
    assert "isolation: uid 61000 cannot read data, /var/lib/writ: ok" in check, check
    assert "isolation: uid 61000 cannot read the state key of env test, /var/lib/writ/test.key: ok" in check, check
    assert "isolation: uid 61000 cannot reach 169.254.169.254:80: ok" in check, check
    assert "isolation: uid 61000 cannot reach [fd00:ec2::254]:80: ok" in check, check
    assert "tofu: own network: ok" in check, check
    assert "limits: each OpenTofu step runs in a cgroup of its own" in check, check
    assert "seccomp: each OpenTofu process runs under writ's seccomp filter" in check, check
    print(check)

    machine.wait_until_succeeds("curl -fsS http://127.0.0.1:7340/healthz | jq -e '.ok and .database'")
    machine.succeed("stat -c '%a %U:%G' /var/lib/writ-runs | grep -Fx '1777 writ:writ'")
    whoami = machine.succeed(
        "WRIT_SERVER=http://127.0.0.1:7340 WRIT_ID_TOKEN=$(cat /run/writ-test/token) "
        "writ whoami --remote --json"
    )
    import json
    identity = json.loads(whoami)
    assert identity["ok"] and identity["teams"] == ["readers"], whoami
    print(whoami)
  '';
}
