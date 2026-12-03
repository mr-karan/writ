{
  config,
  lib,
  pkgs,
  utils,
  ...
}:

let
  inherit (lib) mkIf mkOption types;
  cfg = config.services.writ;
  hcl = import ./settings.nix { inherit lib pkgs; };
  writ = lib.getExe' cfg.package "writ";
  isolated = cfg.providerUids != null;
  structured = cfg.settings != null;
  listenPort = if structured then builtins.match ".*:([0-9]{1,5})" cfg.settings.listen else null;
  localDatabase = "postgres://writ@/writ?host=/run/postgresql";
  configFile =
    if structured then
      pkgs.writeText "writ-serve.hcl" (
        hcl.render (
          cfg.settings
          // {
            database = if cfg.settings.database != null then cfg.settings.database else localDatabase;
            data = cfg.dataDir;
            provider_uids = cfg.providerUids;
            tofu =
              if isolated then
                {
                  binary = lib.getExe' cfg.tofuPackage "tofu";
                  git = "git";
                  plugin_cache = cfg.pluginCacheDir;
                  scratch_dir = cfg.scratchDir;
                }
              else
                null;
          }
        )
      )
    else if cfg.configFile != null then
      "${cfg.configFile}"
    else
      "/etc/writ/serve";
  command = "${writ} serve --config ${utils.escapeSystemdExecArg configFile}";

  statePath = types.addCheck hcl.runtimeFile (
    path: builtins.match "(/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)+" path != null
  );
  directory =
    default: description:
    mkOption {
      type = statePath;
      inherit default description;
    };
  overlaps = a: b: a == b || lib.hasPrefix "${a}/" b || lib.hasPrefix "${b}/" a;
  capabilities =
    lib.optional cfg.bindPrivilegedPort "CAP_NET_BIND_SERVICE"
    ++ lib.optionals isolated [
      "CAP_SETUID"
      "CAP_SETGID"
      "CAP_KILL"
    ];

  # Join the host's ruleset when NixOS manages it. Otherwise load a
  # standalone table, replacing it atomically on restart.
  ownRuleset = config.networking.nftables.enable;
  firewallUnit = if ownRuleset then "nftables.service" else "writ-serve-metadata-firewall.service";
  metadataChain = ''
    chain out {
      type filter hook output priority 0;
      meta skuid ${cfg.providerUids} ip daddr 169.254.169.254 drop
      meta skuid ${cfg.providerUids} ip6 daddr fd00:ec2::254 drop
    }
  '';
  metadataRules = pkgs.writeText "writ-metadata.nft" ''
    table inet writ
    delete table inet writ
    table inet writ {
    ${metadataChain}
    }
  '';
  dependencies =
    lib.optionals cfg.createDatabase (
      [ "postgresql.service" ]
      ++ lib.optional (config.systemd.services ? postgresql-setup) "postgresql-setup.service"
    )
    ++ lib.optional isolated firewallUnit;
in
{
  imports = [
    (lib.mkAliasOptionModule [ "services" "writ-serve" ] [ "services" "writ" ])
  ];

  options.services.writ = {
    enable = lib.mkEnableOption "the Writ control plane";

    package = mkOption {
      type = types.package;
      description = "Writ CLI and server package. The flake module supplies its Writ package.";
    };

    tofuPackage = mkOption {
      type = types.package;
      default = pkgs.opentofu;
      description = "OpenTofu package. The flake module supplies the version Writ requires.";
    };

    settings = mkOption {
      type = types.nullOr hcl.type;
      default = null;
      description = "Writ server settings, rendered as HCL. Use absolute runtime file names for secrets.";
    };

    configFile = mkOption {
      type = types.nullOr types.path;
      default = null;
      description = "Raw Writ server HCL file, as an alternative to settings.";
    };

    createDatabase = mkOption {
      type = types.bool;
      default = true;
      description = "Provision a local PostgreSQL database and role named writ with Unix-socket peer authentication.";
    };

    bindPrivilegedPort = mkOption {
      type = types.bool;
      default = listenPort != null && lib.toIntBase10 (builtins.head listenPort) < 1024;
      description = "Allow the server to bind a port below 1024. Inferred from settings.listen unless overridden.";
    };

    firewallPorts = mkOption {
      type = types.listOf types.port;
      default = [ ];
      description = "TCP ports to open in the NixOS firewall for Writ.";
    };

    providerUids = mkOption {
      type = types.nullOr (types.strMatching "[1-9][0-9]*-[1-9][0-9]*");
      default = if structured then "61000-61063" else null;
      description = ''
        Unused provider UID range. The module gives Writ the capabilities
        and delegated cgroup needed for isolated runs and blocks these
        UIDs from reaching instance metadata. Match provider_uids in a
        raw config file. Set to null to omit isolation and the generated
        tofu block.
      '';
    };

    dataDir = directory "/var/lib/writ" "Private data directory and home for the writ service user.";
    pluginCacheDir = directory "/var/lib/writ-tofu/plugins" "Shared, read-only-to-providers OpenTofu plugin cache.";
    scratchDir = directory "/var/lib/writ-tofu/runs" "Scratch directory for OpenTofu runs.";
  };

  config = mkIf cfg.enable {
    assertions = [
      {
        assertion = structured != (cfg.configFile != null);
        message = "Set exactly one of services.writ.settings or services.writ.configFile.";
      }
      {
        assertion = !structured || cfg.createDatabase || cfg.settings.database != null;
        message = "Set services.writ.settings.database when services.writ.createDatabase is disabled.";
      }
      {
        assertion =
          !structured || !(cfg.settings ? data || cfg.settings ? tofu || cfg.settings ? provider_uids);
        message = "Set dataDir, pluginCacheDir, scratchDir, tofuPackage, and providerUids under services.writ to configure the generated data, tofu, and provider_uids settings.";
      }
      {
        assertion =
          !isolated
          || !(
            overlaps cfg.dataDir cfg.pluginCacheDir
            || overlaps cfg.dataDir cfg.scratchDir
            || overlaps cfg.pluginCacheDir cfg.scratchDir
          );
        message = "Writ's dataDir, pluginCacheDir, and scratchDir must be separate directories.";
      }
    ];

    users.users.writ = {
      isSystemUser = true;
      group = "writ";
      home = cfg.dataDir;
    };
    users.groups.writ = { };

    services.postgresql = mkIf cfg.createDatabase {
      enable = true;
      authentication = lib.mkBefore "local writ writ peer";
      ensureDatabases = [ "writ" ];
      ensureUsers = [
        {
          name = "writ";
          ensureDBOwnership = true;
        }
      ];
    };

    systemd.tmpfiles.rules = [
      "d ${cfg.dataDir} 0700 writ writ -"
    ]
    ++ lib.optionals isolated [
      "d ${cfg.pluginCacheDir} 0755 writ writ -"
      "d ${cfg.scratchDir} 1777 writ writ -"
    ];

    networking.firewall.allowedTCPPorts = cfg.firewallPorts;
    networking.nftables.tables.writ = mkIf (isolated && ownRuleset) {
      family = "inet";
      content = metadataChain;
    };

    systemd.services.writ-serve-metadata-firewall = mkIf (isolated && !ownRuleset) {
      description = "Block instance metadata for Writ providers";
      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        ExecStart = "${lib.getExe pkgs.nftables} -f ${metadataRules}";
        ExecStop = "${lib.getExe pkgs.nftables} delete table inet writ";
      };
    };

    systemd.services.writ-serve = {
      description = "Writ control plane";
      wantedBy = [ "multi-user.target" ];
      path = [
        pkgs.git
        cfg.tofuPackage
      ];
      restartTriggers = lib.optional isolated metadataRules;
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ] ++ dependencies;
      requires = dependencies;
      unitConfig.RequiresMountsFor = [
        cfg.dataDir
      ]
      ++ lib.optionals isolated [
        cfg.pluginCacheDir
        cfg.scratchDir
      ];
      serviceConfig = {
        User = "writ";
        Group = "writ";
        WorkingDirectory = cfg.dataDir;
        ExecStartPre = "${command} --check";
        ExecStart = command;
        KillSignal = "SIGTERM";
        TimeoutStopSec = "60s";
        Restart = "on-failure";
        RestartSec = "5s";
        NoNewPrivileges = true;
        ProtectSystem = "strict";
        ProtectHome = true;
        PrivateTmp = true;
        PrivateDevices = true;
        # Older kernels reject a user namespace's own /proc mount when
        # writ's mount namespace has read-only binds covering /proc.
        ProtectKernelTunables = lib.versionAtLeast config.boot.kernelPackages.kernel.version "7.2";
        ProtectKernelModules = true;
        # Writ creates one cgroup per OpenTofu step under the service.
        Delegate = isolated;
        ProtectControlGroups = !isolated;
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_INET"
          "AF_INET6"
        ];
        RestrictNamespaces = "user mnt pid ipc net";
        LockPersonality = true;
        ReadWritePaths = [
          cfg.dataDir
        ]
        ++ lib.optionals isolated [
          cfg.pluginCacheDir
          cfg.scratchDir
        ];
        UMask = "0077";
        # Writ clears ambient capabilities before starting providers.
        AmbientCapabilities = capabilities;
        CapabilityBoundingSet = capabilities;
      };
    };
  };
}
