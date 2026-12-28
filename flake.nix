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
            vendorHash = "sha256-09qe+SERWf0bOVCPcYyWNT6M+x7eAdCiA32s8IoBmnQ=";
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
          terraformPlatform = {
            x86_64-linux = "linux_amd64";
            aarch64-linux = "linux_arm64";
            x86_64-darwin = "darwin_amd64";
            aarch64-darwin = "darwin_arm64";
          }.${system};
          terraformHashes = {
            "1.11.0" = {
              linux_amd64 = "069e531fd4651b9b510adbd7e27dd648b88d66d5f369a2059aadbb4baaead1c1";
              linux_arm64 = "0a7e88cbb431044a16335369f850359def93b2898adc1778063784760db69093";
              darwin_amd64 = "24b45c11c70160f31f7bf3107173b8e9611c072eba3c0cd0b608fc6ad937eaf3";
              darwin_arm64 = "ce78084f1ad41c008da242faf84f7653b4f00a4b8443ef2bb5724b135cc68766";
            };
            "1.15.9" = {
              linux_amd64 = "76edd0b22d2f27d3d2e097cd793209646f719cf60f02ff3af626b07361137da1";
              linux_arm64 = "0afa6c29f61ca5ea270e950e43e50ecf2418b598507bf580e8ae76e1e6699b19";
              darwin_amd64 = "3e97c499fac8074adfa3760300662a0158f2fd325144965dd0028deec4086c6b";
              darwin_arm64 = "05b27586a5d7d84105690ecccc7edbbf48bc3d6d577745cb61f163ba990adf4f";
            };
          };
          terraformVersion = version: pkgs.runCommand "terraform-${version}" {
            nativeBuildInputs = [ pkgs.unzip ];
            src = pkgs.fetchurl {
              url = "https://releases.hashicorp.com/terraform/${version}/terraform_${version}_${terraformPlatform}.zip";
              sha256 = terraformHashes.${version}.${terraformPlatform};
            };
          } ''
            mkdir -p "$out/bin"
            unzip -j "$src" terraform -d "$out/bin"
          '';
          checkProvider = pkgs.writeShellApplication {
            name = "check-provider";
            runtimeInputs = with pkgs; [ bash python3 go git coreutils gawk gnugrep gnupg jq ];
            text = ''
              export TALLY_TERRAFORM_111=${terraformVersion "1.11.0"}/bin/terraform
              export TALLY_TERRAFORM_115=${terraformVersion "1.15.9"}/bin/terraform
              exec python3 -B ./scripts/check_provider.py
            '';
          };
          verify = pkgs.writeShellApplication {
            name = "verify-release";
            runtimeInputs = with pkgs; [ coreutils curl gawk gnugrep gnupg jq terraform ];
            text = builtins.readFile ./scripts/verify-release.sh;
          };
        in {
          verify-release = { type = "app"; program = "${verify}/bin/verify-release"; };
          check-provider = { type = "app"; program = "${checkProvider}/bin/check-provider"; };
        });
    };
}
