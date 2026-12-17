class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.19/dexo-v0.2.19-darwin-arm64.tar.gz"
      sha256 "86eb8475217458255a207076d92b6b52fe39256e796420dbcc039ae405c0e5f1"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.19/dexo-v0.2.19-darwin-amd64.tar.gz"
      sha256 "f1e88fe63d8ee1ab6372dfdccd698106a944db04720d29eb32d3cfc8a9955745"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.19/dexo-v0.2.19-linux-arm64.tar.gz"
      sha256 "e3972b9e12746f684e2a4d13148ddd3abc0a9debd2b9ed8884d6ba752421a7a1"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.19/dexo-v0.2.19-linux-amd64.tar.gz"
      sha256 "7a21be1971cdf3609bf42dfbfae8d3daf921b0f3f7738694008776b6c0208670"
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
