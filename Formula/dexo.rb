class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.26/dexo-v0.2.26-darwin-arm64.tar.gz"
      sha256 "c6649dd486adc73cdd2191fcd12f3697510add8620b3416ae30768ca747a3cd2"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.26/dexo-v0.2.26-darwin-amd64.tar.gz"
      sha256 "86ff3f31760e512ba106e144ae1a2c42162824ee36e67cce85b9181565369f98"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.26/dexo-v0.2.26-linux-arm64.tar.gz"
      sha256 "7f60b163b4e411fa1a3aef22c5c36eda7d1f35e466caf5d1cad5400d51bf0d7d"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.26/dexo-v0.2.26-linux-amd64.tar.gz"
      sha256 "3ee3885e1c338eea4281f32b53b336b4d4b7129c0876db4f76a1c3911afb233a"
    end
  end

  def install
    # Homebrew may preserve or strip the single top-level archive directory.
    archive_root = buildpath.glob("dexo-v#{version}-*").find(&:directory?) || buildpath
    bin.install archive_root/"dxo", archive_root/"dexo-desktop",
                archive_root/"dexo-native-host", archive_root/"dexo-host-install"
    pkgshare.install archive_root/"README.md", archive_root/"PRIVACY.md",
                     archive_root/"LICENSE", archive_root/"docs",
                     archive_root/"extensions", archive_root/"third_party"
  end

  def caveats
    <<~EOS
      Run `dxo doctor`, then `dxo ui` or `dexo-desktop`.
      Install yt-dlp and FFmpeg separately for site and audio downloads.
      After installing a browser extension, register its native host with
      `dexo-host-install -host #{opt_bin}/dexo-native-host` and the actual
      `-chrome-id`, `-edge-id`, or `-firefox` option. See:
      https://github.com/GetDexo/dexo/blob/main/packaging/homebrew/README.md
      Manage this installation with Homebrew; do not run dexo-install on it.
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/dxo version")
    assert_path_exists bin/"dexo-desktop"
    assert_path_exists bin/"dexo-native-host"
    assert_path_exists bin/"dexo-host-install"
  end
end
