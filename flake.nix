{
  description = "Tally Terraform provider development tools";
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  outputs = { nixpkgs, ... }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      eachSystem = nixpkgs.lib.genAttrs systems;
    in {
      checks = eachSystem (system:
        let
          pkgs = import nixpkgs { inherit system; };
          provider = pkgs.buildGoModule {
            pname = "terraform-provider-tally";
            version = "0.0.0";
            src = ./.;
            proxyVendor = true;
            vendorHash = pkgs.lib.fakeHash;
            doCheck = true;
          };
        in {
          test = provider;
          vet = pkgs.runCommand "tally-vet" { nativeBuildInputs = [ pkgs.go ]; } ''
            cp -r ${./.} source
            chmod -R u+w source
            cd source
            export HOME="$TMPDIR" GOCACHE="$TMPDIR/cache" GOPATH="$TMPDIR/go"
            export GOPROXY="file://${provider.goModules}" GOSUMDB=off GOFLAGS=-mod=mod CGO_ENABLED=0
            go vet ./...
            touch "$out"
          '';
          gofmt = pkgs.runCommand "tally-gofmt" { nativeBuildInputs = [ pkgs.go ]; } ''
            test -z "$(gofmt -l ${./.})"
            touch "$out"
          '';
        });
      devShells = eachSystem (system:
        let pkgs = import nixpkgs { inherit system; config.allowUnfree = true; };
        in { default = pkgs.mkShell { packages = with pkgs; [ go goreleaser terraform jq gnupg curl unzip ]; }; });
      apps = eachSystem (system:
        let
          pkgs = import nixpkgs { inherit system; config.allowUnfree = true; };
          verify = pkgs.writeShellApplication {
            name = "verify-release";
            runtimeInputs = with pkgs; [ coreutils curl gawk gnugrep gnupg jq terraform ];
            text = builtins.readFile ./scripts/verify-release.sh;
          };
        in { verify-release = { type = "app"; program = "${verify}/bin/verify-release"; }; });
    };
}
