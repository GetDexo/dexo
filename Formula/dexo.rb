class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.22/dexo-v0.2.22-darwin-arm64.tar.gz"
      sha256 "c84840dae17abf031c1e4f8692eb1fa00067d12883e8fb3ad585d3fcc60305f6"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.22/dexo-v0.2.22-darwin-amd64.tar.gz"
      sha256 "8fcaa9338c59b10651814b9dca01da5cf770ecd8365ff989c0174ffb54a5794d"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.22/dexo-v0.2.22-linux-arm64.tar.gz"
      sha256 "0ee043951dfa48a7b64e9e3829557e61ce71304c561fe2fc8b2d17fd4a784e05"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.22/dexo-v0.2.22-linux-amd64.tar.gz"
      sha256 "1b717895c17db201b54865445b7b622f1f5ded70d0cccfd32df28fe1f02a54d6"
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
