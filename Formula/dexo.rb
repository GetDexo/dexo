class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.21/dexo-v0.2.21-darwin-arm64.tar.gz"
      sha256 "e5f8481fa09b4095855e86765b3dc1b754c2534fbaca5f2e3f54e5c788d5c685"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.21/dexo-v0.2.21-darwin-amd64.tar.gz"
      sha256 "39cb52e23afa38a19d00c38e6e149301f3530a883600a1800420184ec7d2b7fb"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.21/dexo-v0.2.21-linux-arm64.tar.gz"
      sha256 "de3237f74a589673cff4a908eae6297fe01a0b8a2d83e194dc27b140024383e2"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.21/dexo-v0.2.21-linux-amd64.tar.gz"
      sha256 "b44aaf2e24886f3594921b435432d47e7ac1ed95da406a5f9045db8213beae01"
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
