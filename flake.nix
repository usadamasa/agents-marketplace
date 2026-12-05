{
  description = "agents-marketplace の開発環境 (plugin の bats テスト)";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      systems = [
        "aarch64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShellNoCC {
          packages = with pkgs; [
            # bats 本体は PATH の bash で動く。macOS の /bin/bash (3.2) では日本語のテスト名を解決できない
            bash
            bats
            # toolchain の direnv-env.bats は本物の direnv を使う
            direnv
            shellcheck
            actionlint
          ];
        };
      });
    };
}
