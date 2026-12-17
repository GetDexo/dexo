class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.29/dexo-v0.2.29-darwin-arm64.tar.gz"
      sha256 "e42876a347f6a5be4ccea55290d1a574bc47a72a1d81299162c075e605b7ee34"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.29/dexo-v0.2.29-darwin-amd64.tar.gz"
      sha256 "1efdf07d5ea79057a6e4d30041e3de00d3dbe894fbd372b81acec509fd0f5a99"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.29/dexo-v0.2.29-linux-arm64.tar.gz"
      sha256 "aead413741ae5f1c9b7aae593b027d5908427965263f058aa29a502daf7c66b6"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.29/dexo-v0.2.29-linux-amd64.tar.gz"
      sha256 "0a71423151394c1066cee6e53a0b1c16d1676237030b61264672f311ac9a7cf4"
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
