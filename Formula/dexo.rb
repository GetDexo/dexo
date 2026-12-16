class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.15/dexo-v0.2.15-darwin-arm64.tar.gz"
      sha256 "0980a289b0ce0081b7381ea288af55344b9a3ed68f4d1dab43d957f63d14e2c7"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.15/dexo-v0.2.15-darwin-amd64.tar.gz"
      sha256 "dfe7b545b9ef17d38c864ebdfbc9ad4061bb1e634121dfedf037ca718404fc3b"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.15/dexo-v0.2.15-linux-arm64.tar.gz"
      sha256 "bb200356f4ab182216c75bfffabc1dbb1f16909ce5611d28023229a4ccd66b48"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.15/dexo-v0.2.15-linux-amd64.tar.gz"
      sha256 "38009b22c825a3d3be399a528838e6ce8e55969d63c9a58a07c05b229cbe390a"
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
