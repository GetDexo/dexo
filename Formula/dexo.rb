class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.20/dexo-v0.2.20-darwin-arm64.tar.gz"
      sha256 "f87415047f92e39c2b79c06c3a8eddb8678869f99dc7c51335f799862048b013"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.20/dexo-v0.2.20-darwin-amd64.tar.gz"
      sha256 "ab5bf294cee25edd1e21bad3376766924f6a1df944aa9537f1b89222ff286064"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.20/dexo-v0.2.20-linux-arm64.tar.gz"
      sha256 "7eb793a804db226180d8400442f50538304c264f9b31a6672b1adbd14d640a9f"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.20/dexo-v0.2.20-linux-amd64.tar.gz"
      sha256 "f4ffc2a061ba0b0ef80a46835328ce0de32693cdf429f157745f159c9a98f95e"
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
