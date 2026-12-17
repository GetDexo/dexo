class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.28/dexo-v0.2.28-darwin-arm64.tar.gz"
      sha256 "7580cabef2163a7f80d9f130ab83e69b83c399324323568fe7e2defedde7b94b"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.28/dexo-v0.2.28-darwin-amd64.tar.gz"
      sha256 "5b88fb244400534b45a309bfeb375b26aec46d5f4d460fdfe2c7105f36eee7bc"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.28/dexo-v0.2.28-linux-arm64.tar.gz"
      sha256 "0df4237877e0980799ce6b1784f6056e2e95b36feb0fc30c65273e5c943d6381"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.28/dexo-v0.2.28-linux-amd64.tar.gz"
      sha256 "e6189c92438100960d49391544bed8e5bc9c90d99902300775b6a4d30c7cfc05"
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
