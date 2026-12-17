class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.30/dexo-v0.2.30-darwin-arm64.tar.gz"
      sha256 "fe123961d39b2e4a3102011209459b4259466793d02bdac586cd3964159d1865"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.30/dexo-v0.2.30-darwin-amd64.tar.gz"
      sha256 "b767b4d08a7a1fc9eee79cddecb6e6d49fbb128b3688df66d60a4bd7b7b2cdde"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.30/dexo-v0.2.30-linux-arm64.tar.gz"
      sha256 "435346efdc045b96bf24c3a3d47de06fffa94a8ee0e97f9c172baa0091ab1fc7"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.30/dexo-v0.2.30-linux-amd64.tar.gz"
      sha256 "0c5c4f1611866d99ddb9d2eaf676eeeb77c87104ee40257fc7512ac86ad4e3f1"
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
