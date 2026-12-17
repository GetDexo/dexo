class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.17/dexo-v0.2.17-darwin-arm64.tar.gz"
      sha256 "f27a204c89bde3269adbeb9b7212ed9d046858d024f7e87d131b8a7fb99e80f6"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.17/dexo-v0.2.17-darwin-amd64.tar.gz"
      sha256 "f0fa4434218d5d6fac522408c7d947afbc7cae845ce7e55ad707b1c2e3ac43ea"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.17/dexo-v0.2.17-linux-arm64.tar.gz"
      sha256 "f2762b24d513545c4edceca41b4dcf0106ecf440f953ac4c18361ad356bf61f2"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.17/dexo-v0.2.17-linux-amd64.tar.gz"
      sha256 "a689fcb584c84d04a3c09c9a339ec8f35361d5829897a72a40df112a52b31cdb"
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
