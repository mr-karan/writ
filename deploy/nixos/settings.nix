{ lib, pkgs }:

let
  inherit (lib) filterAttrs mkOption types;
  inherit (builtins) removeAttrs;

  runtimeFile = types.addCheck (types.pathWith {
    absolute = true;
    inStore = false;
  }) (path: !builtins.hasContext path);

  optional =
    type:
    mkOption {
      type = types.nullOr type;
      default = null;
    };

  # Writ validates the contents of each block. Type secret paths here so
  # that a Nix path literal cannot copy a secret into the store.
  body =
    options:
    types.submodule {
      freeformType = types.attrsOf (pkgs.formats.json { }).type;
      inherit options;
    };

  named = options: optional (types.attrsOf (body options));
  repeated = options: optional (types.listOf (body options));

  literal = value: builtins.replaceStrings [ "\${" "%{" ] [ "$\${" "%%{" ] (builtins.toJSON value);
  attributes =
    attrs:
    lib.mapAttrsToList (key: value: "${key} = ${literal value}") (
      filterAttrs (_: value: value != null) attrs
    );

  block = header: lines: ''
    ${header} {
    ${lib.concatMapStrings (line: "  ${line}\n") lines}}
  '';

  renderNamed =
    name: entries:
    lib.mapAttrsToList (
      label: value:
      let
        header = "${name} ${literal label}";
      in
      if name == "env" then
        block header (
          attributes (removeAttrs value [ "stack_roles" ]) ++ renderRepeated "stack_roles" value.stack_roles
        )
      else
        block header (attributes value)
    ) entries;

  renderRepeated = name: map (value: block name (attributes value));

  renderSingleton =
    name: value:
    if name == "policy" then
      block name (attributes (removeAttrs value [ "set" ]) ++ renderNamed "set" value.set)
    else
      block name (attributes value);

  single = {
    tls = optional (
      types.submodule {
        options = {
          cert = mkOption {
            type = types.path;
            apply = path: "${path}";
          };
          key = mkOption { type = runtimeFile; };
        };
      }
    );
    limits = optional (body { });
    retention = optional (body { });
    ui = optional (body { });
    aws = optional (body { });
    drift = optional (body { });
    policy = optional (body {
      set = mkOption {
        type = types.attrsOf (body { });
        default = { };
      };
    });
  };

  labelled = {
    issuer = named { client_secret_file = optional runtimeFile; };
    team = named { };
    env = named {
      key = optional runtimeFile;
      provider_env = optional (types.attrsOf runtimeFile);
      stack_roles = mkOption {
        type = types.listOf (body { });
        default = [ ];
      };
    };
    forge = named { read_token_file = optional runtimeFile; };
    notify = named {
      url_file = mkOption { type = runtimeFile; };
      secret_file = optional runtimeFile;
    };
  };

  multiple = {
    repo = repeated { webhook_secret_file = optional runtimeFile; };
    grant = repeated { };
  };

  singletonBlocks = builtins.attrNames single ++ [ "tofu" ];
  repeatedBlocks = builtins.attrNames multiple;
  namedBlocks = builtins.attrNames labelled;
  allBlocks = singletonBlocks ++ repeatedBlocks ++ namedBlocks;
in
{
  inherit runtimeFile;

  type = body (
    {
      url = mkOption { type = types.str; };
      listen = mkOption {
        type = types.str;
        default = "127.0.0.1:7340";
      };
      database = optional (
        types.addCheck types.str (
          value:
          builtins.match "postgres(ql)?://[^/?]*:[^/?]*@.*" value == null
          && builtins.match ".*[?&]password=.*" value == null
        )
      );
      state_key = optional runtimeFile;
      previous_state_keys = optional (types.listOf runtimeFile);
    }
    // single
    // labelled
    // multiple
  );

  render =
    settings:
    let
      present = filterAttrs (_: value: value != null) settings;
      get = name: default: present.${name} or default;
    in
    lib.concatLines (
      attributes (removeAttrs present allBlocks)
      ++ lib.concatMap (
        name: lib.optional (present ? ${name}) (renderSingleton name present.${name})
      ) singletonBlocks
      ++ lib.concatMap (name: renderRepeated name (get name [ ])) repeatedBlocks
      ++ lib.concatMap (name: renderNamed name (get name { })) namedBlocks
    );
}
