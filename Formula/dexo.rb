class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.25/dexo-v0.2.25-darwin-arm64.tar.gz"
      sha256 "657c13b8aa881cdcb98603f20e70ca9dd857c8edd93e0cd2f6fbb0085821afdc"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.25/dexo-v0.2.25-darwin-amd64.tar.gz"
      sha256 "3f771a085b085fdb26cfd69777cd177438e48ddd508a22ee6d14ea5aaec67364"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.25/dexo-v0.2.25-linux-arm64.tar.gz"
      sha256 "41a52c23efd2f31aa9a110ce351cc3ab579f7e7e4f67c990ae554af6eeaa0bcc"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.25/dexo-v0.2.25-linux-amd64.tar.gz"
      sha256 "37d615323cb0a47dacd250afc29c437ea3664a25a2e3e86871f12da11f883812"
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
