class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.16/dexo-v0.2.16-darwin-arm64.tar.gz"
      sha256 "2a49d35da2cca0285632d53171f9290de785d24301a86051eab9c3520b94c009"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.16/dexo-v0.2.16-darwin-amd64.tar.gz"
      sha256 "e99249a7ef6cb854128570f9b169353970b45b243892cf8b48d1517916aacb92"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.16/dexo-v0.2.16-linux-arm64.tar.gz"
      sha256 "1343fc32457dce999d17b1554aeb391087ece190d14e3e41f931b72ed5685dbc"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.16/dexo-v0.2.16-linux-amd64.tar.gz"
      sha256 "85f81da26adeef37293d76efb74716eed06f118890f9db7da2b1e88e7daca7f0"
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
