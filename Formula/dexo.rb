class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.24/dexo-v0.2.24-darwin-arm64.tar.gz"
      sha256 "a7d45756641d9dc06a2fe3e7c0e49f59a6ac9e4aaf0e57d901e061decebad699"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.24/dexo-v0.2.24-darwin-amd64.tar.gz"
      sha256 "3093350b169b53e4cf07ca2a1fa0eadcb1d4526eb1cfca6a7119c37bea4284d6"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.24/dexo-v0.2.24-linux-arm64.tar.gz"
      sha256 "f5aada1206334a76b9de3a4b40f2676e80b368ac722bd219e341aadf3b358291"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.24/dexo-v0.2.24-linux-amd64.tar.gz"
      sha256 "3ef3fc9687ba301b9ef75b9e56f798e6a4e6b7a8051b4cd1c7a5e4786c7f400e"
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
