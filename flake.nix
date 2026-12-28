{
  description = "File recurring Paperless-ngx documents by explicit rules";

  inputs.nixpkgs.url = "nixpkgs/nixos-26.05";

  outputs =
    { self, nixpkgs }:
    let
      supportedSystems = [
        "x86_64-linux"
        "x86_64-darwin"
        "aarch64-linux"
        "aarch64-darwin"
      ];
      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;
    in
    {
      packages = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        rec {
          # go.mod requires Go 1.27.
          paperless-autofile = (pkgs.buildGoModule.override { go = pkgs.go_1_27; }) {
            pname = "paperless-autofile";
            version = "latest";
            src = ./.;
            vendorHash = "sha256-pbA/AlBz3cQYRTMnQ/qBPcinYOKokrBLNhkbRTq54gE=";
            subPackages = [ "cmd/paperless-autofile" ];
          };
          default = paperless-autofile;
        }
      );
    };
}
