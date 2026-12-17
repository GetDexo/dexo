class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.32/dexo-v0.2.32-darwin-arm64.tar.gz"
      sha256 "47be4434b908529e9346c9015933ec6dfcad8b18562772fd7f72e5192b23b4ba"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.32/dexo-v0.2.32-darwin-amd64.tar.gz"
      sha256 "5605b88418f5d90a507688880834e3d7bd6e56ce243a3e507b55f883ddb99697"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.32/dexo-v0.2.32-linux-arm64.tar.gz"
      sha256 "ce0c75c96c1fa1757be072c4bb06e1835e2c18acfed092b6eb02d0da40071f05"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.32/dexo-v0.2.32-linux-amd64.tar.gz"
      sha256 "ac979e22b704af751beafd2785b866591fc1bb6b7a49af7ed38e89ef5341b010"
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
