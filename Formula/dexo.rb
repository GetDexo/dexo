class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.27/dexo-v0.2.27-darwin-arm64.tar.gz"
      sha256 "fbce4843b1a76141ae6050a779dae1790f2b887dca725135c854f4e88331cb19"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.27/dexo-v0.2.27-darwin-amd64.tar.gz"
      sha256 "ee10f425a8366f437a7b23409c762a565403720c37bf6cf3979b71ac337a6de0"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.27/dexo-v0.2.27-linux-arm64.tar.gz"
      sha256 "a87421c130bf8f370e661764546ed799efbfcdb2105fa04d8fb208437bdeeeb3"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.27/dexo-v0.2.27-linux-amd64.tar.gz"
      sha256 "b76d9716bedbb10a3d75179bba8eb5ba89415b9908b4daf16b4a50c45d7c21cc"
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
