{
  description = "A lightweight wrapper around your coding agent";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      revision = self.shortRev or self.dirtyShortRev or "unknown";
    in
    {
      packages = forAllSystems (pkgs: {
        default = pkgs.buildGoModule {
          pname = "noctiluca";
          version = revision;
          src = self;
          vendorHash = "sha256-8T+tjiWej0Dq9jGKuouMSH6D7zgB2qP3Edqyxrzybpo=";
          env.CGO_ENABLED = "0";
          subPackages = [ "cmd/noctiluca" ];
          ldflags = [ "-s" "-w" "-X main.version=${revision}" "-X main.revision=${revision}" ];
          doCheck = false;
          meta = {
            description = "A lightweight wrapper around your coding agent";
            license = pkgs.lib.licenses.mit;
            mainProgram = "noctiluca";
            platforms = systems;
          };
        };
      });

      checks = forAllSystems (pkgs: {
        default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [ pkgs.go pkgs.golangci-lint pkgs.mise pkgs.git ];
          CGO_ENABLED = "0";
        };
      });
    };
}
