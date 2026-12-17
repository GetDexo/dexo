class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.31/dexo-v0.2.31-darwin-arm64.tar.gz"
      sha256 "5fc7d57006afb6302a981dea50f73f9d637af79ba7fcebf30eaf3393aa29e71e"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.31/dexo-v0.2.31-darwin-amd64.tar.gz"
      sha256 "d25b26a4ce9e223175dbced1b666599986e9832ead3b151874364c66e394c881"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.31/dexo-v0.2.31-linux-arm64.tar.gz"
      sha256 "d1a324ae7bd8d53e544f68fdb4906f0070735f379a46c0298800acdcdafd07f2"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.31/dexo-v0.2.31-linux-amd64.tar.gz"
      sha256 "0b838740c339294d6c9d7c88b4def91e09a9cd6059ae21b21ba5feef9e6f28fa"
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
