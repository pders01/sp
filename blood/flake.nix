{
  description = "sp Markdown CLI — Blood 0.0.28";
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { nixpkgs, ... }:
    let
      system = "aarch64-darwin";
      pkgs = nixpkgs.legacyPackages.${system};
      blood = pkgs.stdenvNoCC.mkDerivation rec {
        pname = "blood";
        version = "0.0.28";
        src = pkgs.fetchurl {
          url = "https://github.com/anomalyco/blood/releases/download/v${version}/blood-${version}-macos-arm64.tar.gz";
          hash = "sha256-ZwN/SxPW6OrP2fMg2sKgL59v45MmO+0G0CuigdstnuE=";
        };
        nativeBuildInputs = [ pkgs.makeWrapper ];
        dontUnpack = true;
        # Preserve the signed compiler and its adjacent std-store.
        dontFixup = true;
        installPhase = ''
          mkdir -p "$out/bin" "$out/libexec/blood"
          tar -xzf "$src" -C "$out/libexec/blood"
          makeWrapper "$out/libexec/blood/blood" "$out/bin/blood" \
            --set BLOOD_TOOLCHAIN local --set BLOOD_TOOLCHAIN_AUTO 0
        '';
      };
      prepare = ''
        export HOME="$TMPDIR/home" BLOOD_OFFLINE=1
        mkdir -p "$HOME" src
        cp ${./package.blood} src/package.blood
        cp ${./main.blood} src/main.blood
        cp ${./agent.blood} src/agent.blood
        cp ${./notebook.blood} src/notebook.blood
        cp ${./ui.blood} src/ui.blood
        cp ${./templates.blood} src/templates.blood
        cp ${./keys.blood} src/keys.blood
        cp ${./find.blood} src/find.blood
        cp ${./search.blood} src/search.blood
        cp ${./results.blood} src/results.blood
        cp ${./cache.blood} src/cache.blood
        cp ${./days.blood} src/days.blood
        cp ${./storage.blood} src/storage.blood
        cp ${./edit.blood} src/edit.blood
        cp ${./recover.blood} src/recover.blood
        cp ${./calendar.blood} src/calendar.blood
        cp ${./year.blood} src/year.blood
        cp ${./layout.blood} src/layout.blood
        cp ${./renderer.blood} src/renderer.blood
        cd src
      '';
      sp = pkgs.runCommandCC "sp-blood" {
        nativeBuildInputs = [ blood ];
        meta.mainProgram = "sp";
      } ''
        ${prepare}
        mkdir -p "$out/bin"
        blood build --release -o "$out/bin/sp"
      '';
    in {
      packages.${system} = { inherit blood sp; default = sp; };
      devShells.${system}.default = pkgs.mkShell {
        packages = [ blood pkgs.python3 ];
        BLOOD_OFFLINE = "1";
      };
      checks.${system}.sp = pkgs.runCommandCC "sp-blood-tests" {
        nativeBuildInputs = [ blood pkgs.python3 ];
      } ''
        ${prepare}
        blood check
        blood lint
        blood test
        python3 ${./test_cli.py} ${sp}/bin/sp
        python3 ${./test_agent.py} ${sp}/bin/sp
        python3 ${./test_edit.py} ${sp}/bin/sp
        python3 ${./test_recover.py} ${sp}/bin/sp
        mkdir tests
        cp ${./tests/save.blood.in} tests/save.blood.in
        python3 ${./test_storage.py}
        touch "$out"
      '';
    };
}
