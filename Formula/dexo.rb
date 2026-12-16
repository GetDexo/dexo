class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.14/dexo-v0.2.14-darwin-arm64.tar.gz"
      sha256 "6c44e2fd10bdc75de21540db1d28fc888e02ba9fb21dfe84556944ba50adc91e"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.14/dexo-v0.2.14-darwin-amd64.tar.gz"
      sha256 "d8d1a2ea95f4abbd5fb78a1e1e9cece55b01af413004d7d61e223ee2d1b651f5"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.14/dexo-v0.2.14-linux-arm64.tar.gz"
      sha256 "7d35c59fb087cd37b76c425dbba9346e0f91b7238753b63ab66e8aa1c5122241"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.14/dexo-v0.2.14-linux-amd64.tar.gz"
      sha256 "8138e28f21f75fcfcb25e287bf2d69ff8be66634910b6430b742fad797283d2d"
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
