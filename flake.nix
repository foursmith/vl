{
  description = "Read code, review Git diffs, and make quick edits right in your terminal, just like in VS Code.";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";

  outputs = { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "aarch64-darwin"
      ];
      forEachSystem = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = self.shortRev or self.dirtyShortRev or "dev";
      runtimeTools = pkgs: with pkgs; [ curl git gh resvg ripgrep ];
    in
    {
      packages = forEachSystem (pkgs: {
        default = pkgs.buildGo127Module {
          pname = "vl";
          inherit version;
          src = self;
          vendorHash = "sha256-b31IVyqsw4P60GmiDPjdZAHKrb0/26JA1io/UrPmJLM=";
          subPackages = [ "cmd/vl" ];
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X main.buildVersion=${version}" ];

          nativeBuildInputs = [ pkgs.makeWrapper ];
          postFixup = ''
            wrapProgram "$out/bin/vl" --suffix PATH : ${pkgs.lib.makeBinPath (runtimeTools pkgs)}
          '';

          meta = {
            description = "Read code, review Git diffs, and make quick edits right in your terminal, just like in VS Code.";
            homepage = "https://github.com/foursmith/vl";
            license = pkgs.lib.licenses.mit;
            mainProgram = "vl";
          };
        };
      });

      devShells = forEachSystem (pkgs: {
        default = pkgs.mkShell {
          packages = [ pkgs.go_1_27 pkgs.gnumake ] ++ runtimeTools pkgs;
          GOTOOLCHAIN = "local";
        };
      });
    };
}
