class Dexo < Formula
  desc "Free, open-source download manager with a CLI, local UI, and browser integration"
  homepage "https://getdexo.net/"
  license "Apache-2.0"

  on_macos do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.13/dexo-v0.2.13-darwin-arm64.tar.gz"
      sha256 "b131cfb493a02b9e5e0e686ba6626bc5c494abfd75f10042d6e0f94a8298c8ef"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.13/dexo-v0.2.13-darwin-amd64.tar.gz"
      sha256 "4e69379b8233ff7d074f8e854790d9fb487bf80cb3b7802c14d720782ab1dd27"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.13/dexo-v0.2.13-linux-arm64.tar.gz"
      sha256 "01e681f563952afe4c037cdb737fbb15884d8734089282cc52af6d433589d23e"
    end
    on_intel do
      url "https://github.com/GetDexo/dexo/releases/download/v0.2.13/dexo-v0.2.13-linux-amd64.tar.gz"
      sha256 "af7f71606e38df72815d265278b4ba0cc0238831da3672f1b4bde5b6b849523d"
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
